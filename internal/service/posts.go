package service

import (
	"context"
	"encoding/xml"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
)

// PostService covers writing, publishing and reading posts.
type PostService struct {
	Deps
	members *MembershipService
	notify  *NotifyService
	dev     *DeveloperService
	media   *MediaService
}

// PostView is a post prepared for one reader. When CanView is false the body and
// the media have already been removed, so a template cannot leak them.
type PostView struct {
	*domain.Post
	CanView    bool
	CanManage  bool
	Liked      bool
	Saved      bool
	Voted      []int64
	Upcoming   bool
	Locked     int // number of hidden media files
	BoostedBy  string
	CanComment bool
	Insider    bool // a member of the page or a buyer of the post
}

var postPreloads = []repository.Scope{repository.With("Creator", "Tiers", "Tags", "Poll", "Live", "Media.Media", "Niche", "SourcePost", "SourcePost.Creator", "Collaborators.Creator"), repository.WithOrdered("Poll.Options", "position")}

// Decorate applies the access policy and loads the reader's own state in batch.
func (s *PostService) Decorate(ctx context.Context, u *domain.User, posts []domain.Post) ([]PostView, error) {
	out := make([]PostView, 0, len(posts))
	if len(posts) == 0 {
		return out, nil
	}
	ids, creatorIDs := make([]int64, len(posts)), []int64{}
	for i, p := range posts {
		ids[i] = p.ID
		if !slices.Contains(creatorIDs, p.CreatorID) {
			creatorIDs = append(creatorIDs, p.CreatorID)
		}
	}
	var st repository.ReaderState
	if u != nil {
		var err error
		if st, err = s.Store.ReaderState(ctx, u.ID, ids, creatorIDs); err != nil {
			return nil, err
		}
	}
	now := domain.Now()
	for i := range posts {
		p := &posts[i]
		m := st.Memberships[p.CreatorID]
		manages := st.Manages[p.CreatorID]
		v := PostView{Post: p, CanManage: manages, Liked: st.Liked[p.ID], Saved: st.Saved[p.ID], Voted: st.Votes[p.ID], Upcoming: p.Upcoming(now)}
		v.CanView = p.CanView(domain.Viewer{User: u, Membership: m, Manages: manages, Moderates: u.Can(domain.PermContent), Purchased: st.Purchased[p.ID]}, now)
		v.Insider = m.Live() && !m.IsBlocked || st.Purchased[p.ID]
		if v.CanView && p.AllowComments && u != nil && p.Creator != nil {
			v.CanComment = manages || domain.AudienceAllows(p.Creator.CommentPolicy, nil, m)
		}
		if !v.CanView {
			for _, pm := range p.Media {
				if pm.Role != "preview" {
					v.Locked++
				}
			}
			p.Media = p.Previews()
			p.BodyHTML, p.EmbedURL = "", ""
			if p.Live != nil {
				p.Live.StreamURL, p.Live.ReplayURL = "", ""
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// Load returns full posts for a list of ids, keeping their order.
func (s *PostService) Load(ctx context.Context, u *domain.User, ids []int64) ([]PostView, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.Store.Posts.List(ctx, append([]repository.Scope{repository.Where("id IN ?", ids)}, postPreloads...)...)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(rows, func(a, b domain.Post) int { return slices.Index(ids, a.ID) - slices.Index(ids, b.ID) })
	return s.Decorate(ctx, u, rows)
}

// View loads one post for a reader. Drafts are invisible to everybody else.
func (s *PostService) View(ctx context.Context, u *domain.User, id int64) (*PostView, error) {
	v, err := s.Load(ctx, u, []int64{id})
	if err != nil {
		return nil, err
	}
	if len(v) == 0 {
		return nil, domain.ErrNotFound
	}
	p := &v[0]
	staff := u.Can(domain.PermContent)
	if p.Status != domain.PostPublished && !p.Upcoming && !p.CanManage && !staff {
		return nil, domain.ErrNotFound
	}
	if !p.CanManage && !staff && (p.Creator.Status == domain.CreatorSuspended || !p.Creator.IsPublished() && !p.Insider) {
		return nil, domain.ErrNotFound // a page that is not open yet shows nothing to outsiders
	}
	return p, nil
}

// Of loads a post for editing.
func (s *PostService) Of(ctx context.Context, creatorID, id int64) (*domain.Post, error) {
	return s.Store.Posts.First(ctx, append([]repository.Scope{repository.Where("id = ? AND creator_id = ?", id, creatorID)}, postPreloads...)...)
}

// PostInput is the editor form.
type PostInput struct {
	ID                                       int64
	Kind, Title, Body, Teaser, Embed, Access string
	Cover, Tags, Collaborators, Action       string // Action: draft | publish | schedule
	TierIDs, CollectionIDs                   []int64
	MainIDs, AttachmentIDs, PreviewIDs       []string
	PriceMinor                               int64
	PublishAt, PublicAt, PollEndsAt          *time.Time
	IsDrop, IsAdult, Comments, Email         bool
	Season, Episode                          int
	PollOptions                              []string
	PollMulti                                bool
	LiveAt                                   *time.Time
	StreamURL, ReplayURL                     string
	QA, Chat                                 bool
}

// Save validates and stores a post together with its poll, stream and links.
func (s *PostService) Save(ctx context.Context, c *domain.Creator, u *domain.User, in PostInput) (*domain.Post, error) {
	p := domain.NewPost(c.ID, u.ID, in.Kind)
	if in.ID != 0 {
		var err error
		if p, err = s.Of(ctx, c.ID, in.ID); err != nil {
			return nil, err
		}
		if p.Status == domain.PostRemoved {
			return nil, domain.Invalid("Bài viết đã bị gỡ bởi quản trị viên")
		}
	} else if !slices.ContainsFunc(domain.PostKinds, func(k domain.PermissionInfo) bool { return k.Key == in.Kind }) {
		return nil, domain.InvalidField("kind", "Loại bài viết không hợp lệ")
	}
	now := domain.Now()
	p.Title, p.BodyHTML = domain.Truncate(strings.TrimSpace(in.Title), 200), CleanHTML(in.Body)
	if p.Title == "" && in.Action != "draft" {
		return nil, domain.InvalidField("title", "Hãy nhập tiêu đề bài viết")
	}
	if p.Title == "" {
		p.Title = "Bản nháp không tên"
	}
	p.Teaser = domain.Truncate(strings.TrimSpace(in.Teaser), 300)
	p.CoverURL, p.Season, p.Episode = in.Cover, max(0, in.Season), max(0, in.Episode)
	if !slices.Contains([]string{domain.AccessPublic, domain.AccessMembers, domain.AccessPaid, domain.AccessTiers, domain.AccessNone}, in.Access) {
		return nil, domain.InvalidField("access", "Đối tượng xem không hợp lệ")
	}
	p.Access, p.PriceMinor = in.Access, 0
	if in.PriceMinor > 0 && p.Access != domain.AccessPublic {
		cur, err := s.Store.Currencies.Get(ctx, c.Currency)
		if err != nil {
			return nil, err
		}
		if in.PriceMinor < cur.MinPrice {
			return nil, domain.InvalidField("price", "Giá bán lẻ tối thiểu là "+domain.FormatMoney(cur.MinPrice, c.Currency))
		}
		p.PriceMinor = in.PriceMinor
	}
	if p.Access == domain.AccessNone && p.PriceMinor == 0 {
		return nil, domain.InvalidField("price", "Bài chỉ bán lẻ cần có giá")
	}
	if p.Access == domain.AccessTiers && len(in.TierIDs) == 0 {
		return nil, domain.InvalidField("tiers", "Chọn ít nhất một hạng được xem")
	}
	if p.Access != domain.AccessPublic && p.Teaser == "" {
		p.Teaser = "" // never derive a teaser from locked content
	} else if p.Teaser == "" {
		p.Teaser = domain.Truncate(PlainText(p.BodyHTML), 200)
	}
	p.EmbedURL = ""
	if in.Embed != "" {
		if p.Kind == domain.PostLink {
			if !security.IsHTTPURL(in.Embed) {
				return nil, domain.InvalidField("embed", "Liên kết không hợp lệ")
			}
		} else if EmbedURL(in.Embed) == "" {
			return nil, domain.InvalidField("embed", "Chỉ hỗ trợ nhúng YouTube, Vimeo, Spotify hoặc SoundCloud")
		}
		p.EmbedURL = strings.TrimSpace(in.Embed)
	}
	p.PublicAt = in.PublicAt
	if p.Access == domain.AccessPublic {
		p.PublicAt = nil
	}
	p.IsAdult, p.AllowComments, p.EmailMembers = in.IsAdult || c.IsAdult, in.Comments, in.Email
	wasPublished := p.Status == domain.PostPublished
	switch {
	case wasPublished: // editing never changes the publication date
	case in.Action == "publish":
		p.Status, p.PublishedAt, p.PublishAt, p.IsDrop = domain.PostPublished, &now, nil, false
	case in.Action == "schedule":
		if in.PublishAt == nil || !in.PublishAt.After(now) {
			return nil, domain.InvalidField("publish_at", "Thời điểm hẹn đăng phải ở tương lai")
		}
		p.Status, p.PublishAt, p.IsDrop = domain.PostScheduled, in.PublishAt, in.IsDrop
	default:
		p.Status, p.PublishAt, p.IsDrop = domain.PostDraft, in.PublishAt, false
	}
	if p.Status == domain.PostPublished && c.Status == domain.CreatorSuspended {
		return nil, domain.Invalid("Trang đang bị khoá nên không thể đăng bài")
	}
	media, duration, err := s.postMedia(ctx, c.ID, in)
	if err != nil {
		return nil, err
	}
	p.Duration = duration
	err = s.Store.Tx(ctx, func(ctx context.Context) error {
		if p.ID == 0 {
			err = s.Store.Posts.Create(ctx, p)
		} else {
			err = s.Store.Posts.Save(ctx, p)
		}
		if err != nil {
			return err
		}
		if err := s.saveLinks(ctx, c, p, in, media); err != nil {
			return err
		}
		if err := s.Store.RefreshPostCount(ctx, c.ID); err != nil {
			return err
		}
		if p.Status == domain.PostPublished {
			event := domain.HookPostPublish
			if wasPublished {
				event = domain.HookPostUpdate
			}
			return s.dev.Dispatch(ctx, c.ID, event, s.payload(p))
		}
		return nil
	})
	return p, err
}

func (s *PostService) payload(p *domain.Post) map[string]any {
	return map[string]any{"id": p.ID, "title": p.Title, "teaser": p.Teaser, "access": p.Access, "kind": p.Kind, "url": s.Config.BaseURL + "/p/" + strconv.FormatInt(p.ID, 10)}
}

func (s *PostService) postMedia(ctx context.Context, creatorID int64, in PostInput) ([]domain.PostMedia, int, error) {
	out, duration := []domain.PostMedia{}, 0
	for role, ids := range map[string][]string{"main": in.MainIDs, "attachment": in.AttachmentIDs, "preview": in.PreviewIDs} {
		for i, id := range ids {
			m, err := s.Store.Media.First(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID))
			if err != nil {
				return nil, 0, domain.Invalid("Một tệp đính kèm không còn tồn tại")
			}
			if role == "main" && duration == 0 {
				duration = m.Duration
			}
			if !slices.ContainsFunc(out, func(x domain.PostMedia) bool { return x.MediaID == id }) {
				out = append(out, domain.PostMedia{MediaID: id, Role: role, Position: i})
			}
		}
	}
	return out, duration, nil
}

func (s *PostService) saveLinks(ctx context.Context, c *domain.Creator, p *domain.Post, in PostInput, media []domain.PostMedia) error {
	owner := &domain.Post{Model: domain.Model{ID: p.ID}}
	tiers := []domain.Tier{}
	if p.Access == domain.AccessTiers {
		var err error
		if tiers, err = s.Store.Tiers.List(ctx, repository.Where("creator_id = ? AND id IN ?", c.ID, in.TierIDs)); err != nil {
			return err
		}
		if len(tiers) == 0 {
			return domain.InvalidField("tiers", "Chọn ít nhất một hạng được xem")
		}
	}
	if err := repository.ReplaceLinks(ctx, s.Store, owner, "Tiers", tiers); err != nil {
		return err
	}
	tags := []domain.Tag{}
	for _, name := range domain.SplitList(in.Tags) {
		slug := domain.Slugify(name)
		if slug == "" || len(tags) >= 10 {
			continue
		}
		if _, err := s.Store.Tags.CreateIgnore(ctx, &domain.Tag{Slug: slug, Name: domain.Truncate(name, 40)}); err != nil {
			return err
		}
		t, err := s.Store.Tags.First(ctx, repository.Where("slug = ?", slug))
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(tags, func(x domain.Tag) bool { return x.ID == t.ID }) {
			tags = append(tags, *t)
		}
	}
	if err := repository.ReplaceLinks(ctx, s.Store, owner, "Tags", tags); err != nil {
		return err
	}
	byPost := repository.Where("post_id = ?", p.ID)
	if _, err := s.Store.PostMedia.Delete(ctx, byPost); err != nil {
		return err
	}
	for i := range media {
		media[i].PostID = p.ID
	}
	if err := s.Store.PostMedia.CreateAll(ctx, media); err != nil {
		return err
	}
	if err := s.setCollections(ctx, c.ID, p.ID, in.CollectionIDs); err != nil {
		return err
	}
	if err := s.setCollaborators(ctx, c, p, in.Collaborators); err != nil {
		return err
	}
	if p.Kind == domain.PostPoll {
		if err := s.savePoll(ctx, p, in); err != nil {
			return err
		}
	}
	if p.Kind == domain.PostLivestream {
		return s.saveLive(ctx, p, in)
	}
	return nil
}

func (s *PostService) savePoll(ctx context.Context, p *domain.Post, in PostInput) error {
	labels := []string{}
	for _, o := range in.PollOptions {
		if o = strings.TrimSpace(o); o != "" {
			labels = append(labels, domain.Truncate(o, 120))
		}
	}
	if len(labels) < 2 || len(labels) > 12 {
		return domain.InvalidField("poll_options", "Bình chọn cần từ 2 đến 12 lựa chọn")
	}
	poll, err := s.Store.Polls.Maybe(ctx, repository.Where("post_id = ?", p.ID), repository.WithOrdered("Options", "position"))
	if err != nil {
		return err
	}
	if poll == nil {
		poll = &domain.Poll{PostID: p.ID, MultiChoice: in.PollMulti, EndsAt: in.PollEndsAt}
		if err := s.Store.Polls.Create(ctx, poll); err != nil {
			return err
		}
	} else {
		if _, err := s.Store.Polls.Update(ctx, map[string]any{"ends_at": in.PollEndsAt}, repository.ByID(poll.ID)); err != nil {
			return err
		}
		if poll.Total() > 0 {
			return nil // votes were cast: the choices are frozen
		}
		if _, err := s.Store.Polls.Update(ctx, map[string]any{"multi_choice": in.PollMulti}, repository.ByID(poll.ID)); err != nil {
			return err
		}
		if _, err := s.Store.PollOptions.Delete(ctx, repository.Where("poll_id = ?", poll.ID)); err != nil {
			return err
		}
	}
	rows := make([]domain.PollOption, len(labels))
	for i, l := range labels {
		rows[i] = domain.PollOption{PollID: poll.ID, Label: l, Position: i}
	}
	return s.Store.PollOptions.CreateAll(ctx, rows)
}

func (s *PostService) saveLive(ctx context.Context, p *domain.Post, in PostInput) error {
	for _, raw := range []string{in.StreamURL, in.ReplayURL} {
		if raw != "" && EmbedURL(raw) == "" {
			return domain.InvalidField("stream_url", "Nguồn phát phải là liên kết YouTube Live hoặc Vimeo")
		}
	}
	l, err := s.Store.Lives.Maybe(ctx, repository.Where("post_id = ?", p.ID))
	if err != nil {
		return err
	}
	if l == nil {
		l = &domain.Livestream{PostID: p.ID, Status: domain.LiveScheduled}
	}
	if in.LiveAt != nil {
		l.StartsAt = *in.LiveAt
	} else if l.StartsAt.IsZero() {
		l.StartsAt = domain.Now()
	}
	l.StreamURL, l.ReplayURL, l.QAEnabled, l.ChatEnabled = strings.TrimSpace(in.StreamURL), strings.TrimSpace(in.ReplayURL), in.QA, in.Chat
	if l.ID == 0 {
		return s.Store.Lives.Create(ctx, l)
	}
	return s.Store.Lives.Save(ctx, l)
}

func (s *PostService) setCollections(ctx context.Context, creatorID, postID int64, ids []int64) error {
	own, err := s.Store.Collections.List(ctx, repository.Where("creator_id = ?", creatorID))
	if err != nil {
		return err
	}
	for _, c := range own {
		if !slices.Contains(ids, c.ID) {
			if _, err := s.Store.CollectionPosts.Delete(ctx, repository.Where("collection_id = ? AND post_id = ?", c.ID, postID)); err != nil {
				return err
			}
			continue
		}
		n, err := s.Store.CollectionPosts.Count(ctx, repository.Where("collection_id = ?", c.ID))
		if err != nil {
			return err
		}
		if _, err := s.Store.CollectionPosts.CreateIgnore(ctx, &domain.CollectionPost{CollectionID: c.ID, PostID: postID, Position: int(n)}); err != nil {
			return err
		}
	}
	return nil
}

func (s *PostService) setCollaborators(ctx context.Context, c *domain.Creator, p *domain.Post, slugs string) error {
	keep := []int64{0}
	for _, slug := range domain.SplitList(slugs) {
		other, err := s.Store.Creators.Maybe(ctx, repository.Where("slug = ? AND status = ?", strings.ToLower(strings.Trim(slug, "/@")), domain.CreatorPublished))
		if err != nil {
			return err
		}
		if other == nil || other.ID == c.ID {
			return domain.InvalidField("collaborators", "Không tìm thấy trang “"+slug+"”")
		}
		keep = append(keep, other.ID)
		fresh, err := s.Store.Collaborators.CreateIgnore(ctx, &domain.PostCollaborator{PostID: p.ID, CreatorID: other.ID, Status: "pending"})
		if err != nil {
			return err
		}
		if fresh {
			if err := s.notify.Send(ctx, Note{UserID: other.UserID, Kind: "collab_invite", Params: map[string]string{"creator": c.Name, "title": p.Title}, URL: "/studio/collabs"}); err != nil {
				return err
			}
		}
	}
	_, err := s.Store.Collaborators.Delete(ctx, repository.Where("post_id = ? AND creator_id NOT IN ?", p.ID, keep))
	return err
}

// AnswerCollab accepts or declines a co-author invitation.
func (s *PostService) AnswerCollab(ctx context.Context, creatorID, id int64, accept bool) error {
	status := "declined"
	if accept {
		status = "accepted"
	}
	_, err := s.Store.Collaborators.Update(ctx, map[string]any{"status": status}, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	return err
}

// QuipInput is a short public post, optionally quoting a longer one.
type QuipInput struct {
	Body, MediaID, Embed string
	NicheID, SourceID    int64
}

// Quip publishes a short post immediately.
func (s *PostService) Quip(ctx context.Context, c *domain.Creator, u *domain.User, in QuipInput) (*domain.Post, error) {
	if !c.IsPublished() {
		return nil, domain.Invalid("Hãy công khai trang trước khi đăng bài ngắn")
	}
	body := strings.TrimSpace(in.Body)
	if body == "" && in.MediaID == "" || len([]rune(body)) > 500 {
		return nil, domain.InvalidField("body", "Bài ngắn cần có nội dung, tối đa 500 ký tự")
	}
	if term, bad, err := s.blockedTerm(ctx, body); err != nil {
		return nil, err
	} else if bad {
		return nil, domain.InvalidField("body", "Nội dung chứa từ bị cấm: "+term)
	}
	p := domain.NewPost(c.ID, u.ID, domain.PostQuip)
	p.Teaser, p.Status, p.PublishedAt, p.EmailMembers, p.IsAdult = body, domain.PostPublished, domain.Ptr(domain.Now()), false, c.IsAdult
	if in.Embed != "" && EmbedURL(in.Embed) != "" {
		p.EmbedURL = in.Embed
	}
	if in.NicheID != 0 {
		if ok, err := s.Store.NicheMembers.Exists(ctx, repository.Where("niche_id = ? AND user_id = ?", in.NicheID, u.ID)); err != nil || !ok {
			return nil, domain.Invalid("Hãy tham gia cộng đồng trước khi đăng")
		}
		p.NicheID = &in.NicheID
	}
	if in.SourceID != 0 {
		if ok, err := s.Store.Posts.Exists(ctx, repository.Where("id = ? AND creator_id = ? AND status = ?", in.SourceID, c.ID, domain.PostPublished)); err != nil || !ok {
			return nil, domain.ErrNotFound
		}
		p.SourcePostID = &in.SourceID
	}
	if in.MediaID != "" { // publishing a file makes it public, so it must be ours
		if ok, err := s.Store.Media.Exists(ctx, repository.Where("id = ? AND kind IN ('image', 'video') AND creator_id = ?", in.MediaID, c.ID)); err != nil || !ok {
			return nil, domain.Invalid("Tệp đính kèm không hợp lệ")
		}
	}
	return p, s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.Store.Posts.Create(ctx, p); err != nil {
			return err
		}
		if in.MediaID != "" {
			if _, err := s.Store.Media.Update(ctx, map[string]any{"is_public": true}, repository.Where("id = ? AND creator_id = ?", in.MediaID, c.ID)); err != nil {
				return err
			}
			if err := s.Store.PostMedia.Create(ctx, &domain.PostMedia{PostID: p.ID, MediaID: in.MediaID, Role: "main"}); err != nil {
				return err
			}
		}
		if p.NicheID != nil {
			if _, err := s.Store.Niches.Update(ctx, map[string]any{"post_count": repository.Expr("post_count + 1")}, repository.ByID(*p.NicheID)); err != nil {
				return err
			}
		}
		return s.Store.RefreshPostCount(ctx, c.ID)
	})
}

func (s *PostService) blockedTerm(ctx context.Context, text string) (string, bool, error) {
	rows, err := s.Store.BlockedTerms.List(ctx, repository.Where("action = ?", "reject"))
	terms := make([]string, len(rows))
	for i, r := range rows {
		terms[i] = r.Term
	}
	t, bad := domain.ContainsTerm(text, terms)
	return t, bad, err
}

// Delete removes a post. Posts that were sold stay available to their buyers.
func (s *PostService) Delete(ctx context.Context, creatorID, id int64) error {
	p, err := s.Of(ctx, creatorID, id)
	if err != nil {
		return err
	}
	if sold, err := s.Store.Purchases.Exists(ctx, repository.Where("item_type = ? AND item_id = ? AND active = ?", domain.ItemPost, id, true)); err != nil {
		return err
	} else if sold {
		return domain.Invalid("Bài viết đã có người mua nên không thể xoá")
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.Store.DeletePost(ctx, id); err != nil {
			return err
		}
		if err := s.Store.RefreshPostCount(ctx, creatorID); err != nil {
			return err
		}
		return s.dev.Dispatch(ctx, creatorID, domain.HookPostDelete, s.payload(p))
	})
}

// TogglePin pins or unpins a post (max 5 pinned).
func (s *PostService) TogglePin(ctx context.Context, creatorID, id int64) error {
	p, err := s.Of(ctx, creatorID, id)
	if err != nil {
		return err
	}
	if !p.IsPinned {
		if n, err := s.Store.Posts.Count(ctx, repository.Where("creator_id = ? AND is_pinned = ?", creatorID, true)); err != nil || n >= 5 {
			return domain.Invalid("Bạn chỉ có thể ghim tối đa 5 bài viết")
		}
	}
	_, err = s.Store.Posts.Update(ctx, map[string]any{"is_pinned": !p.IsPinned}, repository.ByID(id))
	return err
}

// Duplicate copies a post into a new draft.
func (s *PostService) Duplicate(ctx context.Context, c *domain.Creator, u *domain.User, id int64) (*domain.Post, error) {
	p, err := s.Of(ctx, c.ID, id)
	if err != nil {
		return nil, err
	}
	in := PostInput{Kind: p.Kind, Title: p.Title + " (bản sao)", Body: p.BodyHTML, Teaser: p.Teaser, Embed: p.EmbedURL, Access: p.Access, Cover: p.CoverURL, PriceMinor: p.PriceMinor, Action: "draft", Comments: p.AllowComments, Email: p.EmailMembers, IsAdult: p.IsAdult}
	for _, t := range p.Tiers {
		in.TierIDs = append(in.TierIDs, t.ID)
	}
	for _, t := range p.Tags {
		in.Tags += t.Name + ","
	}
	for _, m := range p.Media {
		switch m.Role {
		case "main":
			in.MainIDs = append(in.MainIDs, m.MediaID)
		case "attachment":
			in.AttachmentIDs = append(in.AttachmentIDs, m.MediaID)
		case "preview":
			in.PreviewIDs = append(in.PreviewIDs, m.MediaID)
		}
	}
	if p.Poll != nil {
		in.PollMulti = p.Poll.MultiChoice
		for _, o := range p.Poll.Options {
			in.PollOptions = append(in.PollOptions, o.Label)
		}
	}
	if p.Kind == domain.PostLivestream {
		in.QA, in.Chat = true, true
	}
	return s.Save(ctx, c, u, in)
}

// --- Background publishing -----------------------------------------------------------------

// PublishDue publishes the scheduled posts whose time has come.
func (s *PostService) PublishDue(ctx context.Context) (int, error) {
	now := domain.Now()
	rows, err := s.Store.Posts.List(ctx, repository.Where("status = ? AND publish_at <= ?", domain.PostScheduled, now), repository.With("Creator"), repository.Limit(100))
	if err != nil {
		return 0, err
	}
	for i := range rows {
		p := &rows[i]
		if p.Creator.Status == domain.CreatorSuspended {
			continue
		}
		err := s.Store.Tx(ctx, func(ctx context.Context) error {
			n, err := s.Store.Posts.Update(ctx, map[string]any{"status": domain.PostPublished, "published_at": now}, repository.Where("id = ? AND status = ?", p.ID, domain.PostScheduled))
			if err != nil || n == 0 {
				return err
			}
			if err := s.Store.RefreshPostCount(ctx, p.CreatorID); err != nil {
				return err
			}
			return s.dev.Dispatch(ctx, p.CreatorID, domain.HookPostPublish, s.payload(p))
		})
		if err != nil {
			return i, err
		}
	}
	return len(rows), nil
}

// FanOut tells members about new posts. It runs in the background so publishing
// stays instant whatever the size of the audience.
func (s *PostService) FanOut(ctx context.Context) (int, error) {
	rows, err := s.Store.Posts.List(ctx, repository.Where("status = ? AND notified_at IS NULL AND kind <> ?", domain.PostPublished, domain.PostQuip), repository.With("Creator", "Tiers"), repository.Order("published_at"), repository.Limit(10))
	if err != nil {
		return 0, err
	}
	sent := 0
	for i := range rows {
		p := &rows[i]
		// Claim the post first: a crash may lose some notices but never repeats them.
		n, err := s.Store.Posts.Update(ctx, map[string]any{"notified_at": domain.Now()}, repository.Where("id = ? AND notified_at IS NULL", p.ID))
		if err != nil {
			return sent, err
		}
		if n == 0 || p.Creator.Status != domain.CreatorPublished {
			continue
		}
		members, err := s.Store.Memberships.List(ctx, repository.Where("creator_id = ? AND status <> ? AND is_blocked = ? AND notify_posts = ?", p.CreatorID, domain.MemberEnded, false, true))
		if err != nil {
			return sent, err
		}
		for j := range members {
			m := &members[j]
			if !p.IsPublicNow(domain.Now()) && !domain.AudienceAllows(p.Access, p.Tiers, m) {
				continue
			}
			note := Note{UserID: m.UserID, Kind: "new_post", Params: map[string]string{"creator": p.Creator.Name, "title": p.Title}, URL: "/p/" + strconv.FormatInt(p.ID, 10), NoEmail: !p.EmailMembers || !m.EmailPosts}
			if err := s.notify.Send(ctx, note); err != nil {
				s.Log.Error("notify member", "post", p.ID, "user", m.UserID, "err", err)
				continue
			}
			sent++
		}
	}
	return sent, nil
}

// --- Reader actions ----------------------------------------------------------------------------

// ToggleLike likes or unlikes a visible post.
func (s *PostService) ToggleLike(ctx context.Context, u *domain.User, id int64) (*PostView, error) {
	v, err := s.View(ctx, u, id)
	if err != nil {
		return nil, err
	}
	if !v.CanView {
		return nil, domain.ErrForbidden
	}
	v.Liked, err = s.toggleLike(ctx, u.ID, "post", id)
	if err != nil {
		return nil, err
	}
	if v.LikeCount, err = s.Store.RefreshLikes(ctx, "post", id); err != nil {
		return nil, err
	}
	if v.Liked {
		err = s.notify.Send(ctx, Note{UserID: v.Creator.UserID, ActorID: u.ID, Kind: "new_like", Params: map[string]string{"actor": u.DisplayName, "title": postTitle(v.Post)}, URL: "/p/" + strconv.FormatInt(id, 10)})
	}
	return v, err
}

func postTitle(p *domain.Post) string {
	if p.Title != "" {
		return p.Title
	}
	return domain.Truncate(p.Teaser, 60)
}

func (s *PostService) toggleLike(ctx context.Context, userID int64, kind string, id int64) (bool, error) {
	n, err := s.Store.Likes.Delete(ctx, repository.Where("user_id = ? AND target_type = ? AND target_id = ?", userID, kind, id))
	if err != nil || n > 0 {
		return false, err
	}
	_, err = s.Store.Likes.CreateIgnore(ctx, &domain.Like{UserID: userID, TargetType: kind, TargetID: id, CreatedAt: domain.Now()})
	return true, err
}

func (s *PostService) ToggleSave(ctx context.Context, u *domain.User, id int64) (*PostView, error) {
	v, err := s.View(ctx, u, id)
	if err != nil {
		return nil, err
	}
	n, err := s.Store.Bookmarks.Delete(ctx, repository.Where("user_id = ? AND post_id = ?", u.ID, id))
	if err != nil {
		return nil, err
	}
	if v.Saved = n == 0; v.Saved {
		_, err = s.Store.Bookmarks.CreateIgnore(ctx, &domain.Bookmark{UserID: u.ID, PostID: id, CreatedAt: domain.Now()})
	}
	return v, err
}

// Vote records poll choices; voting again replaces the previous ones.
func (s *PostService) Vote(ctx context.Context, u *domain.User, postID int64, optionIDs []int64) (*PostView, error) {
	v, err := s.View(ctx, u, postID)
	if err != nil {
		return nil, err
	}
	if !v.CanView || v.Poll == nil {
		return nil, domain.ErrForbidden
	}
	if v.Poll.Closed(domain.Now()) {
		return nil, domain.Invalid("Bình chọn đã kết thúc")
	}
	valid := []domain.PollVote{}
	for _, o := range v.Poll.Options {
		if slices.Contains(optionIDs, o.ID) {
			valid = append(valid, domain.PollVote{PollID: v.Poll.ID, OptionID: o.ID, UserID: u.ID, CreatedAt: domain.Now()})
		}
	}
	if len(valid) == 0 || !v.Poll.MultiChoice && len(valid) > 1 {
		return nil, domain.Invalid("Hãy chọn một phương án")
	}
	err = s.Store.Tx(ctx, func(ctx context.Context) error {
		if _, err := s.Store.PollVotes.Delete(ctx, repository.Where("poll_id = ? AND user_id = ?", v.Poll.ID, u.ID)); err != nil {
			return err
		}
		if err := s.Store.PollVotes.CreateAll(ctx, valid); err != nil {
			return err
		}
		return s.Store.RefreshPoll(ctx, v.Poll.ID)
	})
	if err != nil {
		return nil, err
	}
	return s.View(ctx, u, postID)
}

// ToggleBoost shares another creator's post with the booster's own audience.
func (s *PostService) ToggleBoost(ctx context.Context, c *domain.Creator, postID int64) (bool, error) {
	p, err := s.Store.Posts.Get(ctx, postID)
	if err != nil || p.Status != domain.PostPublished {
		return false, domain.ErrNotFound
	}
	if p.CreatorID == c.ID {
		return false, domain.Invalid("Bạn không thể đề xuất bài của chính mình")
	}
	n, err := s.Store.Boosts.Delete(ctx, repository.Where("creator_id = ? AND post_id = ?", c.ID, postID))
	if err != nil || n > 0 {
		return false, err
	}
	_, err = s.Store.Boosts.CreateIgnore(ctx, &domain.Boost{CreatorID: c.ID, PostID: postID, CreatedAt: domain.Now()})
	return true, err
}

// SaveProgress remembers the playback position.
func (s *PostService) SaveProgress(ctx context.Context, userID, postID int64, seconds, total int) error {
	if seconds < 0 || total <= 0 || seconds > total+5 {
		return domain.Invalid("invalid progress")
	}
	if ok, err := s.Store.Posts.Exists(ctx, repository.ByID(postID)); err != nil || !ok {
		return domain.ErrNotFound
	}
	return s.Store.Progress.Upsert(ctx, &domain.Progress{UserID: userID, PostID: postID, Seconds: seconds, Total: total, UpdatedAt: domain.Now()})
}

// Feed runs a post listing query and decorates the result.
func (s *PostService) Feed(ctx context.Context, u *domain.User, f repository.PostFilter) (domain.Page[PostView], error) {
	if u != nil {
		f.ViewerID, f.ShowAdult = u.ID, u.ShowAdult || f.CreatorID != 0
	}
	ids, total, err := s.Store.PostIDs(ctx, f)
	if err != nil {
		return domain.Page[PostView]{}, err
	}
	items, err := s.Load(ctx, u, ids)
	if err != nil {
		return domain.Page[PostView]{}, err
	}
	if f.Scope == repository.FeedHome && u != nil {
		names, err := s.Store.BoostNames(ctx, u.ID, ids)
		if err != nil {
			return domain.Page[PostView]{}, err
		}
		for i := range items {
			items[i].BoostedBy = names[items[i].ID]
		}
	}
	return domain.Page[PostView]{Items: items, Total: total, Number: max(1, f.Page), PerPage: f.PerPage}, nil
}

// --- Collections ------------------------------------------------------------------------------------

func (s *PostService) Collections(ctx context.Context, creatorID int64, publishedOnly bool) ([]domain.Collection, error) {
	rows, err := s.Store.Collections.List(ctx, repository.Where("creator_id = ?", creatorID), repository.If(publishedOnly, repository.Where("is_published = ?", true)), repository.Order("position, id"))
	if err != nil {
		return nil, err
	}
	counts, err := s.Store.CollectionCounts(ctx, creatorID)
	for i := range rows {
		rows[i].PostCount = counts[rows[i].ID]
	}
	return rows, err
}

func (s *PostService) SaveCollection(ctx context.Context, creatorID int64, c domain.Collection) error {
	if c.Title = strings.TrimSpace(c.Title); c.Title == "" {
		return domain.InvalidField("title", "Hãy nhập tên bộ sưu tập")
	}
	c.CreatorID = creatorID
	if c.ID == 0 {
		return s.Store.Collections.Create(ctx, &c)
	}
	values := map[string]any{"title": c.Title, "description": c.Description, "is_published": c.IsPublished}
	if c.CoverURL != "" {
		values["cover_url"] = c.CoverURL
	}
	_, err := s.Store.Collections.Update(ctx, values, repository.Where("id = ? AND creator_id = ?", c.ID, creatorID))
	return err
}

func (s *PostService) DeleteCollection(ctx context.Context, creatorID, id int64) error {
	if used, err := s.Store.Products.Exists(ctx, repository.Where("collection_id = ?", id)); err != nil || used {
		return domain.Invalid("Bộ sưu tập đang được bán trong cửa hàng")
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if ok, err := s.Store.Collections.Exists(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID)); err != nil || !ok {
			return domain.ErrNotFound
		}
		if _, err := s.Store.CollectionPosts.Delete(ctx, repository.Where("collection_id = ?", id)); err != nil {
			return err
		}
		_, err := s.Store.Collections.Delete(ctx, repository.ByID(id))
		return err
	})
}

