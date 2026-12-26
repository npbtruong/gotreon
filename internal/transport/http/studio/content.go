package studio

import (
	"slices"
	"strconv"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

func (h *Handler) switchPage(c *httpx.Context) error {
	middleware.SwitchPage(c, c.Param("slug")) // an unknown slug falls back to the first page
	return c.Go("/studio")
}

func (h *Handler) overview(c *httpx.Context) error {
	ctx := c.Ctx()
	d := httpx.Data{}
	items, ready := h.Creators.Checklist(ctx, c.Creator)
	d["Checklist"], d["Ready"] = items, ready
	if domain.TeamCan(c.Role, domain.CapInsights) {
		o, err := h.Insights.Overview(ctx, c.Creator.ID)
		if err != nil {
			return err
		}
		d["O"] = o
	}
	var err error
	if d["Goals"], err = h.Creators.Goals(ctx, c.Creator); err != nil {
		return err
	}
	if d["Milestones"], err = h.Store.Milestones.List(ctx, repository.Where("creator_id = ?", c.Creator.ID), repository.Order("id DESC"), repository.Limit(4)); err != nil {
		return err
	}
	if d["Drafts"], err = h.Store.Posts.List(ctx, repository.Where("creator_id = ? AND status IN ?", c.Creator.ID, []string{string(domain.PostDraft), string(domain.PostScheduled)}), repository.Order("updated_at DESC"), repository.Limit(5)); err != nil {
		return err
	}
	if d["Held"], err = h.Store.Comments.Count(ctx, repository.Where("status = ? AND post_id IN (SELECT id FROM posts WHERE creator_id = ?)", "held", c.Creator.ID)); err != nil {
		return err
	}
	if d["Strikes"], err = h.Store.Strikes.Count(ctx, repository.Where("creator_id = ? AND appeal_status <> ? AND expires_at > ?", c.Creator.ID, "accepted", domain.Now())); err != nil {
		return err
	}
	return render(c, "overview", "Tổng quan", d)
}

// --- Posts ------------------------------------------------------------------------------------

func (h *Handler) posts(c *httpx.Context) error {
	ctx, status, q := c.Ctx(), c.Q("status"), c.Q("q")
	own := repository.Where("creator_id = ?", c.Creator.ID)
	page, err := h.Store.Posts.Page(ctx, c.PageNum(), 20, []repository.Scope{own, repository.If(status != "", repository.Where("status = ?", status)), repository.If(q != "", repository.Like(q, "title", "teaser"))},
		repository.With("Tiers", "Live"), repository.Order("coalesce(published_at, publish_at, created_at) DESC"))
	if err != nil {
		return err
	}
	counts := map[string]int64{}
	for _, s := range []domain.PostStatus{domain.PostDraft, domain.PostScheduled, domain.PostPublished, domain.PostRemoved} {
		if counts[string(s)], err = h.Store.Posts.Count(ctx, own, repository.Where("status = ?", s)); err != nil {
			return err
		}
	}
	return render(c, "posts", "Bài viết", httpx.Data{"Posts": page, "Status": status, "Counts": counts, "Q": q})
}

func (h *Handler) postNew(c *httpx.Context) error {
	kind := c.Q("kind")
	if !slices.ContainsFunc(domain.PostKinds, func(k domain.PermissionInfo) bool { return k.Key == kind }) {
		kind = domain.PostText
	}
	return h.postForm(c, domain.NewPost(c.Creator.ID, c.Me.ID, kind))
}

func (h *Handler) postEdit(c *httpx.Context) error {
	p, err := h.Posts.Of(c.Ctx(), c.Creator.ID, c.ID("id"))
	if err != nil {
		return err
	}
	return h.postForm(c, p)
}

func (h *Handler) postForm(c *httpx.Context, p *domain.Post) error {
	ctx := c.Ctx()
	d := httpx.Data{"P": p, "HasFFmpeg": h.Media.HasFFmpeg()}
	var err error
	if d["Tiers"], err = h.Tiers.List(ctx, c.Creator.ID, false); err != nil {
		return err
	}
	if d["Collections"], err = h.Posts.Collections(ctx, c.Creator.ID, false); err != nil {
		return err
	}
	in := []int64{}
	if p.ID != 0 {
		links, err := h.Store.CollectionPosts.List(ctx, repository.Where("post_id = ?", p.ID))
		if err != nil {
			return err
		}
		for _, l := range links {
			in = append(in, l.CollectionID)
		}
		if p.Kind == domain.PostPoll && p.Poll != nil {
			d["VotesLocked"] = p.Poll.Total() > 0
		}
	}
	d["InCollections"] = in
	title := "Bài viết mới"
	if p.ID != 0 {
		title = "Sửa bài viết"
	}
	d["Kinds"] = domain.PostKinds
	return render(c, "post-form", title, d)
}

func (h *Handler) postSave(c *httpx.Context) error {
	price, err := c.Money("price", c.Creator.Currency)
	if err != nil {
		return err
	}
	p, err := h.Posts.Save(c.Ctx(), c.Creator, c.Me, service.PostInput{
		ID: c.I64("id"), Kind: c.Str("kind"), Title: c.Str("title"), Body: c.Str("body"), Teaser: c.Str("teaser"), Embed: c.Str("embed"), Access: c.Str("access"),
		Cover: c.Str("cover"), Tags: c.Str("tags"), Collaborators: c.Str("collaborators"), Action: c.Str("action"),
		TierIDs: c.IDs("tiers"), CollectionIDs: c.IDs("collections"), MainIDs: c.Strs("main"), AttachmentIDs: c.Strs("attachment"), PreviewIDs: c.Strs("preview"),
		PriceMinor: price, PublishAt: c.Time("publish_at"), PublicAt: c.Time("public_at"), PollEndsAt: c.Time("poll_ends_at"),
		IsDrop: c.On("is_drop"), IsAdult: c.On("is_adult"), Comments: c.On("comments"), Email: c.On("email"), Season: c.Num("season"), Episode: c.Num("episode"),
		PollOptions: c.Strs("options"), PollMulti: c.On("poll_multi"), LiveAt: c.Time("live_at"), StreamURL: c.Str("stream_url"), ReplayURL: c.Str("replay_url"), QA: c.On("qa"), Chat: c.On("chat"),
	})
	if err != nil {
		return err
	}
	id := strconv.FormatInt(p.ID, 10)
	switch p.Status {
	case domain.PostPublished:
		return c.Done("Bài viết đã được đăng", "/p/"+id)
	case domain.PostScheduled:
		return c.Done("Bài viết đã được lên lịch", "/studio/posts?status=scheduled")
	}
	return c.Done("Đã lưu bản nháp", "/studio/posts/"+id+"/edit")
}

func (h *Handler) postPin(c *httpx.Context) error {
	if err := h.Posts.TogglePin(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã cập nhật bài ghim", c.Referer("/studio/posts"))
}

func (h *Handler) postDuplicate(c *httpx.Context) error {
	p, err := h.Posts.Duplicate(c.Ctx(), c.Creator, c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	return c.Done("Đã tạo bản sao dạng nháp", "/studio/posts/"+strconv.FormatInt(p.ID, 10)+"/edit")
}

func (h *Handler) postDelete(c *httpx.Context) error {
	if err := h.Posts.Delete(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá bài viết", "/studio/posts")
}

// postClip cuts a short public clip from the main video or audio of a post and
// attaches it as the preview non-members can play.
func (h *Handler) postClip(c *httpx.Context) error {
	p, err := h.Posts.Of(c.Ctx(), c.Creator.ID, c.ID("id"))
	if err != nil {
		return err
	}
	for _, pm := range p.Gallery() {
		if pm.Media.Kind != "video" && pm.Media.Kind != "audio" {
			continue
		}
		if err := h.Auth.Limit(c.Ctx(), "clip:"+strconv.FormatInt(c.Me.ID, 10), 20, time.Hour); err != nil { // minutes of work for the processor
			return err
		}
		m, err := h.Media.Clip(c.Ctx(), pm.Media, c.Num("start"), c.Num("length"))
		if err != nil {
			return err
		}
		return c.Partial("attached", httpx.Data{"Name": "preview", "M": m})
	}
	return domain.Invalid("Bài viết chưa có video hoặc âm thanh để cắt")
}

func (h *Handler) postBoost(c *httpx.Context) error {
	on, err := h.Posts.ToggleBoost(c.Ctx(), c.Creator, c.ID("id"))
	if err != nil {
		return err
	}
	if on {
		return c.Done("Đã giới thiệu bài viết này tới thành viên của bạn", c.Referer("/studio"))
	}
	return c.Done("Đã ngừng giới thiệu bài viết", c.Referer("/studio"))
}

func (h *Handler) importRSS(c *httpx.Context) error {
	n, err := h.Posts.ImportRSS(c.Ctx(), c.Creator, c.Me, c.Str("url"), c.Str("access"))
	if err != nil {
		return err
	}
	return c.Done(h.I18n.Format(c.Locale, "Đã nhập {n} tập podcast", map[string]string{"n": strconv.Itoa(n)}), "/studio/posts")
}

func (h *Handler) liveStatus(c *httpx.Context) error {
	if err := h.Live.SetStatus(c.Ctx(), c.Creator.ID, c.ID("id"), c.Param("status")); err != nil {
		return err
	}
	text := "Buổi phát đã bắt đầu. Thành viên sẽ nhận được thông báo."
	if c.Param("status") == domain.LiveEnded {
		text = "Buổi phát đã kết thúc"
	}
	return c.Done(text, "/p/"+c.Param("id"))
}

// --- Collections --------------------------------------------------------------------------------

func (h *Handler) collections(c *httpx.Context) error {
	rows, err := h.Posts.Collections(c.Ctx(), c.Creator.ID, false)
	if err != nil {
		return err
	}
	return render(c, "collections", "Bộ sưu tập", httpx.Data{"Collections": rows})
}

func (h *Handler) collectionSave(c *httpx.Context) error {
	col := domain.Collection{Title: c.Str("title"), Description: c.Str("description"), CoverURL: c.Str("cover"), Position: c.Num("position"), IsPublished: c.On("published")}
	col.ID = c.I64("id")
	if err := h.Posts.SaveCollection(c.Ctx(), c.Creator.ID, col); err != nil {
		return err
	}
	return c.Done("Đã lưu bộ sưu tập", "/studio/collections")
}

func (h *Handler) collectionDelete(c *httpx.Context) error {
	if err := h.Posts.DeleteCollection(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá bộ sưu tập. Các bài viết vẫn được giữ.", "/studio/collections")
}

// --- Media library ---------------------------------------------------------------------------------

func (h *Handler) media(c *httpx.Context) error {
	list, err := h.Media.Library(c.Ctx(), c.Creator.ID, c.Q("kind"), c.Q("q"), c.PageNum())
	if err != nil {
		return err
	}
	used, err := h.Media.Usage(c.Ctx(), c.Creator.ID)
	if err != nil {
		return err
	}
	return render(c, "media", "Thư viện tệp", httpx.Data{"Files": list, "Kind": c.Q("kind"), "Q": c.Q("q"), "Used": used, "MaxMB": h.Config.MaxUploadMB})
}

// mediaUpload stores one file and answers with the item that carries its id.
func (h *Handler) mediaUpload(c *httpx.Context) error {
	f, err := c.File("file")
	if err != nil {
		return err
	}
	m, err := h.Media.Upload(c.Ctx(), service.UploadInput{UserID: c.Me.ID, CreatorID: &c.Creator.ID, Header: f})
	if err != nil {
		return err
	}
	name := c.Q("name")
	if name == "library" {
		return c.Partial("media-card", httpx.Data{"M": m})
	}
	return c.Partial("attached", httpx.Data{"Name": name, "M": m})
}

// mediaPick is the "choose from library" dialog of the post form.
func (h *Handler) mediaPick(c *httpx.Context) error {
	list, err := h.Media.Library(c.Ctx(), c.Creator.ID, c.Q("kind"), c.Q("q"), c.PageNum())
	if err != nil {
		return err
	}
	return c.Partial("media-pick", httpx.Data{"Files": list, "Name": c.Q("name"), "Kind": c.Q("kind"), "Q": c.Q("q")})
}

// mediaItem returns the form item of a file picked from the library.
func (h *Handler) mediaItem(c *httpx.Context) error {
	m, err := h.Media.Get(c.Ctx(), c.Param("id"))
	if err != nil {
		return err
	}
	if m.CreatorID == nil || *m.CreatorID != c.Creator.ID {
		return domain.ErrNotFound
	}
	return c.Partial("attached", httpx.Data{"Name": c.Q("name"), "M": m})
}

func (h *Handler) mediaAlt(c *httpx.Context) error {
	if err := h.Media.SetAlt(c.Ctx(), c.Creator.ID, c.Param("id"), c.Str("alt")); err != nil {
		return err
	}
	return c.Done("Đã lưu mô tả", "/studio/media")
}

func (h *Handler) mediaCaptions(c *httpx.Context) error {
	f, err := c.File("file")
	if err != nil {
		return err
	}
	if err := h.Media.Captions(c.Ctx(), c.Creator.ID, c.Param("id"), f); err != nil {
		return err
	}
	return c.Done("Đã thêm phụ đề", "/studio/media")
}

func (h *Handler) mediaDelete(c *httpx.Context) error {
	if err := h.Media.Delete(c.Ctx(), c.Creator.ID, c.Param("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá tệp", "/studio/media")
}

// imageUpload stores a public picture (cover, tier image) and returns its field.
func (h *Handler) imageUpload(c *httpx.Context) error {
	f, err := c.File("file")
	if err != nil {
		return err
	}
	m, err := h.Media.Upload(c.Ctx(), service.UploadInput{UserID: c.Me.ID, CreatorID: &c.Creator.ID, Header: f, Public: true, ImageOnly: true, MaxWidth: 1600})
	if err != nil {
		return err
	}
	return c.Partial("image-value", httpx.Data{"Name": c.Q("name"), "URL": h.Media.URL(m)})
}

// --- Collaborations ----------------------------------------------------------------------------------

func (h *Handler) collabs(c *httpx.Context) error {
	ctx := c.Ctx()
	invites, err := h.Store.Collaborators.List(ctx, repository.Where("creator_id = ?", c.Creator.ID), repository.With("Post", "Post.Creator"), repository.Order("id DESC"), repository.Limit(50))
	if err != nil {
		return err
	}
	sent, err := h.Store.Collaborators.List(ctx, repository.Where("post_id IN (SELECT id FROM posts WHERE creator_id = ?)", c.Creator.ID), repository.With("Post", "Creator"), repository.Order("id DESC"), repository.Limit(50))
	if err != nil {
		return err
	}
	boosts, err := h.Store.Posts.List(ctx, repository.Where("id IN (SELECT post_id FROM boosts WHERE creator_id = ?)", c.Creator.ID), repository.With("Creator"), repository.Order("id DESC"), repository.Limit(50))
	if err != nil {
		return err
	}
	return render(c, "collabs", "Hợp tác", httpx.Data{"Invites": invites, "Sent": sent, "Boosts": boosts})
}

func (h *Handler) collabAnswer(c *httpx.Context) error {
	yes := c.Param("answer") == "accept"
	if err := h.Posts.AnswerCollab(c.Ctx(), c.Creator.ID, c.ID("id"), yes); err != nil {
		return err
	}
	if yes {
		return c.Done("Bài viết sẽ xuất hiện trên trang của bạn", "/studio/collabs")
	}
	return c.Done("Đã từ chối lời mời", "/studio/collabs")
}
