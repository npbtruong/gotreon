package admin

import (
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

func (h *Handler) dashboard(c *httpx.Context) error {
	ctx, now := c.Ctx(), domain.Now()
	from := now.AddDate(0, 0, -30)
	t, err := h.Store.PlatformTotals(ctx, from, from.AddDate(0, 0, -30))
	if err != nil {
		return err
	}
	since := now.AddDate(0, -11, 1-now.Day())
	revenue, err := h.Store.PlatformRevenue(ctx, since)
	if err != nil {
		return err
	}
	signups, err := h.Store.SignupsByMonth(ctx, since)
	if err != nil {
		return err
	}
	top, err := h.Store.TopCreators(ctx, from, 8)
	if err != nil {
		return err
	}
	failed, err := h.Store.JobRuns.Count(ctx, repository.Where("status = ? AND created_at > ?", "failed", now.AddDate(0, 0, -1)))
	if err != nil {
		return err
	}
	logs := []domain.AuditLog{}
	if c.Me.Can(domain.PermAudit) {
		if logs, err = h.Store.AuditLogs.List(ctx, repository.With("Actor"), repository.Order("id DESC"), repository.Limit(8)); err != nil {
			return err
		}
	}
	return render(c, "dashboard", "Tổng quan", httpx.Data{"T": t, "Revenue": months(revenue), "Signups": months(signups), "Top": top, "Logs": logs, "FailedJobs": failed})
}

// --- Users ------------------------------------------------------------------------------------

func (h *Handler) users(c *httpx.Context) error {
	q, status := c.Q("q"), c.Q("status")
	scopes := []repository.Scope{repository.If(q != "", repository.Like(q, "display_name", "email", "username"))}
	switch status {
	case "staff":
		scopes = append(scopes, repository.Where("staff_role_id IS NOT NULL"))
	case "unverified":
		scopes = append(scopes, repository.Where("email_verified_at IS NULL"))
	case "":
	default:
		scopes = append(scopes, repository.Where("status = ?", status))
	}
	rows, err := h.Store.Users.Page(c.Ctx(), c.PageNum(), 30, scopes, repository.With("StaffRole"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "users", "Người dùng", httpx.Data{"Users": rows, "Status": status})
}

func (h *Handler) user(c *httpx.Context) error {
	ctx := c.Ctx()
	u, err := h.Store.Users.Get(ctx, c.ID("id"), repository.With("StaffRole"))
	if err != nil {
		return err
	}
	own := repository.Where("user_id = ?", u.ID)
	d := httpx.Data{"U": u}
	if d["Page"], err = h.Store.Creators.Maybe(ctx, own); err != nil {
		return err
	}
	if d["Memberships"], err = h.Store.Memberships.List(ctx, own, repository.With("Creator", "Tier"), repository.Order("joined_at DESC"), repository.Limit(20)); err != nil {
		return err
	}
	if d["Payments"], err = h.Store.Payments.List(ctx, own, repository.With("Creator"), repository.Order("id DESC"), repository.Limit(10)); err != nil {
		return err
	}
	if d["Sessions"], err = h.Store.Sessions.List(ctx, own, repository.Order("last_seen_at DESC"), repository.Limit(10)); err != nil {
		return err
	}
	if d["Tickets"], err = h.Store.Tickets.List(ctx, own, repository.Order("id DESC"), repository.Limit(10)); err != nil {
		return err
	}
	if d["Reports"], err = h.Store.Reports.List(ctx, repository.Where("target_type = ? AND target_id = ?", "user", u.ID), repository.Order("id DESC"), repository.Limit(10)); err != nil {
		return err
	}
	if d["Logs"], err = h.Store.AuditLogs.List(ctx, repository.Where("target_type = ? AND target_id = ?", "users", u.ID), repository.With("Actor"), repository.Order("id DESC"), repository.Limit(10)); err != nil {
		return err
	}
	d["Section"], d["Title"], d["Account"] = "users", u.DisplayName, d["Page"]
	delete(d, "Page")
	return c.Render("admin/user", d)
}

func (h *Handler) back(c *httpx.Context, text, section string) error {
	return c.Done(text, "/admin/"+section+"/"+c.Param("id"))
}

func (h *Handler) userSuspend(c *httpx.Context) error {
	if err := h.Admin.SuspendUser(c.Ctx(), c.Me, c.ID("id"), c.Str("reason")); err != nil {
		return err
	}
	return h.back(c, "Đã khoá tài khoản", "users")
}

func (h *Handler) userRestore(c *httpx.Context) error {
	if err := h.Admin.RestoreUser(c.Ctx(), c.Me, c.ID("id")); err != nil {
		return err
	}
	return h.back(c, "Đã mở khoá tài khoản", "users")
}

func (h *Handler) userVerify(c *httpx.Context) error {
	if err := h.Admin.VerifyEmail(c.Ctx(), c.Me, c.ID("id")); err != nil {
		return err
	}
	return h.back(c, "Đã xác minh email", "users")
}

func (h *Handler) userResetTOTP(c *httpx.Context) error {
	if err := h.Admin.ResetTOTP(c.Ctx(), c.Me, c.ID("id")); err != nil {
		return err
	}
	return h.back(c, "Đã tắt xác thực hai lớp của tài khoản", "users")
}

func (h *Handler) userSignOut(c *httpx.Context) error {
	if err := h.Admin.SignOut(c.Ctx(), c.Me, c.ID("id")); err != nil {
		return err
	}
	return h.back(c, "Đã đăng xuất mọi thiết bị", "users")
}

func (h *Handler) userMessage(c *httpx.Context) error {
	if err := h.Admin.SendMessage(c.Ctx(), c.ID("id"), c.Str("subject"), c.Str("message")); err != nil {
		return err
	}
	return h.back(c, "Đã gửi thông báo và email", "users")
}

const staffCookie = "gt_staff"

// impersonate opens a read-only session as the user. The staff session is kept in
// its own cookie and comes back when the visit ends.
func (h *Handler) impersonate(c *httpx.Context) error {
	raw, err := h.Admin.Impersonate(c.Ctx(), c.Me, c.ID("id"), c.Client())
	if err != nil {
		return err
	}
	mine, err := c.Cookie(middleware.SessionCookie)
	if err != nil {
		return domain.ErrUnauthorized
	}
	c.SetCookie(staffCookie, mine, 3600)
	c.SetCookie(middleware.SessionCookie, raw, 3600)
	return c.Go("/home")
}

func (h *Handler) impersonateStop(c *httpx.Context) error {
	if c.Session.ImpersonatorID == nil {
		return domain.ErrNotFound
	}
	if raw, err := c.Cookie(middleware.SessionCookie); err == nil {
		if err := h.Auth.Logout(c.Ctx(), raw); err != nil {
			return err
		}
	}
	mine, _ := c.Cookie(staffCookie)
	c.SetCookie(staffCookie, "", -1)
	if _, _, err := h.Auth.Resolve(c.Ctx(), mine); err != nil {
		c.SetCookie(middleware.SessionCookie, "", -1)
		return c.Go("/login")
	}
	c.SetCookie(middleware.SessionCookie, mine, int(h.Config.SessionTTL.Seconds()))
	return c.Go("/admin/users/" + itoa(c.Me.ID))
}

func (h *Handler) privacyRequests(c *httpx.Context) error {
	rows, err := h.Store.PrivacyRequests.Page(c.Ctx(), c.PageNum(), 30, nil, repository.With("User"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "privacy-requests", "Yêu cầu dữ liệu", httpx.Data{"Requests": rows})
}

// --- Creators ----------------------------------------------------------------------------------

func (h *Handler) creators(c *httpx.Context) error {
	q, status := c.Q("q"), c.Q("status")
	scopes := []repository.Scope{repository.If(q != "", repository.Like(q, "name", "slug"))}
	switch status {
	case "review":
		scopes = append(scopes, repository.Where("status_reason = ?", "pending_review"))
	case "adult":
		scopes = append(scopes, repository.Where("is_adult = ?", true))
	case "verified":
		scopes = append(scopes, repository.Where("is_verified = ?", true))
	case "":
	default:
		scopes = append(scopes, repository.Where("status = ?", status))
	}
	rows, err := h.Store.Creators.Page(c.Ctx(), c.PageNum(), 30, scopes, repository.With("User", "Category", "Plan"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "creators", "Nhà sáng tạo", httpx.Data{"Creators": rows, "Status": status})
}

func (h *Handler) creator(c *httpx.Context) error {
	ctx := c.Ctx()
	p, err := h.Store.Creators.Get(ctx, c.ID("id"), repository.With("User", "Category", "Plan"))
	if err != nil {
		return err
	}
	own := repository.Where("creator_id = ?", p.ID)
	d := httpx.Data{"C": p}
	if d["O"], err = h.Insights.Overview(ctx, p.ID); err != nil {
		return err
	}
	if d["Tiers"], err = h.Tiers.List(ctx, p.ID, false); err != nil {
		return err
	}
	if d["Plans"], err = h.Store.Plans.List(ctx, repository.Order("position")); err != nil {
		return err
	}
	if d["Strikes"], err = h.Store.Strikes.List(ctx, own, repository.Order("id DESC")); err != nil {
		return err
	}
	if d["Verifications"], err = h.Store.Verifications.List(ctx, own, repository.Order("id DESC")); err != nil {
		return err
	}
	if d["Payouts"], err = h.Store.Payouts.List(ctx, own, repository.Order("id DESC"), repository.Limit(10)); err != nil {
		return err
	}
	if d["Ledger"], err = h.Store.Ledger.List(ctx, own, repository.Order("id DESC"), repository.Limit(15)); err != nil {
		return err
	}
	if d["Team"], err = h.Store.Team.List(ctx, own, repository.With("User")); err != nil {
		return err
	}
	if d["Posts"], err = h.Store.Posts.List(ctx, own, repository.Order("id DESC"), repository.Limit(10)); err != nil {
		return err
	}
	d["Section"], d["Title"] = "creators", p.Name
	return c.Render("admin/creator", d)
}

func (h *Handler) creatorStatus(c *httpx.Context) error {
	if err := h.Admin.SetCreatorStatus(c.Ctx(), c.ID("id"), domain.CreatorStatus(c.Str("status")), c.Str("reason")); err != nil {
		return err
	}
	return h.back(c, "Đã đổi trạng thái trang", "creators")
}

func (h *Handler) creatorReview(c *httpx.Context) error {
	if err := h.Admin.ReviewPage(c.Ctx(), c.ID("id"), c.Str("decision") == "approve", c.Str("reason")); err != nil {
		return err
	}
	return h.back(c, "Đã gửi kết quả duyệt trang", "creators")
}

func (h *Handler) creatorFlag(c *httpx.Context) error {
	if err := h.Admin.SetCreatorFlag(c.Ctx(), c.Me, c.ID("id"), c.Str("flag")); err != nil {
		return err
	}
	return h.back(c, "Đã cập nhật nhãn của trang", "creators")
}

func (h *Handler) creatorPlan(c *httpx.Context) error {
	if err := h.Admin.SetCreatorPlan(c.Ctx(), c.ID("id"), c.I64("plan")); err != nil {
		return err
	}
	return h.back(c, "Đã đổi gói phí", "creators")
}

func (h *Handler) creatorStrike(c *httpx.Context) error {
	if err := h.Moderation.Strike(c.Ctx(), c.Me.ID, c.ID("id"), nil, c.Str("reason")); err != nil {
		return err
	}
	return h.back(c, "Đã gửi cảnh cáo", "creators")
}
