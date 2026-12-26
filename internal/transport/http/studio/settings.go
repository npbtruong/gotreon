package studio

import (
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

func (h *Handler) page(c *httpx.Context) error {
	full, err := h.Creators.BySlug(c.Ctx(), c.Creator.Slug)
	if err != nil {
		return err
	}
	cats, err := h.Discovery.Categories(c.Ctx())
	if err != nil {
		return err
	}
	return render(c, "page", "Trang của bạn", httpx.Data{"C": full, "Categories": cats, "BaseURL": h.Config.BaseURL})
}

func (h *Handler) pageSave(c *httpx.Context) error {
	in := service.PageInput{Name: c.Str("name"), Slug: c.Str("slug"), Tagline: c.Str("tagline"), About: c.Str("about"), IntroVideo: c.Str("intro_video"), AccentColor: c.Str("accent_color"), Layout: c.Str("layout"),
		Tags: c.Str("tags"), CategoryID: c.I64("category"), LinkLabels: c.PostFormArray("link_label"), LinkURLs: c.PostFormArray("link_url")}
	if err := h.Creators.UpdatePage(c.Ctx(), c.Creator, in); err != nil {
		return err
	}
	middleware.SwitchPage(c, c.Creator.Slug) // the address may have changed
	return c.Done("Đã lưu trang", "/studio/page")
}

func (h *Handler) pageImage(c *httpx.Context) error {
	field, width := "avatar_url", 512
	if c.Param("field") == "cover" {
		field, width = "cover_url", 1920
	}
	f, err := c.File("file")
	if err != nil {
		return err
	}
	m, err := h.Media.Upload(c.Ctx(), service.UploadInput{UserID: c.Me.ID, CreatorID: &c.Creator.ID, Header: f, Public: true, ImageOnly: true, MaxWidth: width})
	if err != nil {
		return err
	}
	if err := h.Creators.SetImage(c.Ctx(), c.Creator, field, h.Media.URL(m)); err != nil {
		return err
	}
	return c.Done("Đã cập nhật ảnh", "/studio/page")
}

func (h *Handler) publish(c *httpx.Context) error {
	pending, err := h.Creators.Publish(c.Ctx(), c.Creator)
	if err != nil {
		return err
	}
	if pending {
		return c.Done("Đã gửi trang để duyệt. Bạn sẽ nhận thông báo khi có kết quả.", "/studio")
	}
	return c.Done("Trang của bạn đã công khai!", "/studio")
}

func (h *Handler) unpublish(c *httpx.Context) error {
	if err := h.Creators.Unpublish(c.Ctx(), c.Creator); err != nil {
		return err
	}
	return c.Done("Trang đã được ẩn", "/studio/settings")
}

func (h *Handler) pauseBilling(c *httpx.Context) error {
	if err := h.Creators.PauseBilling(c.Ctx(), c.Creator, c.Num("months")); err != nil {
		return err
	}
	if c.Num("months") == 0 {
		return c.Done("Đã thu phí trở lại", "/studio/settings")
	}
	return c.Done("Đã tạm dừng thu phí mọi thành viên", "/studio/settings")
}

// --- Goals and recommendations ------------------------------------------------------------------

func (h *Handler) goals(c *httpx.Context) error {
	rows, err := h.Creators.Goals(c.Ctx(), c.Creator)
	if err != nil {
		return err
	}
	return render(c, "goals", "Mục tiêu", httpx.Data{"Goals": rows})
}

func (h *Handler) goalSave(c *httpx.Context) error {
	g := domain.Goal{Kind: c.Str("kind"), Title: c.Str("title"), Description: c.Str("description"), Target: c.I64("target")}
	if g.Kind == "monthly_earnings" {
		var err error
		if g.Target, err = c.Money("target", c.Creator.Currency); err != nil {
			return err
		}
	}
	g.ID = c.I64("id")
	if err := h.Creators.SaveGoal(c.Ctx(), c.Creator, g); err != nil {
		return err
	}
	return c.Done("Đã lưu mục tiêu", "/studio/goals")
}

func (h *Handler) goalDelete(c *httpx.Context) error {
	if err := h.Creators.DeleteGoal(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá mục tiêu", "/studio/goals")
}

func (h *Handler) recommendations(c *httpx.Context) error {
	rows, err := h.Store.Recommendations.List(c.Ctx(), repository.Where("creator_id = ?", c.Creator.ID), repository.With("Recommended"), repository.Order("id"))
	if err != nil {
		return err
	}
	by, err := h.Store.Creators.List(c.Ctx(), repository.Where("id IN (SELECT creator_id FROM creator_recommendations WHERE recommended_id = ?)", c.Creator.ID), repository.Order("name"))
	if err != nil {
		return err
	}
	return render(c, "recommendations", "Giới thiệu trang khác", httpx.Data{"Rows": rows, "By": by})
}

func (h *Handler) recommend(c *httpx.Context) error {
	if err := h.Creators.Recommend(c.Ctx(), c.Creator, c.Str("slug"), c.Str("note")); err != nil {
		return err
	}
	return c.Done("Đã thêm trang giới thiệu", "/studio/recommendations")
}

func (h *Handler) unrecommend(c *httpx.Context) error {
	if err := h.Creators.Unrecommend(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã bỏ giới thiệu", "/studio/recommendations")
}

// --- Team -------------------------------------------------------------------------------------------

func (h *Handler) team(c *httpx.Context) error {
	rows, err := h.Store.Team.List(c.Ctx(), repository.Where("creator_id = ?", c.Creator.ID), repository.With("User"), repository.Order("id"))
	if err != nil {
		return err
	}
	owner, err := h.Store.Users.Get(c.Ctx(), c.Creator.UserID)
	if err != nil {
		return err
	}
	return render(c, "team", "Nhóm quản lý", httpx.Data{"Team": rows, "Owner": owner})
}

func (h *Handler) teamInvite(c *httpx.Context) error {
	if err := h.Creators.Invite(c.Ctx(), c.Creator, c.Me, c.Str("email"), c.Str("role")); err != nil {
		return err
	}
	return c.Done("Đã gửi lời mời", "/studio/team")
}

func (h *Handler) teamRole(c *httpx.Context) error {
	if err := h.Creators.SetTeamRole(c.Ctx(), c.Creator.ID, c.ID("id"), c.Str("role")); err != nil {
		return err
	}
	return c.Done("Đã đổi vai trò", "/studio/team")
}

func (h *Handler) teamRemove(c *httpx.Context) error {
	if err := h.Creators.RemoveTeam(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá khỏi nhóm", "/studio/team")
}

// --- Rules, strikes, webhooks -------------------------------------------------------------------------

func (h *Handler) settings(c *httpx.Context) error {
	strikes, err := h.Store.Strikes.List(c.Ctx(), repository.Where("creator_id = ?", c.Creator.ID), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "settings", "Cài đặt trang", httpx.Data{"Strikes": strikes, "StrikeLimit": h.Platform.Int(c.Ctx(), "strikes_to_suspend"), "BaseURL": h.Config.BaseURL})
}

func (h *Handler) settingsSave(c *httpx.Context) error {
	in := service.CommunityInput{CommentPolicy: c.Str("comment_policy"), MessagePolicy: c.Str("message_policy"), BlockedWords: c.Str("blocked_words"), Welcome: c.Str("welcome"), HoldLinks: c.On("hold_links"),
		AllowGifts: c.On("allow_gifts"), AllowDiscovery: c.On("allow_discovery"), ShowMemberCount: c.On("show_member_count"), ShowEarnings: c.On("show_earnings"), Adult: c.On("adult")}
	if err := h.Creators.UpdateCommunity(c.Ctx(), c.Creator, in); err != nil {
		return err
	}
	return c.Done("Đã lưu cài đặt", "/studio/settings")
}

func (h *Handler) appeal(c *httpx.Context) error {
	if err := h.Moderation.Appeal(c.Ctx(), c.Creator.ID, c.ID("id"), c.Str("text")); err != nil {
		return err
	}
	return c.Done("Đã gửi kháng nghị", "/studio/settings#strikes")
}

func (h *Handler) webhookPage(c *httpx.Context, secret string) error {
	rows, err := h.Store.Webhooks.List(c.Ctx(), repository.Where("creator_id = ?", c.Creator.ID), repository.Order("id"))
	if err != nil {
		return err
	}
	log, err := h.Store.HookDeliveries.List(c.Ctx(), repository.Where("webhook_id IN (SELECT id FROM webhooks WHERE creator_id = ?)", c.Creator.ID), repository.With("Webhook"), repository.Order("id DESC"), repository.Limit(30))
	if err != nil {
		return err
	}
	return render(c, "webhooks", "Webhook", httpx.Data{"Webhooks": rows, "Deliveries": log, "Secret": secret, "Events": domain.WebhookEvents})
}

func (h *Handler) webhooks(c *httpx.Context) error { return h.webhookPage(c, "") }

func (h *Handler) webhookSave(c *httpx.Context) error {
	secret, err := h.Developer.SaveWebhook(c.Ctx(), c.Creator.ID, c.I64("id"), c.Str("url"), c.Strs("events"), c.On("active"))
	if err != nil {
		return err
	}
	if secret != "" {
		return h.webhookPage(c, secret) // shown once
	}
	return c.Done("Đã lưu webhook", "/studio/webhooks")
}

func (h *Handler) webhookTest(c *httpx.Context) error {
	if err := h.Developer.TestWebhook(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã gửi sự kiện thử. Kết quả hiện trong nhật ký sau vài giây.", "/studio/webhooks")
}

func (h *Handler) webhookDelete(c *httpx.Context) error {
	if err := h.Developer.DeleteWebhook(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá webhook", "/studio/webhooks")
}
