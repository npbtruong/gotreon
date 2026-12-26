package service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/realtime"
	"github.com/npbtruong/gotreon/internal/repository"
)

// MessageService handles private conversations between a page and its fans.
type MessageService struct {
	Deps
	members *MembershipService
	notify  *NotifyService
}

func ConversationTopic(id int64) string { return "conversation:" + strconv.FormatInt(id, 10) }

// Inbox lists the conversations of a fan (creatorID 0) or of a page.
func (s *MessageService) Inbox(ctx context.Context, userID, creatorID int64, q string, page int) (domain.Page[domain.Conversation], error) {
	filters := []repository.Scope{repository.Where("last_message <> ''")}
	if creatorID != 0 {
		filters = append(filters, repository.Where("creator_id = ?", creatorID), repository.If(q != "", repository.Where("user_id IN (SELECT id FROM users WHERE display_name LIKE ?)", "%"+q+"%")))
	} else {
		filters = append(filters, repository.Where("user_id = ?", userID))
	}
	return s.Store.Conversations.Page(ctx, page, 30, filters, repository.With("Creator", "User"), repository.Order("last_at DESC"))
}

// Start finds or opens the conversation between a user and a page.
func (s *MessageService) Start(ctx context.Context, creatorID, userID int64) (*domain.Conversation, error) {
	if _, err := s.Store.Conversations.CreateIgnore(ctx, &domain.Conversation{CreatorID: creatorID, UserID: userID, LastAt: domain.Now()}); err != nil {
		return nil, err
	}
	return s.Store.Conversations.First(ctx, repository.Where("creator_id = ? AND user_id = ?", creatorID, userID), repository.With("Creator", "User"))
}

// Open loads a conversation for one side and marks it as read.
func (s *MessageService) Open(ctx context.Context, id, userID, creatorID int64, after int64) (*domain.Conversation, []domain.Message, error) {
	side, column := repository.Where("user_id = ?", userID), "user_unread"
	if creatorID != 0 {
		side, column = repository.Where("creator_id = ?", creatorID), "creator_unread"
	}
	c, err := s.Store.Conversations.First(ctx, repository.ByID(id), side, repository.With("Creator", "User"))
	if err != nil {
		return nil, nil, err
	}
	rows, err := s.Store.Messages.List(ctx, repository.Where("conversation_id = ? AND id > ?", id, after), repository.With("Media"), repository.Order("id DESC"), repository.Limit(100))
	if err != nil {
		return nil, nil, err
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	_, err = s.Store.Conversations.Update(ctx, map[string]any{column: 0}, repository.ByID(id))
	return c, rows, err
}

// CanWrite applies the page's message policy to a fan.
func (s *MessageService) CanWrite(ctx context.Context, u *domain.User, c *domain.Creator) (bool, error) {
	if c.Status == domain.CreatorSuspended {
		return false, nil
	}
	if blocked, err := s.Store.UserBlocks.Exists(ctx, repository.Where("(blocker_id = ? AND blocked_id = ?) OR (blocker_id = ? AND blocked_id = ?)", u.ID, c.UserID, c.UserID, u.ID)); err != nil || blocked {
		return false, err
	}
	m, err := s.members.Find(ctx, u.ID, c.ID)
	if err != nil {
		return false, err
	}
	return domain.AudienceAllows(c.MessagePolicy, nil, m), nil
}

type MessageInput struct {
	Body        string
	MediaID     string
	FromCreator bool
	BroadcastID *int64
}

// Send posts a message. Callers must have checked the side of the sender.
func (s *MessageService) Send(ctx context.Context, conv *domain.Conversation, sender *domain.User, in MessageInput) (*domain.Message, error) {
	in.Body = strings.TrimSpace(in.Body)
	if in.Body == "" && in.MediaID == "" || len([]rune(in.Body)) > 5000 {
		return nil, domain.InvalidField("body", "Tin nhắn cần có nội dung, tối đa 5000 ký tự")
	}
	if !in.FromCreator {
		ok, err := s.CanWrite(ctx, sender, conv.Creator)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, domain.Invalid("Trang này hiện không nhận tin nhắn từ bạn")
		}
		if n, err := s.Cache.Incr(ctx, "limit:dm:"+strconv.FormatInt(sender.ID, 10), time.Minute); err == nil && n > 20 {
			return nil, domain.ErrRateLimited
		}
	} else if conv.User != nil && !conv.User.AllowMessages && in.BroadcastID != nil {
		return nil, nil // opted out of mass messages
	}
	m := &domain.Message{ConversationID: conv.ID, SenderID: sender.ID, FromCreator: in.FromCreator, Body: in.Body, BroadcastID: in.BroadcastID}
	if in.MediaID != "" {
		if ok, err := s.Store.Media.Exists(ctx, repository.Where("id = ? AND user_id = ?", in.MediaID, sender.ID)); err != nil || !ok {
			return nil, domain.Invalid("Tệp đính kèm không hợp lệ")
		}
		m.MediaID = &in.MediaID
	}
	unread := "creator_unread"
	if in.FromCreator {
		unread = "user_unread"
	}
	err := s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.Store.Messages.Create(ctx, m); err != nil {
			return err
		}
		_, err := s.Store.Conversations.Update(ctx, map[string]any{"last_message": preview(m), "last_at": domain.Now(), unread: repository.Expr(unread + " + 1")}, repository.ByID(conv.ID))
		if err != nil {
			return err
		}
		if in.FromCreator {
			return s.notify.Send(ctx, Note{UserID: conv.UserID, ActorID: sender.ID, Kind: "new_message", Params: map[string]string{"actor": conv.Creator.Name}, URL: "/messages/" + strconv.FormatInt(conv.ID, 10)})
		}
		return s.notify.Send(ctx, Note{UserID: conv.Creator.UserID, ActorID: sender.ID, Kind: "new_message", Params: map[string]string{"actor": sender.DisplayName}, URL: "/studio/messages/" + strconv.FormatInt(conv.ID, 10)})
	})
	if err == nil {
		s.Broker.Publish(ctx, ConversationTopic(conv.ID), realtime.Event{Name: "message", Data: "1"})
	}
	return m, err
}

