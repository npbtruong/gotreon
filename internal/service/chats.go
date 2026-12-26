package service

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/realtime"
	"github.com/npbtruong/gotreon/internal/repository"
)

// ChatService runs community rooms and the live chat of streams.
type ChatService struct {
	Deps
	members *MembershipService
	notify  *NotifyService
	mod     *ModerationService
	posts   *PostService
}

func ChatTopic(id int64) string { return "chat:" + strconv.FormatInt(id, 10) }

// Room is a chat as seen by one member.
type Room struct {
	*domain.Chat
	CanManage bool
	CanWrite  bool
	Muted     bool
}

// RoomsOf lists the rooms of a page the user can enter.
func (s *ChatService) RoomsOf(ctx context.Context, u *domain.User, creatorID int64) ([]domain.Chat, error) {
	rows, err := s.Store.Chats.List(ctx, repository.Where("creator_id = ? AND archived = ?", creatorID, false), repository.With("Tiers", "Creator"), repository.Order("position, id"))
	if err != nil {
		return nil, err
	}
	return s.enterable(ctx, u, rows)
}

// Mine lists every room the user can enter, most recent activity first.
func (s *ChatService) Mine(ctx context.Context, u *domain.User) ([]domain.Chat, error) {
	rows, err := s.Store.Chats.List(ctx, repository.Where("archived = ? AND creator_id IN (SELECT creator_id FROM memberships WHERE user_id = ? AND status <> 'ended' UNION SELECT id FROM creators WHERE user_id = ? UNION SELECT creator_id FROM creator_team_members WHERE user_id = ? AND accepted_at IS NOT NULL)", false, u.ID, u.ID, u.ID),
		repository.With("Tiers", "Creator"), repository.Order("last_at DESC"))
	if err != nil {
		return nil, err
	}
	rows, err = s.enterable(ctx, u, rows)
	if err != nil {
		return nil, err
	}
	unread, err := s.Store.ChatUnread(ctx, u.ID)
	for i := range rows {
		rows[i].Unread = unread[rows[i].ID]
	}
	return rows, err
}

func (s *ChatService) enterable(ctx context.Context, u *domain.User, rows []domain.Chat) ([]domain.Chat, error) {
	ids := []int64{}
	for _, r := range rows {
		ids = append(ids, r.CreatorID)
	}
	if u == nil {
		return nil, nil
	}
	st, err := s.Store.ReaderState(ctx, u.ID, nil, ids)
	return slices.DeleteFunc(rows, func(c domain.Chat) bool {
		return !st.Manages[c.CreatorID] && !domain.AudienceAllows(c.Access, c.Tiers, st.Memberships[c.CreatorID])
	}), err
}

// Enter loads a room and checks access.
func (s *ChatService) Enter(ctx context.Context, u *domain.User, id int64) (*Room, error) {
	c, err := s.Store.Chats.Get(ctx, id, repository.With("Tiers", "Creator"))
	if err != nil {
		return nil, err
	}
	st, err := s.Store.ReaderState(ctx, u.ID, nil, []int64{c.CreatorID})
	if err != nil {
		return nil, err
	}
	manage := st.Manages[c.CreatorID]
	if !manage && (c.Archived || !domain.AudienceAllows(c.Access, c.Tiers, st.Memberships[c.CreatorID])) {
		return nil, domain.ErrForbidden
	}
	read, err := s.Store.ChatReads.Maybe(ctx, repository.Where("chat_id = ? AND user_id = ?", id, u.ID))
	if err != nil {
		return nil, err
	}
	return &Room{Chat: c, CanManage: manage, CanWrite: manage || !c.ReadOnly, Muted: read != nil && read.Muted}, nil
}

// messages loads one window of a stream of messages with its reactions.
func (s *ChatService) messages(ctx context.Context, u *domain.User, where repository.Scope, after, before, ownerID int64) ([]domain.ChatMessage, error) {
	rows, err := s.Store.ChatMessages.List(ctx, where, repository.If(after > 0, repository.Where("id > ?", after)), repository.If(before > 0, repository.Where("id < ?", before)),
		repository.Where("user_id NOT IN (SELECT blocked_id FROM user_blocks WHERE blocker_id = ?)", u.ID), repository.With("User", "Media", "ReplyTo", "ReplyTo.User"), repository.Order("id DESC"), repository.Limit(50))
	if err != nil {
		return nil, err
	}
	slices.Reverse(rows)
	ids := make([]int64, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
		rows[i].ByCreator = rows[i].UserID == ownerID
	}
	counts, err := s.Store.Reactions(ctx, u.ID, ids)
	for i := range rows {
		rows[i].Reactions = counts[rows[i].ID]
	}
	return rows, err
}

