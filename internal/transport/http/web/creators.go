package web

import (
	"net/url"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

// source classifies where a visitor came from for the traffic report.
func source(c *httpx.Context) string {
	if s := c.Q("ref"); s == "widget" || s == "email" {
		return s
	}
	u, err := url.Parse(c.Request.Referer())
	if err != nil || u.Host == "" {
		return "direct"
	}
	if u.Host == c.Request.Host {
		first := strings.SplitN(strings.Trim(u.Path, "/"), "/", 2)[0]
		switch first {
		case "home", "explore", "search", "quips", "niches":
			return first
		}
		return "internal"
	}
	for _, s := range []string{"facebook.", "instagram.", "t.co", "twitter.", "x.com", "tiktok.", "youtube.", "threads.", "reddit.", "zalo."} {
		if strings.Contains(u.Host, s) {
			return "social"
		}
	}
	return "external"
}

// visible loads a page for the public. Drafts are only shown to their team.
func (h *Handler) visible(c *httpx.Context) (page *domain.Creator, manages bool, err error) {
	page, err = h.Creators.BySlug(c.Ctx(), c.Param("slug"))
	if err != nil {
		return nil, false, err
	}
	if c.Me != nil {
		rows, err := h.Creators.ManagedBy(c.Ctx(), c.Me.ID)
		if err != nil {
			return nil, false, err
		}
		for _, r := range rows {
			manages = manages || r.CreatorID == page.ID
		}
	}
	if !page.IsPublished() && !manages && !c.Me.Can(domain.PermCreators) {
		return nil, false, domain.ErrNotFound
	}
	return page, manages, nil
}

// creator serves every tab of a creator page.
func (h *Handler) creator(tab string) httpx.Handler {
	return func(c *httpx.Context) error {
		ctx := c.Ctx()
		page, manages, err := h.visible(c)
		if err != nil {
			return err
		}
		d := httpx.Data{"Title": page.Name, "Creator": page, "Tab": tab, "Manages": manages, "Description": page.Tagline, "Image": page.CoverURL}
		if page.IsAdult && !manages && !adultOK(c) {
			return c.Render("public/adult", d)
		}
		if tab == "posts" {
			f := repository.PostFilter{Scope: repository.FeedCreator, CreatorID: page.ID, Kind: c.Q("kind"), Tag: c.Q("tag"), Query: c.Q("q"), Sort: c.Q("sort"), Page: c.PageNum(), PerPage: 12, ShowAdult: true}
			if d["Feed"], err = h.Posts.Feed(ctx, c.Me, f); err != nil {
				return err
			}
			if c.IsFragment() {
				return c.Block("public/creator", "posts", d)
			}
			if d["Tags"], err = h.Discovery.Tags(ctx, page.ID, 12); err != nil {
				return err
			}
		}
		if err := h.creatorShell(c, page, d); err != nil {
			return err
		}
		if err := h.creatorTab(c, tab, page, d); err != nil {
			return err
		}
		if !manages && c.Request.Method == "GET" {
			h.Creators.TrackView(ctx, page.ID, 0, c.Visitor(), source(c))
		}
		return c.Render("public/creator", d)
	}
}

// creatorShell loads the header: membership, tiers, offer, goals.
func (h *Handler) creatorShell(c *httpx.Context, page *domain.Creator, d httpx.Data) (err error) {
	ctx := c.Ctx()
	if c.Me != nil {
		m, err := h.Memberships.Find(ctx, c.Me.ID, page.ID)
		if err != nil {
			return err
		}
		if m.Live() {
			d["Membership"] = m
		}
	}
	if d["Tiers"], err = h.Tiers.List(ctx, page.ID, true); err != nil {
		return err
	}
	if d["Offer"], err = h.Promotions.Public(ctx, page.ID); err != nil {
		return err
	}
	if d["Goals"], err = h.Creators.Goals(ctx, page); err != nil {
		return err
	}
	if page.ShowEarnings {
		if d["MRR"], err = h.Store.MonthlyRecurring(ctx, page.ID); err != nil {
			return err
		}
	}
	d["HasAudio"], err = h.Store.Posts.Exists(ctx, repository.Where("creator_id = ? AND kind = ? AND status = ?", page.ID, domain.PostAudio, domain.PostPublished))
	return err
}

func (h *Handler) creatorTab(c *httpx.Context, tab string, page *domain.Creator, d httpx.Data) (err error) {
	ctx := c.Ctx()
	switch tab {
	case "about":
		d["Recommended"], err = h.Store.Recommendations.List(ctx, repository.Where("creator_id = ?", page.ID), repository.With("Recommended"), repository.Order("id"))
	case "membership":
		d["Code"] = c.Q("code")
	case "collections":
		d["Collections"], err = h.Posts.Collections(ctx, page.ID, true)
	case "collection":
		col, err := h.Store.Collections.First(ctx, repository.Where("id = ? AND creator_id = ? AND is_published = ?", c.ID("id"), page.ID, true))
		if err != nil {
			return err
		}
		d["Collection"], d["Title"] = col, col.Title+" · "+page.Name
		if d["Feed"], err = h.Posts.Feed(ctx, c.Me, repository.PostFilter{Scope: repository.FeedCreator, CreatorID: page.ID, CollectionID: col.ID, Page: c.PageNum(), PerPage: 24, ShowAdult: true}); err != nil {
			return err
		}
		product, err := h.Store.Products.Maybe(ctx, repository.Where("collection_id = ? AND status = ?", col.ID, "published"))
		if err != nil {
			return err
		}
		d["Product"] = product
	case "shop":
		d["Products"], err = h.Shop.List(ctx, page.ID, true)
	case "quips":
		d["Feed"], err = h.Posts.Feed(ctx, c.Me, repository.PostFilter{Scope: repository.FeedCreator, CreatorID: page.ID, Kind: domain.PostQuip, Page: c.PageNum(), PerPage: 15, ShowAdult: true})
	case "podcast":
		if d["Feed"], err = h.Posts.Feed(ctx, c.Me, repository.PostFilter{Scope: repository.FeedCreator, CreatorID: page.ID, Kind: domain.PostAudio, Page: c.PageNum(), PerPage: 20, ShowAdult: true}); err != nil {
			return err
		}
		d["FeedURL"], err = h.feedURL(c, page)
	case "chats":
		d["Chats"], err = h.Chats.RoomsOf(ctx, c.Me, page.ID)
	}
	return err
}

// feedURL is the podcast address: public for guests, personal for members.
func (h *Handler) feedURL(c *httpx.Context, page *domain.Creator) (string, error) {
	base := h.Config.BaseURL + "/rss/" + page.Slug
	if c.Me == nil {
		return base, nil
	}
	t := &domain.FeedToken{UserID: c.Me.ID, CreatorID: page.ID, Token: security.Token(24)}
	if _, err := h.Store.FeedTokens.CreateIgnore(c.Ctx(), t); err != nil {
		return "", err
	}
	t, err := h.Store.FeedTokens.First(c.Ctx(), repository.Where("user_id = ? AND creator_id = ?", c.Me.ID, page.ID))
	if err != nil {
		return "", err
	}
	return base + "?auth=" + t.Token, nil
}

const adultCookie = "gt_adult"

// adultOK reports whether the reader confirmed being 18 or older.
func adultOK(c *httpx.Context) bool {
	if c.Me != nil && c.Me.ShowAdult {
		return true
	}
	if c.Q("adult") == "yes" {
		c.SetCookie(adultCookie, "1", 24*3600)
		return true
	}
	v, _ := c.Cookie(adultCookie)
	return v == "1"
}

func (h *Handler) profile(c *httpx.Context) error {
	u, members, err := h.Users.PublicProfile(c.Ctx(), c.Param("username"), c.Me)
	if err != nil {
		return err
	}
	page, err := h.Store.Creators.Maybe(c.Ctx(), repository.Where("user_id = ? AND status = ?", u.ID, domain.CreatorPublished))
	if err != nil {
		return err
	}
	d := httpx.Data{"Title": u.DisplayName, "User": u, "Memberships": members, "UserPage": page}
	if d["Niches"], err = h.Niches.Mine(c.Ctx(), u.ID); err != nil {
		return err
	}
	if c.Me != nil {
		if d["Blocked"], err = h.Store.UserBlocks.Exists(c.Ctx(), repository.Where("blocker_id = ? AND blocked_id = ?", c.Me.ID, u.ID)); err != nil {
			return err
		}
	}
	return c.Render("public/profile", d)
}

// --- Opening a page and joining a team ------------------------------------------------------

func (h *Handler) createForm(c *httpx.Context) error {
	if own, err := h.Store.Creators.Exists(c.Ctx(), repository.Where("user_id = ?", c.Me.ID)); err != nil {
		return err
	} else if own {
		return c.Go("/studio")
	}
	cats, err := h.Discovery.Categories(c.Ctx())
	if err != nil {
		return err
	}
	cur, err := h.Platform.Currencies(c.Ctx())
	if err != nil {
		return err
	}
	return c.Render("public/create", httpx.Data{"Title": c.T("Mở trang sáng tạo"), "Categories": cats, "Currencies": cur, "Slug": domain.Slugify(c.Me.DisplayName)})
}

func (h *Handler) create(c *httpx.Context) error {
	page, err := h.Creators.Create(c.Ctx(), c.Me, c.Str("name"), c.Str("slug"), c.Str("currency"), c.I64("category"), c.On("adult"))
	if err != nil {
		return err
	}
	middleware.SwitchPage(c, page.Slug)
	return c.Done("Trang của bạn đã được tạo. Hoàn thành vài bước để công khai.", "/studio")
}

func (h *Handler) invite(c *httpx.Context) error {
	t, err := h.Store.Team.First(c.Ctx(), repository.Where("token_hash = ? AND accepted_at IS NULL", security.Hash(c.Param("token"))), repository.With("Creator"))
	if err != nil {
		return domain.Invalid("Lời mời không hợp lệ hoặc đã được sử dụng")
	}
	return c.Render("public/invite", httpx.Data{"Title": c.T("Lời mời quản lý trang"), "Invite": t, "Token": c.Param("token")})
}

func (h *Handler) acceptInvite(c *httpx.Context) error {
	t, err := h.Creators.AcceptInvite(c.Ctx(), c.Me, c.Param("token"))
	if err != nil {
		return err
	}
	middleware.SwitchPage(c, t.Creator.Slug)
	return c.Done("Bạn đã tham gia nhóm quản lý", "/studio")
}