// preview is the line shown in the list of conversations.
func preview(m *domain.Message) string {
	switch {
	case m == nil || m.DeletedAt != nil:
		return "[Tin nhắn đã thu hồi]"
	case m.Body == "":
		return "[Tệp đính kèm]"
	}
	return domain.Truncate(m.Body, 100)
}

// Unsend removes a message for both sides, also from the list of conversations.
func (s *MessageService) Unsend(ctx context.Context, userID, id int64) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		m, err := s.Store.Messages.First(ctx, repository.Where("id = ? AND sender_id = ?", id, userID))
		if err != nil {
			return err
		}
		if _, err := s.Store.Messages.Update(ctx, map[string]any{"deleted_at": domain.Now(), "body": "", "media_id": nil}, repository.ByID(id)); err != nil {
			return err
		}
		last, err := s.Store.Messages.Maybe(ctx, repository.Where("conversation_id = ?", m.ConversationID), repository.Order("id DESC"))
		if err != nil {
			return err
		}
		_, err = s.Store.Conversations.Update(ctx, map[string]any{"last_message": preview(last)}, repository.ByID(m.ConversationID))
		return err
	})
}

// Broadcast sends one message to a whole audience segment.
func (s *MessageService) Broadcast(ctx context.Context, c *domain.Creator, u *domain.User, audience string, tierID int64, body string) (*domain.Broadcast, error) {
	if body = strings.TrimSpace(body); body == "" || len([]rune(body)) > 5000 {
		return nil, domain.InvalidField("body", "Tin nhắn cần có nội dung, tối đa 5000 ký tự")
	}
	if n, err := s.Cache.Incr(ctx, "limit:broadcast:"+strconv.FormatInt(c.ID, 10), 24*time.Hour); err == nil && n > 10 {
		return nil, domain.Invalid("Mỗi ngày chỉ được gửi tối đa 10 tin nhắn hàng loạt")
	}
	f := repository.AudienceFilter{Kind: audience}
	switch audience {
	case "tiers":
		f = repository.AudienceFilter{TierID: tierID}
	case "members":
		f = repository.AudienceFilter{}
	case "free", "paid", "former":
	default:
		return nil, domain.InvalidField("audience", "Đối tượng nhận không hợp lệ")
	}
	members, err := s.Store.AudienceAll(ctx, c.ID, f)
	if err != nil {
		return nil, err
	}
	if len(members) == 0 {
		return nil, domain.Invalid("Không có thành viên nào thuộc nhóm này")
	}
	b := &domain.Broadcast{CreatorID: c.ID, AuthorID: u.ID, Audience: audience, Body: body}
	if tierID != 0 {
		b.TierID = &tierID
	}
	if err := s.Store.Broadcasts.Create(ctx, b); err != nil {
		return nil, err
	}
	for _, m := range members {
		conv, err := s.Start(ctx, c.ID, m.UserID)
		if err != nil {
			return b, err
		}
		text := strings.ReplaceAll(body, "{name}", conv.User.DisplayName)
		if msg, err := s.Send(ctx, conv, u, MessageInput{Body: text, FromCreator: true, BroadcastID: &b.ID}); err != nil {
			return b, err
		} else if msg != nil {
			b.Recipients++
		}
	}
	_, err = s.Store.Broadcasts.Update(ctx, map[string]any{"recipients": b.Recipients}, repository.ByID(b.ID))
	return b, err
}
