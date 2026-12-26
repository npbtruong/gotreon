package web

import (
	"net/http"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/i18n"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

func (h *Handler) landing(c *httpx.Context) error {
	if c.Me != nil {
		c.Redirect(http.StatusSeeOther, "/home")
		return nil
	}
	ctx := c.Ctx()
	featured, err := h.Discovery.Creators(ctx, repository.CreatorFilter{Featured: true, PerPage: 8})
	if err != nil {
		return err
	}
	if len(featured.Items) == 0 {
		if featured, err = h.Discovery.Creators(ctx, repository.CreatorFilter{Sort: "trending", PerPage: 8}); err != nil {
			return err
		}
	}
	cats, err := h.Discovery.Categories(ctx)
	if err != nil {
		return err
	}
	plan, err := h.Store.Plans.Maybe(ctx, repository.Where("is_default = ?", true))
	if err != nil {
		return err
	}
	return c.Render("public/landing", httpx.Data{"Title": c.T("Nơi người hâm mộ nuôi dưỡng sáng tạo"), "Featured": featured.Items, "Categories": cats, "Plan": plan})
}

// home is the feed of the pages a member joined.
func (h *Handler) home(c *httpx.Context) error {
	ctx := c.Ctx()
	f := repository.PostFilter{Scope: repository.FeedHome, Kind: c.Q("kind"), PaidOnly: c.Q("tab") == "paid", Page: c.PageNum(), PerPage: 10}
	feed, err := h.Posts.Feed(ctx, c.Me, f)
	if err != nil {
		return err
	}
	d := httpx.Data{"Feed": feed, "Title": c.T("Trang chủ")}
	if c.IsFragment() {
		return c.Block("public/home", "feed", d)
	}
	if d["Memberships"], err = h.Memberships.Mine(ctx, c.Me.ID); err != nil {
		return err
	}
	if d["Suggested"], err = h.suggestedCreators(c, 5); err != nil {
		return err
	}
	if d["Continue"], err = h.Discovery.ContinueWatching(ctx, c.Me.ID, 4); err != nil {
		return err
	}
	return c.Render("public/home", d)
}

func (h *Handler) suggestedCreators(c *httpx.Context, n int) ([]domain.Creator, error) {
	f := repository.CreatorFilter{Sort: "similar", ViewerID: c.MyID(), ExcludeJoined: true, PerPage: n, ShowAdult: c.Me != nil && c.Me.ShowAdult}
	p, err := h.Discovery.Creators(c.Ctx(), f)
	return p.Items, err
}

// explore mixes ranked posts with creator rows; a category narrows both.
func (h *Handler) explore(c *httpx.Context) error {
	ctx := c.Ctx()
	d := httpx.Data{"Title": c.T("Khám phá")}
	adult := c.Me != nil && c.Me.ShowAdult
	var category int64
	if slug := c.Param("category"); slug != "" {
		cat, err := h.Discovery.Category(ctx, slug)
		if err != nil {
			return err
		}
		category = cat.ID
		d["Category"], d["Title"] = cat, c.T(cat.Name)
	}
	feed, err := h.Posts.Feed(ctx, c.Me, repository.PostFilter{Scope: repository.FeedDiscover, CategoryID: category, Kind: c.Q("kind"), Tag: c.Q("tag"), Page: c.PageNum(), PerPage: 12, ShowAdult: adult})
	if err != nil {
		return err
	}
	d["Feed"], d["Tag"] = feed, c.Q("tag")
	if c.IsFragment() {
		return c.Block("public/explore", "grid", d)
	}
	if d["Categories"], err = h.Discovery.Categories(ctx); err != nil {
		return err
	}
	for key, sort := range map[string]string{"Trending": "trending", "Fresh": "new"} {
		p, err := h.Discovery.Creators(ctx, repository.CreatorFilter{Sort: sort, CategoryID: category, PerPage: 8, ShowAdult: adult})
		if err != nil {
			return err
		}
		d[key] = p.Items
	}
	featured, err := h.Discovery.Creators(ctx, repository.CreatorFilter{Featured: true, CategoryID: category, PerPage: 4, ShowAdult: adult})
	if err != nil {
		return err
	}
	d["Featured"] = featured.Items
	if d["Tags"], err = h.Discovery.Tags(ctx, 0, 16); err != nil {
		return err
	}
	return c.Render("public/explore", d)
}

func (h *Handler) search(c *httpx.Context) error {
	ctx, q, tab := c.Ctx(), c.Q("q"), c.Q("type")
	d := httpx.Data{"Title": c.T("Tìm kiếm"), "Q": q, "Tab": tab}
	adult := c.Me != nil && c.Me.ShowAdult
	var err error
	if q != "" {
		switch tab {
		case "posts":
			d["Posts"], err = h.Posts.Feed(ctx, c.Me, repository.PostFilter{Scope: repository.FeedTag, Query: q, Page: c.PageNum(), PerPage: 12, ShowAdult: adult})
		case "niches":
			d["Niches"], err = h.Niches.List(ctx, q, 0, c.PageNum())
		default:
			d["Creators"], err = h.Discovery.Creators(ctx, repository.CreatorFilter{Query: q, Page: c.PageNum(), PerPage: 16, ShowAdult: adult})
		}
	}
	if err != nil {
		return err
	}
	if d["Tags"], err = h.Discovery.Tags(ctx, 0, 16); err != nil {
		return err
	}
	return c.Render("public/search", d)
}

// suggest fills the dropdown under the search box.
func (h *Handler) suggest(c *httpx.Context) error {
	q := c.Q("q")
	d := httpx.Data{"Q": q}
	if len([]rune(q)) >= 2 {
		p, err := h.Discovery.Creators(c.Ctx(), repository.CreatorFilter{Query: q, PerPage: 5})
		if err != nil {
			return err
		}
		posts, err := h.Posts.Feed(c.Ctx(), c.Me, repository.PostFilter{Scope: repository.FeedTag, Query: q, PerPage: 4})
		if err != nil {
			return err
		}
		d["Creators"], d["Posts"] = p.Items, posts.Items
	}
	return c.Partial("suggest", d)
}

func (h *Handler) pricing(c *httpx.Context) error {
	plans, err := h.Store.Plans.List(c.Ctx(), repository.Where("active = ?", true), repository.Order("position"))
	if err != nil {
		return err
	}
	return c.Render("public/pricing", httpx.Data{"Title": c.T("Phí dịch vụ"), "Plans": plans})
}

func (h *Handler) locale(c *httpx.Context) error {
	code := c.Param("code")
	if !i18n.Has(code) {
		return domain.ErrNotFound
	}
	// An image or a frame in somebody's post must not switch the language.
	if dest := c.GetHeader("Sec-Fetch-Dest"); dest != "" && dest != "document" && dest != "empty" {
		return domain.ErrNotFound
	}
	c.SetCookie(middleware.LocaleCookie, code, 365*24*3600)
	if c.Me != nil && c.Session.ImpersonatorID == nil {
		if err := h.Users.SetLocale(c.Ctx(), c.Me, code); err != nil {
			return err
		}
	}
	c.Redirect(http.StatusSeeOther, c.Referer("/"))
	return nil
}

// --- Quips and niches ---------------------------------------------------------------------

// myPages lists the pages on which the user may publish.
func (h *Handler) myPages(c *httpx.Context) ([]domain.Creator, error) {
	if c.Me == nil {
		return nil, nil
	}
	rows, err := h.Creators.ManagedBy(c.Ctx(), c.Me.ID)
	out := []domain.Creator{}
	for _, r := range rows {
		if r.Creator.IsPublished() && domain.TeamCan(r.Role, domain.CapContent) {
			out = append(out, *r.Creator)
		}
	}
	return out, err
}

func (h *Handler) quips(c *httpx.Context) error {
	feed, err := h.Posts.Feed(c.Ctx(), c.Me, repository.PostFilter{Scope: repository.FeedQuips, Page: c.PageNum(), PerPage: 15, ShowAdult: c.Me != nil && c.Me.ShowAdult})
	if err != nil {
		return err
	}
	d := httpx.Data{"Title": c.T("Bài ngắn"), "Feed": feed}
	if c.IsFragment() {
		return c.Block("public/quips", "feed", d)
	}
	if d["Mine"], err = h.myPages(c); err != nil {
		return err
	}
	if d["Suggested"], err = h.suggestedCreators(c, 5); err != nil {
		return err
	}
	return c.Render("public/quips", d)
}

func (h *Handler) postQuip(c *httpx.Context) error {
	pages, err := h.myPages(c)
	if err != nil {
		return err
	}
	for i := range pages {
		if pages[i].ID != c.I64("page") && len(pages) > 1 {
			continue
		}
		in := service.QuipInput{Body: c.Str("body"), MediaID: c.Str("media"), Embed: c.Str("embed"), NicheID: c.I64("niche"), SourceID: c.I64("source")}
		if _, err := h.Posts.Quip(c.Ctx(), &pages[i], c.Me, in); err != nil {
			return err
		}
		return c.Done("Đã đăng bài ngắn", c.Referer("/quips"))
	}
	return domain.Invalid("Bạn cần một trang sáng tạo đã công khai để đăng bài ngắn")
}

func (h *Handler) niches(c *httpx.Context) error {
	ctx := c.Ctx()
	list, err := h.Niches.List(ctx, c.Q("q"), c.QInt("category"), c.PageNum())
	if err != nil {
		return err
	}
	cats, err := h.Discovery.Categories(ctx)
	if err != nil {
		return err
	}
	d := httpx.Data{"Title": "Niche", "Niches": list, "Categories": cats}
	if c.Me != nil {
		if d["Joined"], err = h.Niches.Mine(ctx, c.Me.ID); err != nil {
			return err
		}
	}
	return c.Render("public/niches", d)
}

func (h *Handler) niche(c *httpx.Context) error {
	ctx := c.Ctx()
	n, err := h.Niches.Get(ctx, c.Param("slug"))
	if err != nil {
		return err
	}
	feed, err := h.Posts.Feed(ctx, c.Me, repository.PostFilter{Scope: repository.FeedNiche, NicheID: n.ID, Page: c.PageNum(), PerPage: 15, Sort: c.Q("sort"), ShowAdult: c.Me != nil && c.Me.ShowAdult})
	if err != nil {
		return err
	}
	d := httpx.Data{"Title": n.Name, "Niche": n, "Feed": feed}
	if c.Me != nil {
		role, err := h.Niches.Role(ctx, c.Me.ID, n.ID)
		if err != nil {
			return err
		}
		if n.Status == "pending" && role != "moderator" {
			return domain.ErrNotFound
		}
		d["Role"], d["CanRemove"] = role, role == "moderator" || c.Me.Can(domain.PermContent)
	} else if n.Status == "pending" {
		return domain.ErrNotFound
	}
	if c.IsFragment() {
		return c.Block("public/niche", "feed", d)
	}
	if d["Mine"], err = h.myPages(c); err != nil {
		return err
	}
	return c.Render("public/niche", d)
}

func (h *Handler) proposeNiche(c *httpx.Context) error {
	n, err := h.Niches.Propose(c.Ctx(), c.Me, c.Str("name"), c.Str("description"), c.Str("rules"), c.I64("category"))
	if err != nil {
		return err
	}
	return c.Done("Đã gửi đề xuất. Cộng đồng sẽ mở sau khi được duyệt.", "/niches/"+n.Slug)
}

func (h *Handler) joinNiche(c *httpx.Context) error {
	n, joined, err := h.Niches.ToggleJoin(c.Ctx(), c.Me.ID, c.Param("slug"))
	if err != nil {
		return err
	}
	text := "Đã rời cộng đồng"
	if joined {
		text = "Đã tham gia cộng đồng"
	}
	return c.Done(text, "/niches/"+n.Slug)
}

func (h *Handler) removeFromNiche(c *httpx.Context) error {
	if err := h.Niches.RemovePost(c.Ctx(), c.Me, c.Param("slug"), c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã gỡ bài khỏi cộng đồng", "/niches/"+c.Param("slug"))
}

// library gathers what a member kept: purchases, saved and liked posts, history.
func (h *Handler) library(c *httpx.Context) error {
	ctx, tab := c.Ctx(), c.Q("tab")
	d := httpx.Data{"Title": c.T("Thư viện"), "Tab": tab}
	var err error
	switch tab {
	case "liked", "saved":
		scope := repository.FeedSaved
		if tab == "liked" {
			scope = repository.FeedLiked
		}
		d["Feed"], err = h.Posts.Feed(ctx, c.Me, repository.PostFilter{Scope: scope, Page: c.PageNum(), PerPage: 12, ShowAdult: true})
	case "history":
		d["Continue"], err = h.Store.Progress.List(ctx, repository.Where("user_id = ?", c.Me.ID), repository.With("Post", "Post.Creator"), repository.Order("updated_at DESC"), repository.Limit(60))
	default:
		d["Products"], d["Posts"], err = h.Shop.Library(ctx, c.Me)
	}
	if err != nil {
		return err
	}
	return c.Render("public/library", d)
}
