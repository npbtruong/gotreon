package admin

import (
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
)

// content browses posts, comments and products across the platform.
func (h *Handler) content(c *httpx.Context) error {
	ctx, kind, q, status := c.Ctx(), c.Q("kind"), c.Q("q"), c.Q("status")
	byStatus := repository.If(status != "", repository.Where("status = ?", status))
	d := httpx.Data{"Kind": kind, "Status": status}
	var err error
	switch kind {
	case "comment":
		d["Comments"], err = h.Store.Comments.Page(ctx, c.PageNum(), 30, []repository.Scope{byStatus, repository.If(q != "", repository.Like(q, "body"))}, repository.With("User", "Post"), repository.Order("id DESC"))
	case "product":
		d["Products"], err = h.Store.Products.Page(ctx, c.PageNum(), 30, []repository.Scope{byStatus, repository.If(q != "", repository.Like(q, "title"))}, repository.With("Creator"), repository.Order("id DESC"))
	default:
		d["Kind"] = "post"
		d["Posts"], err = h.Store.Posts.Page(ctx, c.PageNum(), 30, []repository.Scope{byStatus, repository.If(q != "", repository.Like(q, "title", "teaser"))}, repository.With("Creator"), repository.Order("id DESC"))
	}
	if err != nil {
		return err
	}
	return render(c, "content", "Nội dung", d)
}

func contentKind(c *httpx.Context) (string, error) {
	switch k := c.Param("kind"); k {
	case "post", "comment", "product":
		return k, nil
	}
	return "", domain.ErrNotFound // accounts and pages need their own permission
}