// --- RSS import ------------------------------------------------------------------------------------------

type rssFeed struct {
	Items []struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		GUID        string `xml:"guid"`
		Description string `xml:"description"`
		Content     string `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
		PubDate     string `xml:"pubDate"`
	} `xml:"channel>item"`
}

// ImportRSS turns the entries of a blog or podcast feed into drafts.
func (s *PostService) ImportRSS(ctx context.Context, c *domain.Creator, u *domain.User, feedURL, access string) (int, error) {
	if !security.IsHTTPURL(feedURL) {
		return 0, domain.InvalidField("url", "Địa chỉ RSS không hợp lệ")
	}
	if access != domain.AccessPublic && access != domain.AccessMembers && access != domain.AccessPaid {
		access = domain.AccessPublic
	}
	res, err := security.PublicHTTPClient(15*time.Second, !s.Config.IsPublic()).Get(feedURL)
	if err != nil {
		return 0, domain.InvalidField("url", "Không tải được nguồn RSS")
	}
	defer res.Body.Close()
	var feed rssFeed
	if err := xml.NewDecoder(io.LimitReader(res.Body, 10<<20)).Decode(&feed); err != nil || len(feed.Items) == 0 {
		return 0, domain.InvalidField("url", "Nguồn này không phải RSS hợp lệ hoặc không có bài")
	}
	n := 0
	err = s.Store.Tx(ctx, func(ctx context.Context) error {
		for i, it := range feed.Items {
			if i >= 200 {
				break
			}
			key := it.GUID
			if key == "" {
				key = it.Link
			}
			if key == "" {
				key = it.Title
			}
			if ok, err := s.Store.Posts.Exists(ctx, repository.Where("creator_id = ? AND import_id = ?", c.ID, key)); err != nil {
				return err
			} else if ok {
				continue
			}
			body := it.Content
			if body == "" {
				body = it.Description
			}
			p := domain.NewPost(c.ID, u.ID, domain.PostText)
			p.Title, p.BodyHTML, p.Access, p.ImportID = domain.Truncate(strings.TrimSpace(it.Title), 200), CleanHTML(body), access, key
			if access == domain.AccessPublic {
				p.Teaser = domain.Truncate(PlainText(body), 200)
			}
			if err := s.Store.Posts.Create(ctx, p); err != nil {
				return err
			}
			n++
		}
		return nil
	})
	return n, err
}
