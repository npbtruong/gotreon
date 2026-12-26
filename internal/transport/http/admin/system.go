package admin

import (
	"runtime"
	"strconv"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
)

// --- Articles and marketing ---------------------------------------------------------------------

func (h *Handler) articles(c *httpx.Context) error {
	kind, q := c.Q("kind"), c.Q("q")
	rows, err := h.Store.Articles.Page(c.Ctx(), c.PageNum(), 40, []repository.Scope{repository.If(kind != "", repository.Where("kind = ?", kind)), repository.If(q != "", repository.Like(q, "title", "excerpt"))}, repository.Order("kind, section, position, id DESC"))
	if err != nil {
		return err
	}
	return render(c, "articles", "Bài viết trợ giúp", httpx.Data{"Articles": rows, "Kind": kind})
}

func (h *Handler) articleForm(c *httpx.Context) error {
	a, title := &domain.Article{Kind: "help"}, "Bài mới"
	if id := c.ID("id"); id != 0 {
		var err error
		if a, err = h.Store.Articles.Get(c.Ctx(), id); err != nil {
			return err
		}
		title = "Sửa bài"
	}
	d := httpx.Data{"A": a, "Section": "articles", "Title": c.T(title)}
	return c.Render("admin/article-form", d)
}

func (h *Handler) articleSave(c *httpx.Context) error {
	a := domain.Article{Kind: c.Str("kind"), Slug: c.Str("slug"), Title: c.Str("title"), Section: c.Str("section"), Excerpt: c.Str("excerpt"), BodyHTML: c.Str("body_html"), Published: c.On("published"), Position: c.Num("position")}
	a.ID = c.I64("id")
	saved, err := h.Admin.SaveArticle(c.Ctx(), c.Me, a)
	if err != nil {
		return err
	}
	return c.Done("Đã lưu bài", "/admin/articles/"+itoa(saved.ID))
}

func (h *Handler) templates(c *httpx.Context) error {
	rows, err := h.Admin.EmailTemplates(c.Ctx())
	if err != nil {
		return err
	}
	return render(c, "email-templates", "Mẫu email", httpx.Data{"Templates": rows})
}

func (h *Handler) templateSave(c *httpx.Context) error {
	if err := h.Admin.SaveTemplate(c.Ctx(), c.Param("key"), c.Str("subject"), c.Str("body")); err != nil {
		return err
	}
	return c.Done("Đã lưu mẫu email", "/admin/email-templates#"+c.Param("key"))
}

func (h *Handler) announcements(c *httpx.Context) error {
	rows, err := h.Store.Announcements.List(c.Ctx(), repository.Order("id DESC"), repository.Limit(100))
	if err != nil {
		return err
	}
	return render(c, "announcements", "Thông báo hệ thống", httpx.Data{"Rows": rows, "Now": domain.Now()})
}

func (h *Handler) announcementSave(c *httpx.Context) error {
	a := domain.Announcement{Title: c.Str("title"), Body: c.Str("text"), TitleEN: c.Str("title_en"), BodyEN: c.Str("text_en"), LinkURL: c.Str("link_url"), Audience: c.Str("audience"), Level: c.Str("level"), StartsAt: domain.Now(), EndsAt: c.Time("ends_at"), Active: c.On("active")}
	if t := c.Time("starts_at"); t != nil {
		a.StartsAt = *t
	}
	a.ID = c.I64("id")
	if err := h.Admin.SaveAnnouncement(c.Ctx(), a); err != nil {
		return err
	}
	return c.Done("Đã lưu thông báo", "/admin/announcements")
}

