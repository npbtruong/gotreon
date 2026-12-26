package admin

import (
	"strconv"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func months(p []repository.Point) []repository.Point { return service.Months(p, 12) }

func paymentScope(c *httpx.Context) []repository.Scope {
	q, status, kind := c.Q("q"), c.Q("status"), c.Q("kind")
	like := "%" + q + "%"
	from, to := domain.Days(c.Q("from"), c.Q("to"), c.Zone)
	return []repository.Scope{repository.If(status == "unconfirmed", repository.Where("id IN (SELECT payment_id FROM refunds WHERE unconfirmed = ?)", true)),
		repository.If(status != "" && status != "unconfirmed", repository.Where("status = ?", status)), repository.If(kind != "", repository.Where("kind = ?", kind)),
		repository.If(from != nil, repository.Where("created_at >= ?", from)), repository.If(to != nil, repository.Where("created_at < ?", to)),
		repository.If(q != "", repository.Where("(invoice LIKE ? OR gateway_ref LIKE ? OR user_id IN (SELECT id FROM users WHERE email LIKE ? OR display_name LIKE ?) OR creator_id IN (SELECT id FROM creators WHERE name LIKE ? OR slug LIKE ?))", like, like, like, like, like, like))}
}

func (h *Handler) payments(c *httpx.Context) error {
	rows, err := h.Store.Payments.Page(c.Ctx(), c.PageNum(), 30, paymentScope(c), repository.With("User", "Creator"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "payments", "Giao dịch", httpx.Data{"Payments": rows, "Status": c.Q("status"), "Kind": c.Q("kind"), "From": c.Q("from"), "To": c.Q("to"), "Filter": c.Request.URL.RawQuery})
}

func (h *Handler) paymentsCSV(c *httpx.Context) error {
	scopes := append(paymentScope(c), repository.With("User", "Creator"), repository.Order("id DESC"), repository.Limit(50000))
	rows, err := h.Store.Payments.List(c.Ctx(), scopes...)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(rows))
	for _, p := range rows {
		m := func(v int64) string { return domain.MoneyInput(v, p.Currency) }
		out = append(out, []string{p.Invoice, c.When(p.CreatedAt, "2006-01-02 15:04"), p.User.Email, p.Creator.Slug, p.Kind, string(p.Status), p.Currency, m(p.Total), m(p.Tax), m(p.PlatformFee), m(p.ProcessingFee), m(p.CreatorNet), m(p.Refunded), p.GatewayRef})
	}
	return c.CSV("payments", []string{"Hoá đơn", h.I18n.Format(c.Locale, "Thời gian ({zone})", map[string]string{"zone": c.Zone.String()}), "Email", "Trang", "Loại", "Trạng thái", "Tiền tệ", "Tổng", "Thuế", "Phí nền tảng", "Phí xử lý", "Nhà sáng tạo nhận", "Đã hoàn", "Mã cổng thanh toán"}, out)
}

func (h *Handler) payment(c *httpx.Context) error {
	ctx := c.Ctx()
	p, err := h.Store.Payments.Get(ctx, c.ID("id"), repository.With("User", "Creator", "Tier"))
	if err != nil {
		return err
	}
	d := httpx.Data{"P": p}
	by := repository.Where("payment_id = ?", p.ID)
	if d["Refunds"], err = h.Store.Refunds.List(ctx, by, repository.Order("id")); err != nil {
		return err
	}
	if d["Ledger"], err = h.Store.Ledger.List(ctx, by, repository.Order("id")); err != nil {
		return err
	}
	dispute, err := h.Store.Disputes.Maybe(ctx, by)
	if err != nil {
		return err
	}
	if dispute != nil {
		d["Dispute"] = dispute
	}
	order, err := h.Store.Checkouts.Maybe(ctx, by)
	if err != nil {
		return err
	}
	if order != nil {
		d["Order"] = order
	}
	d["Section"], d["Title"] = "payments", p.Invoice
	return c.Render("admin/payment", d)
}

func (h *Handler) paymentRefund(c *httpx.Context) error {
	p, err := h.Store.Payments.Get(c.Ctx(), c.ID("id"))
	if err != nil {
		return err
	}
	amount, err := c.Money("amount", p.Currency)
	if err != nil {
		return err
	}
	if err := h.Billing.Refund(c.Ctx(), p.ID, 0, amount, c.Me.ID, c.Str("reason")); err != nil {
		return err
	}
	return h.back(c, "Đã hoàn tiền", "payments")
}

// refundSettle closes a refund that the provider never confirmed.
func (h *Handler) refundSettle(c *httpx.Context) error {
	r, err := h.Store.Refunds.Get(c.Ctx(), c.ID("id"))
	if err != nil {
		return err
	}
	if err := h.Billing.SettleRefund(c.Ctx(), r.ID, c.On("sent")); err != nil {
		return err
	}
	return c.Done("Đã ghi nhận khoản hoàn tiền", "/admin/payments/"+strconv.FormatInt(r.PaymentID, 10))
}

// --- Orders paid at VNPay and MoMo -----------------------------------------------------------

func (h *Handler) checkouts(c *httpx.Context) error {
	q, status := c.Q("q"), c.Q("status")
	like := "%" + q + "%"
	rows, err := h.Store.Checkouts.Page(c.Ctx(), c.PageNum(), 30, []repository.Scope{repository.If(status != "", repository.Where("status = ?", status)),
		repository.If(q != "", repository.Where("(ref LIKE ? OR gateway_ref LIKE ? OR user_id IN (SELECT id FROM users WHERE email LIKE ? OR display_name LIKE ?))", like, like, like, like))},
		repository.With("User", "Creator"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	type provider struct {
		Label string
		Test  bool
	}
	on := []provider{}
	for _, g := range h.Redirects {
		on = append(on, provider{g.Label(), !g.Live()})
	}
	return render(c, "checkouts", "Đơn qua cổng", httpx.Data{"Checkouts": rows, "Status": status, "Providers": on})
}

func (h *Handler) checkout(c *httpx.Context) error {
	o, err := h.Store.Checkouts.Get(c.Ctx(), c.ID("id"), repository.With("User", "Creator"))
	if err != nil {
		return err
	}
	d := httpx.Data{"Order": o, "Section": "checkouts", "Title": o.Ref}
	if o.PaymentID != nil {
		if d["Payment"], err = h.Store.Payments.Get(c.Ctx(), *o.PaymentID); err != nil {
			return err
		}
	}
	return c.Render("admin/checkout", d)
}

// told describes the state of an order after an action of staff.
var told = map[domain.CheckoutStatus]string{
	domain.CheckoutPending: "Cổng chưa có kết quả cho đơn này", domain.CheckoutPaid: "Đã nhận tiền, đơn đang được ghi nhận", domain.CheckoutCompleted: "Đơn đã được trả tiền và hoàn tất",
	domain.CheckoutFailed: "Cổng báo đơn này không thành công", domain.CheckoutExpired: "Đơn đã hết hạn và chưa có tiền vào", domain.CheckoutRefundDue: "Cổng chưa trả lời, hệ thống sẽ tự hoàn tiền lại sau",
	domain.CheckoutRefunded: "Cổng đã nhận yêu cầu hoàn tiền", domain.CheckoutReview: "Đơn vẫn cần đối soát",
}

func (h *Handler) checkoutCheck(c *httpx.Context) error {
	o, err := h.Checkouts.Recheck(c.Ctx(), c.ID("id"))
	if err != nil {
		return err
	}
	return h.back(c, told[o.Status], "checkouts")
}

func (h *Handler) checkoutRefund(c *httpx.Context) error {
	o, err := h.Checkouts.RetryRefund(c.Ctx(), c.ID("id"))
	if err != nil {
		return err
	}
	return h.back(c, told[o.Status], "checkouts")
}

func (h *Handler) checkoutResolve(c *httpx.Context) error {
	if err := h.Checkouts.Resolve(c.Ctx(), c.ID("id"), c.Str("refunded") == "1", c.Str("note")); err != nil {
		return err
	}
	return h.back(c, "Đã đóng đơn", "checkouts")
}

func (h *Handler) disputeOpen(c *httpx.Context) error {
	if err := h.Billing.OpenDispute(c.Ctx(), c.ID("id"), c.Str("reason")); err != nil {
		return err
	}
	return h.back(c, "Đã ghi nhận khiếu nại", "payments")
}

func (h *Handler) disputes(c *httpx.Context) error {
	rows, err := h.Store.Disputes.Page(c.Ctx(), c.PageNum(), 30, []repository.Scope{repository.If(c.Q("status") != "", repository.Where("status = ?", c.Q("status")))}, repository.With("Payment", "Payment.User", "Payment.Creator"), repository.Order("status = 'open' DESC, id DESC"))
	if err != nil {
		return err
	}
	return render(c, "disputes", "Khiếu nại thanh toán", httpx.Data{"Disputes": rows, "Status": c.Q("status")})
}

func (h *Handler) disputeResolve(c *httpx.Context) error {
	if err := h.Billing.ResolveDispute(c.Ctx(), c.ID("id"), c.Str("result") == "won", c.Str("evidence")); err != nil {
		return err
	}
	return c.Done("Đã ghi kết quả khiếu nại", "/admin/disputes")
}

func (h *Handler) adjust(c *httpx.Context) error {
	p, err := h.Store.Creators.Get(c.Ctx(), c.ID("id"))
	if err != nil {
		return err
	}
	amount, err := c.Money("amount", p.Currency)
	if err != nil {
		return err
	}
	if c.Str("sign") == "minus" {
		amount = -amount
	}
	if err := h.Admin.Adjust(c.Ctx(), p.ID, amount, c.Str("reason")); err != nil {
		return err
	}
	return h.back(c, "Đã điều chỉnh số dư", "creators")
}

func (h *Handler) subscriptions(c *httpx.Context) error {
	q, status := c.Q("q"), c.Q("status")
	like := "%" + q + "%"
	rows, err := h.Store.Memberships.Page(c.Ctx(), c.PageNum(), 30, []repository.Scope{repository.Where("kind <> ?", domain.KindFree), repository.If(status != "", repository.Where("status = ?", status)),
		repository.If(q != "", repository.Where("(user_id IN (SELECT id FROM users WHERE email LIKE ? OR display_name LIKE ?) OR creator_id IN (SELECT id FROM creators WHERE name LIKE ? OR slug LIKE ?))", like, like, like, like))},
		repository.With("User", "Creator", "Tier"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "subscriptions", "Gói đang chạy", httpx.Data{"Members": rows, "Status": status})
}

func (h *Handler) gifts(c *httpx.Context) error {
	rows, err := h.Store.Gifts.Page(c.Ctx(), c.PageNum(), 30, []repository.Scope{repository.If(c.Q("status") != "", repository.Where("status = ?", c.Q("status"))), repository.If(c.Q("q") != "", repository.Like(c.Q("q"), "code", "recipient_email"))}, repository.With("Creator", "Tier", "Buyer"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "gifts", "Quà tặng", httpx.Data{"Gifts": rows, "Status": c.Q("status")})
}

func (h *Handler) promotions(c *httpx.Context) error {
	rows, err := h.Store.Promotions.Page(c.Ctx(), c.PageNum(), 30, []repository.Scope{repository.If(c.Q("q") != "", repository.Like(c.Q("q"), "title", "code"))}, repository.With("Tier"), repository.Order("active DESC, id DESC"))
	if err != nil {
		return err
	}
	ids := []int64{}
	for _, p := range rows.Items {
		ids = append(ids, p.CreatorID)
	}
	pages, err := h.Store.Creators.List(c.Ctx(), repository.Where("id IN ?", ids))
	if err != nil {
		return err
	}
	names := map[int64]domain.Creator{}
	for _, p := range pages {
		names[p.ID] = p
	}
	return render(c, "promotions", "Khuyến mãi", httpx.Data{"Promotions": rows, "Creators": names, "Now": domain.Now()})
}

// --- Payouts ------------------------------------------------------------------------------------------

func (h *Handler) payoutPage(c *httpx.Context, d httpx.Data) error {
	status := c.Q("status")
	scopes := []repository.Scope{repository.If(status == "", repository.Where("status IN ?", []string{domain.PayoutRequested, domain.PayoutProcessing})), repository.If(status != "" && status != "all", repository.Where("status = ?", status))}
	rows, err := h.Store.Payouts.Page(c.Ctx(), c.PageNum(), 30, scopes, repository.With("Creator"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	d["Payouts"], d["Status"] = rows, status
	return render(c, "payouts", "Chi trả", d)
}

func (h *Handler) payouts(c *httpx.Context) error { return h.payoutPage(c, httpx.Data{}) }

func (h *Handler) payoutProcess(c *httpx.Context) error {
	if err := h.Payouts.Process(c.Ctx(), c.Me, c.ID("id"), c.Str("status"), c.Str("reference"), c.Str("note")); err != nil {
		return err
	}
	return c.Done("Đã cập nhật khoản chi trả", here(c, "/admin/payouts"))
}

// payoutAccount decrypts the account number. It is a POST so that each look is
// written to the audit log.
func (h *Handler) payoutAccount(c *httpx.Context) error {
	p, err := h.Store.Payouts.Get(c.Ctx(), c.ID("id"))
	if err != nil {
		return err
	}
	m, number, err := h.Payouts.AccountNumber(c.Ctx(), p.MethodID)
	if err != nil {
		return err
	}
	return c.Block("admin/payouts", "account", httpx.Data{"Method": m, "Number": number})
}