func (h *Handler) contentRemove(c *httpx.Context) error {
	kind, err := contentKind(c)
	if err != nil {
		return err
	}
	if err := h.Admin.RemoveContent(c.Ctx(), kind, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã gỡ nội dung", here(c, "/admin/content?kind="+kind))
}

func (h *Handler) contentRestore(c *httpx.Context) error {
	kind, err := contentKind(c)
	if err != nil {
		return err
	}
	if err := h.Admin.RestoreContent(c.Ctx(), kind, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã khôi phục nội dung", here(c, "/admin/content?kind="+kind))
}

func (h *Handler) terms(c *httpx.Context) error {
	rows, err := h.Store.BlockedTerms.List(c.Ctx(), repository.Order("term"))
	if err != nil {
		return err
	}
	return render(c, "terms", "Từ khoá bị chặn", httpx.Data{"Terms": rows})
}

func (h *Handler) termSave(c *httpx.Context) error {
	if err := h.Admin.SaveTerm(c.Ctx(), c.Str("term"), c.Str("action")); err != nil {
		return err
	}
	return c.Done("Đã thêm từ khoá", "/admin/terms")
}

func (h *Handler) termDelete(c *httpx.Context) error {
	if err := h.Admin.DeleteTerm(c.Ctx(), c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá từ khoá", "/admin/terms")
}

func (h *Handler) niches(c *httpx.Context) error {
	q, status := c.Q("q"), c.Q("status")
	rows, err := h.Store.Niches.Page(c.Ctx(), c.PageNum(), 30, []repository.Scope{repository.If(status != "", repository.Where("status = ?", status)), repository.If(q != "", repository.Like(q, "name", "description"))},
		repository.With("Category"), repository.Order("status = 'pending' DESC, member_count DESC"))
	if err != nil {
		return err
	}
	return render(c, "niches", "Niche", httpx.Data{"Niches": rows, "Status": status})
}

func (h *Handler) nicheStatus(c *httpx.Context) error {
	if err := h.Admin.SetNicheStatus(c.Ctx(), c.ID("id"), c.Str("status")); err != nil {
		return err
	}
	return c.Done("Đã cập nhật cộng đồng", here(c, "/admin/niches"))
}

// --- Reports and strikes ------------------------------------------------------------------------

func (h *Handler) reports(c *httpx.Context) error {
	status := c.Q("status")
	if status == "" {
		status = "open"
	}
	rows, err := h.Store.Reports.Page(c.Ctx(), c.PageNum(), 20, []repository.Scope{repository.Where("status = ?", status), repository.If(c.Q("reason") != "", repository.Where("reason = ?", c.Q("reason")))},
		repository.With("Reporter", "Handler"), repository.Order("CASE reason WHEN 'minor' THEN 0 WHEN 'violence' THEN 1 ELSE 2 END, id"))
	if err != nil {
		return err
	}
	return render(c, "reports", "Báo cáo vi phạm", httpx.Data{"Reports": rows, "Status": status, "Reason": c.Q("reason")})
}

func (h *Handler) reportResolve(c *httpx.Context) error {
	if err := h.Moderation.Resolve(c.Ctx(), c.Me, c.ID("id"), c.Str("action"), c.Str("note")); err != nil {
		return err
	}
	return c.Done("Đã xử lý báo cáo", here(c, "/admin/reports"))
}

func (h *Handler) strikes(c *httpx.Context) error {
	status := c.Q("status")
	rows, err := h.Store.Strikes.Page(c.Ctx(), c.PageNum(), 30, []repository.Scope{repository.If(status != "", repository.Where("appeal_status = ?", status))}, repository.With("Creator"), repository.Order("appeal_status = 'pending' DESC, id DESC"))
	if err != nil {
		return err
	}
	return render(c, "strikes", "Cảnh cáo và kháng nghị", httpx.Data{"Strikes": rows, "Status": status})
}

func (h *Handler) strikeAnswer(c *httpx.Context) error {
	if err := h.Moderation.AnswerAppeal(c.Ctx(), c.ID("id"), c.Str("decision") == "accept", c.Str("reply")); err != nil {
		return err
	}
	return c.Done("Đã trả lời kháng nghị", here(c, "/admin/strikes"))
}

// --- Verification -------------------------------------------------------------------------------

func (h *Handler) verifications(c *httpx.Context) error {
	status := c.Q("status")
	if status == "" {
		status = "pending"
	}
	rows, err := h.Store.Verifications.Page(c.Ctx(), c.PageNum(), 20, []repository.Scope{repository.Where("status = ?", status)}, repository.With("Creator"), repository.Order("id"))
	if err != nil {
		return err
	}
	docs := map[int64]*domain.Media{}
	for _, v := range rows.Items {
		if v.DocumentID != "" {
			if m, err := h.Media.Get(c.Ctx(), v.DocumentID); err == nil {
				docs[v.ID] = m
			}
		}
	}
	return render(c, "verifications", "Xác minh và thuế", httpx.Data{"Rows": rows, "Docs": docs, "Status": status})
}

func (h *Handler) verificationReview(c *httpx.Context) error {
	if err := h.Moderation.ReviewVerification(c.Ctx(), c.Me, c.ID("id"), c.Str("decision") == "approve", c.Str("note")); err != nil {
		return err
	}
	return c.Done("Đã gửi kết quả xác minh", here(c, "/admin/verifications"))
}

// --- Support ---------------------------------------------------------------------------------------

func (h *Handler) tickets(c *httpx.Context) error {
	status, q := c.Q("status"), c.Q("q")
	if status == "" {
		status = "open"
	}
	rows, err := h.Store.Tickets.Page(c.Ctx(), c.PageNum(), 30, []repository.Scope{repository.If(status != "all", repository.Where("status = ?", status)), repository.If(q != "", repository.Like(q, "subject")),
		repository.If(c.Q("mine") != "", repository.Where("assignee_id = ?", c.Me.ID))}, repository.With("User", "Assignee"), repository.Order("CASE priority WHEN 'urgent' THEN 0 WHEN 'high' THEN 1 WHEN 'normal' THEN 2 ELSE 3 END, updated_at DESC"))
	if err != nil {
		return err
	}
	return render(c, "tickets", "Hỗ trợ khách hàng", httpx.Data{"Tickets": rows, "Status": status, "Mine": c.Q("mine")})
}

func (h *Handler) ticket(c *httpx.Context) error {
	ctx := c.Ctx()
	t, err := h.Support.Get(ctx, c.ID("id"), 0)
	if err != nil {
		return err
	}
	staff, err := h.Store.Users.List(ctx, repository.Where("staff_role_id IS NOT NULL"), repository.Order("display_name"))
	if err != nil {
		return err
	}
	d := httpx.Data{"Ticket": t, "Staff": staff}
	if t.PaymentID != nil {
		if d["Payment"], err = h.Store.Payments.Get(ctx, *t.PaymentID); err != nil {
			return err
		}
	}
	d["Section"], d["Title"] = "tickets", t.Subject
	return c.Render("admin/ticket", d)
}

func (h *Handler) ticketReply(c *httpx.Context) error {
	t, err := h.Support.Get(c.Ctx(), c.ID("id"), 0)
	if err != nil {
		return err
	}
	if err := h.Support.Reply(c.Ctx(), c.Me, t, c.Str("body"), true, c.On("internal")); err != nil {
		return err
	}
	return h.back(c, "Đã gửi trả lời", "tickets")
}

func (h *Handler) ticketStatus(c *httpx.Context) error {
	assignee := c.I64("assignee")
	if err := h.Support.SetStatus(c.Ctx(), c.ID("id"), domain.TicketStatus(c.Str("status")), c.Str("priority"), &assignee); err != nil {
		return err
	}
	return h.back(c, "Đã cập nhật yêu cầu", "tickets")
}