func (h *Handler) announcementDelete(c *httpx.Context) error {
	if err := h.Admin.DeleteAnnouncement(c.Ctx(), c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá thông báo", "/admin/announcements")
}

func (h *Handler) featured(c *httpx.Context) error {
	ctx, q := c.Ctx(), c.Q("q")
	on, err := h.Store.Creators.List(ctx, repository.Where("is_featured = ?", true), repository.With("Category"), repository.Order("name"))
	if err != nil {
		return err
	}
	found := []domain.Creator{}
	if q != "" {
		if found, err = h.Store.Creators.List(ctx, repository.Where("status = ? AND is_featured = ?", domain.CreatorPublished, false), repository.Like(q, "name", "slug"), repository.With("Category"), repository.Limit(20)); err != nil {
			return err
		}
	}
	return render(c, "featured", "Trang nổi bật", httpx.Data{"Featured": on, "Found": found})
}

func (h *Handler) featureToggle(c *httpx.Context) error {
	if err := h.Admin.SetCreatorFlag(c.Ctx(), c.Me, c.ID("id"), "is_featured"); err != nil {
		return err
	}
	return c.Done("Đã cập nhật danh sách nổi bật", here(c, "/admin/featured"))
}

func (h *Handler) categories(c *httpx.Context) error {
	rows, err := h.Store.Categories.List(c.Ctx(), repository.Order("position, name"))
	if err != nil {
		return err
	}
	return render(c, "categories", "Danh mục", httpx.Data{"Categories": rows, "Icons": h.View.Icons()})
}

func (h *Handler) categorySave(c *httpx.Context) error {
	cat := domain.Category{Slug: c.Str("slug"), Name: c.Str("name"), Icon: c.Str("icon"), Description: c.Str("description"), Position: c.Num("position"), Active: c.On("active")}
	cat.ID = c.I64("id")
	if !h.View.HasIcon(cat.Icon) {
		return domain.InvalidField("icon", "Biểu tượng không tồn tại")
	}
	if err := h.Admin.SaveCategory(c.Ctx(), cat); err != nil {
		return err
	}
	return c.Done("Đã lưu danh mục", "/admin/categories")
}

// --- Settings ----------------------------------------------------------------------------------------

func (h *Handler) settings(c *httpx.Context) error {
	values := map[string]string{}
	groups := []string{}
	for _, s := range service.SettingDefs {
		values[s.Key] = h.Platform.Setting(c.Ctx(), s.Key)
		if len(groups) == 0 || groups[len(groups)-1] != s.Group {
			groups = append(groups, s.Group)
		}
	}
	return render(c, "settings", "Cấu hình", httpx.Data{"Defs": service.SettingDefs, "Groups": groups, "Values": values})
}

func (h *Handler) settingsSave(c *httpx.Context) error {
	values := map[string]string{}
	for _, s := range service.SettingDefs {
		values[s.Key] = c.Str(s.Key)
	}
	if err := h.Platform.SaveSettings(c.Ctx(), values); err != nil {
		return err
	}
	return c.Done("Đã lưu cấu hình", "/admin/settings")
}

func (h *Handler) flags(c *httpx.Context) error {
	rows, err := h.Store.Flags.List(c.Ctx(), repository.Order("key"))
	if err != nil {
		return err
	}
	return render(c, "flags", "Bật tắt tính năng", httpx.Data{"FlagRows": rows})
}

func (h *Handler) flagSave(c *httpx.Context) error {
	if err := h.Platform.SaveFlag(c.Ctx(), c.Param("key"), c.On("enabled"), c.Num("rollout")); err != nil {
		return err
	}
	return c.Done("Đã cập nhật tính năng", "/admin/flags")
}

func (h *Handler) financeSettings(c *httpx.Context) error {
	ctx := c.Ctx()
	plans, err := h.Store.Plans.List(ctx, repository.Order("position, id"))
	if err != nil {
		return err
	}
	cur, err := h.Store.Currencies.List(ctx, repository.Order("code"))
	if err != nil {
		return err
	}
	tax, err := h.Store.TaxRates.List(ctx, repository.Order("country"))
	if err != nil {
		return err
	}
	return render(c, "finance-settings", "Phí, tiền tệ và thuế", httpx.Data{"Plans": plans, "Currencies": cur, "Taxes": tax})
}

// bps reads a percentage such as "8.5" as basis points.
func bps(c *httpx.Context, k string) (int, error) {
	f, err := strconv.ParseFloat(c.Str(k), 64)
	if err != nil || f < 0 || f > 100 {
		return 0, domain.InvalidField(k, "Tỷ lệ phần trăm không hợp lệ")
	}
	return int(f*100 + 0.5), nil
}

func (h *Handler) planSave(c *httpx.Context) error {
	fee, err := bps(c, "fee")
	if err != nil {
		return err
	}
	processing, err := bps(c, "processing")
	if err != nil {
		return err
	}
	fixed, err := c.Money("fixed", "USD")
	if err != nil {
		return err
	}
	p := domain.Plan{Code: c.Str("plan_code"), Name: c.Str("name"), Description: c.Str("description"), FeeBps: fee, ProcessingBps: processing, ProcessingFixed: fixed, IsDefault: c.On("is_default"), Active: c.On("active"), Position: c.Num("position")}
	p.ID = c.I64("id")
	if err := h.Admin.SavePlan(c.Ctx(), p); err != nil {
		return err
	}
	return c.Done("Đã lưu gói phí", "/admin/finance-settings")
}

func (h *Handler) currencySave(c *httpx.Context) error {
	code := c.Str("currency")
	price, err := c.Money("min_price", code)
	if err != nil {
		return err
	}
	payout, err := c.Money("min_payout", code)
	if err != nil {
		return err
	}
	rate, _ := strconv.ParseFloat(c.Str("rate"), 64)
	if err := h.Admin.SaveCurrency(c.Ctx(), domain.Currency{Code: code, Name: c.Str("name"), RateToUSD: rate, MinPrice: price, MinPayout: payout, Active: c.On("active")}); err != nil {
		return err
	}
	return c.Done("Đã lưu tiền tệ", "/admin/finance-settings#currencies")
}

func (h *Handler) taxSave(c *httpx.Context) error {
	rate, err := bps(c, "rate")
	if err != nil {
		return err
	}
	if err := h.Admin.SaveTax(c.Ctx(), domain.TaxRate{Country: c.Str("country"), Name: c.Str("name"), RateBps: rate, Active: c.On("active")}); err != nil {
		return err
	}
	return c.Done("Đã lưu thuế suất", "/admin/finance-settings#taxes")
}

// --- Staff ---------------------------------------------------------------------------------------------

func (h *Handler) staff(c *httpx.Context) error {
	rows, err := h.Store.Users.List(c.Ctx(), repository.Where("staff_role_id IS NOT NULL"), repository.With("StaffRole"), repository.Order("display_name"))
	if err != nil {
		return err
	}
	roles, err := h.Store.StaffRoles.List(c.Ctx(), repository.Order("is_system DESC, name"))
	if err != nil {
		return err
	}
	return render(c, "staff", "Nhân sự và phân quyền", httpx.Data{"Staff": rows, "Roles": roles, "Permissions": domain.AllPermissions})
}

func (h *Handler) staffSave(c *httpx.Context) error {
	id := c.I64("user")
	if id == 0 {
		email, err := service.NormalizeEmail(c.Str("email"))
		if err != nil {
			return err
		}
		u, err := h.Store.Users.Maybe(c.Ctx(), repository.Where("email = ?", email))
		if err != nil {
			return err
		}
		if u == nil {
			return domain.InvalidField("email", "Chưa có tài khoản với email này")
		}
		id = u.ID
	}
	if err := h.Admin.SetStaffRole(c.Ctx(), c.Me, id, c.I64("role")); err != nil {
		return err
	}
	return c.Done("Đã cập nhật quyền nhân sự", "/admin/staff")
}

func (h *Handler) roleSave(c *httpx.Context) error {
	if err := h.Admin.SaveRole(c.Ctx(), c.Me, c.I64("id"), c.Str("name"), c.Str("description"), c.Strs("permissions")); err != nil {
		return err
	}
	return c.Done("Đã lưu vai trò", "/admin/staff#roles")
}

func (h *Handler) roleDelete(c *httpx.Context) error {
	if err := h.Admin.DeleteRole(c.Ctx(), c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá vai trò", "/admin/staff#roles")
}

// --- Developers, jobs, logs -----------------------------------------------------------------------------

func (h *Handler) clients(c *httpx.Context) error {
	rows, err := h.Store.OAuthClients.Page(c.Ctx(), c.PageNum(), 30, []repository.Scope{repository.If(c.Q("q") != "", repository.Like(c.Q("q"), "name", "client_id"))}, repository.With("User"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	tokens, err := h.Store.APITokens.Count(c.Ctx(), repository.Where("revoked_at IS NULL"))
	if err != nil {
		return err
	}
	return render(c, "clients", "Ứng dụng API", httpx.Data{"Clients": rows, "TokenCount": tokens})
}

func (h *Handler) clientToggle(c *httpx.Context) error {
	if err := h.Admin.ToggleClient(c.Ctx(), c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã cập nhật ứng dụng", "/admin/clients")
}

func (h *Handler) webhooks(c *httpx.Context) error {
	rows, err := h.Store.HookDeliveries.Page(c.Ctx(), c.PageNum(), 40, []repository.Scope{repository.If(c.Q("status") != "", repository.Where("status = ?", c.Q("status")))}, repository.With("Webhook"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "webhooks", "Nhật ký webhook", httpx.Data{"Rows": rows, "Status": c.Q("status")})
}

func (h *Handler) emails(c *httpx.Context) error {
	rows, err := h.Store.Emails.Page(c.Ctx(), c.PageNum(), 40, []repository.Scope{repository.If(c.Q("status") != "", repository.Where("status = ?", c.Q("status"))), repository.If(c.Q("q") != "", repository.Like(c.Q("q"), "recipient", "subject"))}, repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "emails", "Nhật ký email", httpx.Data{"Emails": rows, "Status": c.Q("status"), "Mailer": h.Mailer.Name()})
}

func (h *Handler) retry(queue, back string) httpx.Handler {
	return func(c *httpx.Context) error {
		if err := h.Admin.Retry(c.Ctx(), queue, c.ID("id")); err != nil {
			return err
		}
		return c.Done("Đã đưa vào hàng đợi gửi lại", here(c, back))
	}
}

func (h *Handler) jobs(c *httpx.Context) error {
	last := map[string]domain.JobRun{}
	for _, j := range h.Jobs.Jobs {
		r, err := h.Store.JobRuns.Maybe(c.Ctx(), repository.Where("name = ?", j.Name), repository.Order("id DESC"))
		if err != nil {
			return err
		}
		if r != nil {
			last[j.Name] = *r
		}
	}
	rows, err := h.Store.JobRuns.Page(c.Ctx(), c.PageNum(), 30, []repository.Scope{repository.If(c.Q("status") != "", repository.Where("status = ?", c.Q("status")))}, repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "jobs", "Tác vụ nền", httpx.Data{"JobList": h.Jobs.Jobs, "Last": last, "Runs": rows, "Status": c.Q("status")})
}

func (h *Handler) jobRun(c *httpx.Context) error {
	n, err := h.Jobs.RunNow(c.Ctx(), c.Param("name"))
	if err != nil {
		return err
	}
	return c.Done(h.I18n.Format(c.Locale, "Tác vụ đã chạy xong, xử lý {n} mục", map[string]string{"n": strconv.Itoa(n)}), "/admin/jobs")
}

func (h *Handler) auditLog(c *httpx.Context) error {
	q := c.Q("q")
	rows, err := h.Store.AuditLogs.Page(c.Ctx(), c.PageNum(), 50, []repository.Scope{repository.If(q != "", repository.Where("(action LIKE ? OR detail LIKE ? OR ip = ? OR actor_id IN (SELECT id FROM users WHERE email LIKE ? OR display_name LIKE ?))", "%"+q+"%", "%"+q+"%", q, "%"+q+"%", "%"+q+"%"))},
		repository.With("Actor"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "audit", "Nhật ký quản trị", httpx.Data{"Logs": rows})
}

var started = time.Now()

func (h *Handler) system(c *httpx.Context) error {
	ctx := c.Ctx()
	sizes, err := h.Store.TableSizes(ctx)
	if err != nil {
		return err
	}
	bytes, err := h.Store.DatabaseBytes(ctx)
	if err != nil {
		return err
	}
	type check struct {
		Name, Detail string
		OK           bool
	}
	probe := func(err error) (string, bool) {
		if err != nil {
			return err.Error(), false
		}
		return "", true
	}
	dbErr, dbOK := probe(h.Store.Ping(ctx))
	cacheErr, cacheOK := probe(h.Cache.Ping(ctx))
	mail, card, clips := "", "", ""
	if h.Mailer.Name() == "log" {
		mail = c.T("Chưa nối máy chủ email, không ai nhận được email")
	}
	if h.Gateway.Name() == "sandbox" {
		card = c.T("Thẻ thử, không thu tiền thật")
	}
	if !h.Media.HasFFmpeg() {
		clips = c.T("Chưa cài. Video không có ảnh bìa tự động và nhà sáng tạo không cắt được clip.")
	}
	checks := []check{{"SQLite", dbErr, dbOK}, {"Cache (" + h.Cache.Name() + ")", cacheErr, cacheOK}, {"Email (" + h.Mailer.Name() + ")", mail, mail == ""}, {c.T("Thanh toán (") + h.Gateway.Name() + ")", card, true}, {"ffmpeg", clips, clips == ""}}
	for _, g := range h.Redirects {
		mode := "chế độ thử"
		if g.Live() {
			mode = "tiền thật"
		}
		checks = append(checks, check{g.Label(), c.T(mode), true})
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	queued, err := h.Store.Emails.Count(ctx, repository.Where("status = ?", "queued"))
	if err != nil {
		return err
	}
	hooks, err := h.Store.HookDeliveries.Count(ctx, repository.Where("status = ?", "queued"))
	if err != nil {
		return err
	}
	return render(c, "system", "Hệ thống", httpx.Data{"Checks": checks, "Sizes": sizes, "Bytes": bytes, "GoVersion": runtime.Version(), "Routines": runtime.NumGoroutine(), "Heap": int64(mem.HeapAlloc),
		"Uptime": int(time.Since(started).Seconds()), "QueuedEmails": queued, "QueuedHooks": hooks, "Env": h.Config.Env})
}