func (s *ChatService) Messages(ctx context.Context, u *domain.User, r *Room, after, before int64) ([]domain.ChatMessage, error) {
	rows, err := s.messages(ctx, u, repository.Where("chat_id = ?", r.ID), after, before, r.Creator.UserID)
	if err == nil && len(rows) > 0 && before == 0 {
		err = s.Store.MarkChatRead(ctx, r.ID, u.ID, rows[len(rows)-1].ID)
	}
	return rows, err
}

func (s *ChatService) Pinned(ctx context.Context, chatID int64) (*domain.ChatMessage, error) {
	return s.Store.ChatMessages.Maybe(ctx, repository.Where("chat_id = ? AND is_pinned = ? AND deleted_at IS NULL", chatID, true), repository.With("User"), repository.Order("id DESC"))
}

var mention = regexp.MustCompile(`@([a-z0-9][a-z0-9_-]{2,39})`)

// Post writes in a room.
func (s *ChatService) Post(ctx context.Context, u *domain.User, r *Room, body, mediaID string, replyTo int64) error {
	if !r.CanWrite {
		return domain.Invalid("Chỉ nhà sáng tạo được đăng trong phòng này")
	}
	if r.SlowMode > 0 && !r.CanManage {
		ok, err := s.Cache.SetNX(ctx, "slow:"+strconv.FormatInt(r.ID, 10)+":"+strconv.FormatInt(u.ID, 10), time.Duration(r.SlowMode)*time.Second)
		if err == nil && !ok {
			return domain.Invalid("Phòng đang bật chế độ chậm, vui lòng chờ " + strconv.Itoa(r.SlowMode) + " giây")
		}
	}
	m := &domain.ChatMessage{ChatID: &r.ID, UserID: u.ID, Body: body}
	if replyTo != 0 {
		if ok, err := s.Store.ChatMessages.Exists(ctx, repository.Where("id = ? AND chat_id = ?", replyTo, r.ID)); err != nil || !ok {
			return domain.ErrNotFound
		}
		m.ReplyToID = &replyTo
	}
	if err := s.write(ctx, u, r.Creator, m, mediaID, r.CanManage, ChatTopic(r.ID)); err != nil {
		return err
	}
	_, _ = s.Store.Chats.Update(ctx, map[string]any{"last_at": domain.Now()}, repository.ByID(r.ID))
	for _, x := range mention.FindAllStringSubmatch(strings.ToLower(body), 10) {
		if to, err := s.Store.Users.Maybe(ctx, repository.Where("username = ?", x[1])); err == nil && to != nil {
			if _, err := s.Enter(ctx, to, r.ID); err == nil {
				_ = s.notify.Send(ctx, Note{UserID: to.ID, ActorID: u.ID, Kind: "chat_mention", Params: map[string]string{"actor": u.DisplayName, "title": r.Name}, URL: "/chats/" + strconv.FormatInt(r.ID, 10)})
			}
		}
	}
	return nil
}

func (s *ChatService) write(ctx context.Context, u *domain.User, c *domain.Creator, m *domain.ChatMessage, mediaID string, trusted bool, topic string) error {
	m.Body = strings.TrimSpace(m.Body)
	if m.Body == "" && mediaID == "" || len([]rune(m.Body)) > 2000 {
		return domain.InvalidField("body", "Tin nhắn cần có nội dung, tối đa 2000 ký tự")
	}
	if n, err := s.Cache.Incr(ctx, "limit:chat:"+strconv.FormatInt(u.ID, 10), 10*time.Second); err == nil && n > 10 {
		return domain.ErrRateLimited
	}
	if mediaID != "" {
		if ok, err := s.Store.Media.Exists(ctx, repository.Where("id = ? AND user_id = ? AND kind = ?", mediaID, u.ID, "image")); err != nil || !ok {
			return domain.Invalid("Ảnh đính kèm không hợp lệ")
		}
		m.MediaID = &mediaID
	}
	if !trusted {
		verdict, err := s.mod.Screen(ctx, c, u.ID, m.Body)
		if err != nil {
			return err
		}
		if verdict != "" {
			return domain.Invalid("Tin nhắn chứa từ hoặc liên kết không được phép trong cộng đồng này")
		}
	}
	if err := s.Store.ChatMessages.Create(ctx, m); err != nil {
		return err
	}
	s.Broker.Publish(ctx, topic, realtime.Event{Name: "message", Data: strconv.FormatInt(m.ID, 10)})
	return nil
}

// LiveMessages and LivePost serve the chat next to a livestream.
func (s *ChatService) LiveMessages(ctx context.Context, u *domain.User, v *PostView, after int64) ([]domain.ChatMessage, error) {
	return s.messages(ctx, u, repository.Where("post_id = ?", v.ID), after, 0, v.Creator.UserID)
}

func (s *ChatService) LivePost(ctx context.Context, u *domain.User, v *PostView, body string) error {
	if !v.CanView || v.Live == nil || !v.Live.ChatEnabled || v.Live.Status == domain.LiveEnded {
		return domain.Invalid("Trò chuyện trực tiếp đã đóng")
	}
	return s.write(ctx, u, v.Creator, &domain.ChatMessage{PostID: &v.ID, UserID: u.ID, Body: body}, "", v.CanManage, LiveTopic(v.ID))
}

// message loads a room message together with the room as seen by the user.
func (s *ChatService) message(ctx context.Context, u *domain.User, id int64) (*domain.ChatMessage, *Room, error) {
	m, err := s.Store.ChatMessages.Get(ctx, id, repository.With("User"))
	if err != nil || m.ChatID == nil {
		return nil, nil, domain.ErrNotFound
	}
	r, err := s.Enter(ctx, u, *m.ChatID)
	return m, r, err
}

// React toggles an emoji.
func (s *ChatService) React(ctx context.Context, u *domain.User, id int64, emoji string) (*domain.ChatMessage, *Room, error) {
	m, r, err := s.message(ctx, u, id)
	if err != nil {
		return nil, nil, err
	}
	if !slices.Contains(domain.ChatReactions, emoji) {
		return nil, nil, domain.ErrNotFound
	}
	n, err := s.Store.ChatReactions.Delete(ctx, repository.Where("message_id = ? AND user_id = ? AND emoji = ?", id, u.ID, emoji))
	if err == nil && n == 0 {
		_, err = s.Store.ChatReactions.CreateIgnore(ctx, &domain.ChatReaction{MessageID: id, UserID: u.ID, Emoji: emoji})
	}
	if err != nil {
		return nil, nil, err
	}
	counts, err := s.Store.Reactions(ctx, u.ID, []int64{id})
	m.Reactions, m.ByCreator = counts[id], m.UserID == r.Creator.UserID
	return m, r, err
}

// Moderate deletes (author or team) or pins (team) a message.
func (s *ChatService) Moderate(ctx context.Context, u *domain.User, id int64, action string) (*domain.ChatMessage, *Room, error) {
	m, r, err := s.message(ctx, u, id)
	if err != nil {
		return nil, nil, err
	}
	if !r.CanManage && !(action == "delete" && m.UserID == u.ID) {
		return nil, nil, domain.ErrForbidden
	}
	values := map[string]any{}
	switch action {
	case "delete":
		m.DeletedAt, m.Body, m.IsPinned = domain.Ptr(domain.Now()), "", false
		values = map[string]any{"deleted_at": m.DeletedAt, "is_pinned": false}
	case "pin":
		m.IsPinned = !m.IsPinned
		values["is_pinned"] = m.IsPinned
	default:
		return nil, nil, domain.ErrNotFound
	}
	_, err = s.Store.ChatMessages.Update(ctx, values, repository.ByID(id))
	return m, r, err
}

func (s *ChatService) ToggleMute(ctx context.Context, userID, chatID int64) error {
	if _, err := s.Store.ChatReads.CreateIgnore(ctx, &domain.ChatRead{ChatID: chatID, UserID: userID}); err != nil {
		return err
	}
	_, err := s.Store.ChatReads.Update(ctx, map[string]any{"muted": repository.Expr("1 - muted")}, repository.Where("chat_id = ? AND user_id = ?", chatID, userID))
	return err
}

// --- Studio --------------------------------------------------------------------------------

func (s *ChatService) Save(ctx context.Context, creatorID int64, c *domain.Chat, tierIDs []int64) error {
	if c.Name = strings.TrimSpace(c.Name); c.Name == "" {
		return domain.InvalidField("name", "Hãy đặt tên phòng chat")
	}
	if !slices.Contains([]string{domain.AccessMembers, domain.AccessPaid, domain.AccessTiers}, c.Access) {
		return domain.InvalidField("access", "Đối tượng tham gia không hợp lệ")
	}
	c.SlowMode = min(3600, max(0, c.SlowMode))
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		tiers := []domain.Tier{}
		if c.Access == domain.AccessTiers {
			var err error
			if tiers, err = s.Store.Tiers.List(ctx, repository.Where("creator_id = ? AND id IN ?", creatorID, tierIDs)); err != nil {
				return err
			}
			if len(tiers) == 0 {
				return domain.InvalidField("tiers", "Chọn ít nhất một hạng")
			}
		}
		if c.ID == 0 {
			c.CreatorID, c.LastAt = creatorID, domain.Ptr(domain.Now())
			if err := s.Store.Chats.Create(ctx, c); err != nil {
				return err
			}
		} else {
			n, err := s.Store.Chats.Update(ctx, map[string]any{"name": c.Name, "description": c.Description, "access": c.Access, "slow_mode": c.SlowMode, "read_only": c.ReadOnly, "archived": c.Archived}, repository.Where("id = ? AND creator_id = ?", c.ID, creatorID))
			if err != nil {
				return err
			}
			if n == 0 {
				return domain.ErrNotFound
			}
		}
		return repository.ReplaceLinks(ctx, s.Store, &domain.Chat{Model: domain.Model{ID: c.ID}}, "Tiers", tiers)
	})
}
