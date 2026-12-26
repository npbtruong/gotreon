package studio

import (
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
)

func (h *Handler) insights(c *httpx.Context) error {
	months := int(c.QInt("months"))
	if months != 3 && months != 6 && months != 24 {
		months = 12
	}
	r, err := h.Insights.Report(c.Ctx(), c.Creator.ID, months)
	if err != nil {
		return err
	}
	return render(c, "insights", "Phân tích", httpx.Data{"R": r, "Months": months})
}

// --- Tiers and benefits -------------------------------------------------------------------------

func (h *Handler) tiers(c *httpx.Context) error {
	rows, err := h.Tiers.List(c.Ctx(), c.Creator.ID, false)
	if err != nil {
		return err
	}
	benefits, err := h.Tiers.Benefits(c.Ctx(), c.Creator.ID)
	if err != nil {
		return err
	}
	cur, err := h.Platform.Currency(c.Ctx(), c.Creator.Currency)
	if err != nil {
		return err
	}
	return render(c, "tiers", "Hạng thành viên", httpx.Data{"Tiers": rows, "Benefits": benefits, "Min": cur.MinPrice})
}

func (h *Handler) tierSave(c *httpx.Context) error {
	price, err := c.Money("price", c.Creator.Currency)
	if err != nil {
		return err
	}
	t := &domain.Tier{}
	if id := c.I64("id"); id != 0 {
		if t, err = h.Tiers.Get(c.Ctx(), c.Creator.ID, id); err != nil {
			return err
		}
	}
	t.Name, t.Description, t.PriceMinor = c.Str("name"), c.Str("description"), price
	t.AnnualEnabled, t.AnnualDiscount, t.TrialDays, t.SeatLimit = c.On("annual"), c.Num("annual_discount"), c.Num("trial_days"), c.I64("seat_limit")
	t.ImageURL, t.NeedsShipping, t.Recommended, t.WelcomeMessage = c.Str("image"), c.On("shipping"), c.On("recommended"), c.Str("welcome")
	t.Status = domain.TierDraft
	if c.On("published") {
		t.Status = domain.TierPublished
	}
	if err := h.Tiers.Save(c.Ctx(), c.Creator, t, c.IDs("benefits")); err != nil {
		return err
	}
	return c.Done("Đã lưu hạng thành viên", "/studio/tiers")
}

func (h *Handler) tierArchive(c *httpx.Context) error {
	if err := h.Tiers.Archive(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã ngừng bán hạng này. Thành viên hiện tại vẫn giữ quyền lợi.", "/studio/tiers")
}

func (h *Handler) tierMove(c *httpx.Context) error {
	if err := h.Tiers.Move(c.Ctx(), c.Creator.ID, c.ID("id"), c.Str("dir") == "up"); err != nil {
		return err
	}
	return c.Go("/studio/tiers")
}

func (h *Handler) benefitSave(c *httpx.Context) error {
	b := domain.Benefit{Title: c.Str("title"), Description: c.Str("description"), Kind: c.Str("kind"), Deliverable: c.On("deliverable")}
	b.ID = c.I64("id")
	if err := h.Tiers.SaveBenefit(c.Ctx(), c.Creator.ID, b); err != nil {
		return err
	}
	return c.Done("Đã lưu quyền lợi", "/studio/tiers#benefits")
}

func (h *Handler) benefitDelete(c *httpx.Context) error {
	if err := h.Tiers.DeleteBenefit(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá quyền lợi", "/studio/tiers#benefits")
}

// --- Promotions, gifts, automations ---------------------------------------------------------------

func (h *Handler) promotions(c *httpx.Context) error {
	rows, err := h.Promotions.List(c.Ctx(), c.Creator.ID)
	if err != nil {
		return err
	}
	tiers, err := h.Tiers.List(c.Ctx(), c.Creator.ID, false)
	if err != nil {
		return err
	}
	return render(c, "promotions", "Khuyến mãi", httpx.Data{"Promotions": rows, "Tiers": tiers, "Now": domain.Now()})
}

func (h *Handler) promotionSave(c *httpx.Context) error {
	p := &domain.Promotion{Title: c.Str("title"), Kind: c.Str("kind"), Scope: c.Str("scope"), Code: c.Str("code"), TierID: c.OptID("tier_id"), PercentOff: c.Num("percent_off"), Periods: c.Num("periods"),
		TrialDays: c.Num("trial_days"), MaxRedemptions: c.Num("max_redemptions"), StartsAt: domain.Now(), EndsAt: c.Time("ends_at"), Active: true, Retention: c.On("retention")}
	if t := c.Time("starts_at"); t != nil {
		p.StartsAt = *t
	}
	if err := h.Promotions.Save(c.Ctx(), c.Creator.ID, p); err != nil {
		return err
	}
	return c.Done("Đã tạo khuyến mãi", "/studio/promotions")
}

func (h *Handler) promotionToggle(c *httpx.Context) error {
	if err := h.Promotions.Toggle(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã cập nhật khuyến mãi", "/studio/promotions")
}

func (h *Handler) gifts(c *httpx.Context) error {
	rows, err := h.Store.Gifts.Page(c.Ctx(), c.PageNum(), 25, []repository.Scope{repository.Where("creator_id = ?", c.Creator.ID)}, repository.With("Tier", "Buyer"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	tiers, err := h.Tiers.List(c.Ctx(), c.Creator.ID, false)
	if err != nil {
		return err
	}
	return render(c, "gifts", "Quà tặng", httpx.Data{"Gifts": rows, "Tiers": tiers, "BaseURL": h.Config.BaseURL})
}

func (h *Handler) giftSend(c *httpx.Context) error {
	g, err := h.Memberships.CreatorGift(c.Ctx(), c.Me, c.Creator, service.GiftInput{TierID: c.I64("tier_id"), Months: c.Num("months"), Email: c.Str("email"), Message: c.Str("message")})
	if err != nil {
		return err
	}
	return c.Done(h.I18n.Format(c.Locale, "Đã tạo mã quà tặng {code}", map[string]string{"code": g.Code}), "/studio/gifts")
}

func (h *Handler) automations(c *httpx.Context) error {
	rows, err := h.Automations.List(c.Ctx(), c.Creator.ID)
	if err != nil {
		return err
	}
	promos, err := h.Promotions.List(c.Ctx(), c.Creator.ID)
	if err != nil {
		return err
	}
	return render(c, "automations", "Tự động hoá", httpx.Data{"Automations": rows, "Promotions": promos, "Triggers": domain.AutomationTriggers})
}

func (h *Handler) automationSave(c *httpx.Context) error {
	a := domain.Automation{Trigger: c.Str("trigger"), DelayDays: c.Num("delay_days"), Subject: c.Str("subject"), Body: c.Str("body"), PromotionID: c.OptID("promotion_id"), Enabled: c.On("enabled")}
	a.ID = c.I64("id")
	if err := h.Automations.Save(c.Ctx(), c.Creator.ID, a); err != nil {
		return err
	}
	return c.Done("Đã lưu tin nhắn tự động", "/studio/automations")
}

func (h *Handler) automationDelete(c *httpx.Context) error {
	if err := h.Automations.Delete(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá tin nhắn tự động", "/studio/automations")
}

// --- Shop ------------------------------------------------------------------------------------------

func (h *Handler) shop(c *httpx.Context) error {
	rows, err := h.Shop.List(c.Ctx(), c.Creator.ID, false)
	if err != nil {
		return err
	}
	orders, err := h.Shop.Orders(c.Ctx(), c.Creator.ID, c.PageNum())
	if err != nil {
		return err
	}
	return render(c, "shop", "Cửa hàng", httpx.Data{"Products": rows, "Orders": orders})
}

func (h *Handler) productForm(c *httpx.Context) error {
	p, title := &domain.Product{Kind: "download", Status: "published"}, "Sản phẩm mới"
	var err error
	if id := c.ID("id"); id != 0 {
		if p, err = h.Shop.Get(c.Ctx(), id); err != nil {
			return err
		}
		if p.CreatorID != c.Creator.ID {
			return domain.ErrNotFound
		}
		title = "Sửa sản phẩm"
	}
	cols, err := h.Posts.Collections(c.Ctx(), c.Creator.ID, false)
	if err != nil {
		return err
	}
	return render(c, "product-form", title, httpx.Data{"P": p, "Collections": cols})
}

func (h *Handler) productSave(c *httpx.Context) error {
	price, err := c.Money("price", c.Creator.Currency)
	if err != nil {
		return err
	}
	p := &domain.Product{}
	if id := c.I64("id"); id != 0 {
		if p, err = h.Shop.Get(c.Ctx(), id); err != nil {
			return err
		}
		if p.CreatorID != c.Creator.ID {
			return domain.ErrNotFound
		}
		if p.Status == "removed" {
			return domain.Invalid("Sản phẩm đã bị gỡ bởi quản trị viên")
		}
	}
	p.Title, p.Description, p.Kind, p.PriceMinor, p.CoverURL = c.Str("title"), c.Str("description"), c.Str("kind"), price, c.Str("cover")
	p.CollectionID, p.MemberPercent, p.IsAdult, p.Status = c.OptID("collection_id"), c.Num("member_percent"), c.On("is_adult"), "draft"
	if c.On("published") {
		p.Status = "published"
	}
	if err := h.Shop.Save(c.Ctx(), c.Creator, p, c.Strs("media")); err != nil {
		return err
	}
	return c.Done("Đã lưu sản phẩm", "/studio/shop")
}

// --- Sales and payouts --------------------------------------------------------------------------------

func (h *Handler) salesScope(c *httpx.Context) []repository.Scope {
	q, kind, status := c.Q("q"), c.Q("kind"), c.Q("status")
	return []repository.Scope{repository.Where("creator_id = ?", c.Creator.ID), repository.If(kind != "", repository.Where("kind = ?", kind)), repository.If(status != "", repository.Where("status = ?", status)),
		repository.If(q != "", repository.Where("(invoice LIKE ? OR description LIKE ? OR user_id IN (SELECT id FROM users WHERE display_name LIKE ? OR email = ?))", "%"+q+"%", "%"+q+"%", "%"+q+"%", q))}
}

func (h *Handler) sales(c *httpx.Context) error {
	rows, err := h.Store.Payments.Page(c.Ctx(), c.PageNum(), 25, h.salesScope(c), repository.With("User"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "sales", "Giao dịch", httpx.Data{"Payments": rows, "Q": c.Q("q"), "Kind": c.Q("kind"), "Status": c.Q("status")})
}

func (h *Handler) salesCSV(c *httpx.Context) error {
	scopes := append(h.salesScope(c), repository.With("User"), repository.Order("id DESC"), repository.Limit(50000))
	rows, err := h.Store.Payments.List(c.Ctx(), scopes...)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(rows))
	for _, p := range rows {
		m := func(v int64) string { return domain.MoneyInput(v, p.Currency) }
		out = append(out, []string{p.Invoice, c.When(p.CreatedAt, "2006-01-02 15:04"), p.User.DisplayName, p.Kind, p.Description, string(p.Status), p.Currency, m(p.Subtotal), m(p.Discount), m(p.Tax), m(p.Total), m(p.PlatformFee), m(p.ProcessingFee), m(p.CreatorNet), m(p.Refunded)})
	}
	return c.CSV("sales-"+c.Creator.Slug, []string{"Hoá đơn", h.I18n.Format(c.Locale, "Thời gian ({zone})", map[string]string{"zone": c.Zone.String()}), "Khách", "Loại", "Mô tả", "Trạng thái", "Tiền tệ", "Giá", "Giảm", "Thuế", "Tổng", "Phí nền tảng", "Phí xử lý", "Thực nhận", "Đã hoàn"}, out)
}

func (h *Handler) refund(c *httpx.Context) error {
	p, err := h.Store.Payments.First(c.Ctx(), repository.Where("id = ? AND creator_id = ?", c.ID("id"), c.Creator.ID))
	if err != nil {
		return err
	}
	amount, err := c.Money("amount", p.Currency)
	if err != nil {
		return err
	}
	if err := h.Billing.Refund(c.Ctx(), p.ID, c.Creator.ID, amount, c.Me.ID, c.Str("reason")); err != nil {
		return err
	}
	return c.Done("Đã hoàn tiền cho khách", "/studio/sales")
}

func (h *Handler) payouts(c *httpx.Context) error {
	ctx := c.Ctx()
	own := repository.Where("creator_id = ?", c.Creator.ID)
	available, pending, err := h.Store.Balance(ctx, c.Creator.ID, domain.Now())
	if err != nil {
		return err
	}
	d := httpx.Data{"Available": available, "Pending": pending, "HoldDays": h.Platform.Int(ctx, "payout_hold_days"), "NeedsID": h.Platform.Bool(ctx, "payout_requires_id") && !c.Creator.IsVerified}
	if d["Methods"], err = h.Store.PayoutMethods.List(ctx, own, repository.Order("is_default DESC, id")); err != nil {
		return err
	}
	if d["Payouts"], err = h.Store.Payouts.List(ctx, own, repository.Order("id DESC"), repository.Limit(24)); err != nil {
		return err
	}
	if d["Ledger"], err = h.Store.Ledger.Page(ctx, c.PageNum(), 20, []repository.Scope{own}, repository.Order("id DESC")); err != nil {
		return err
	}
	if d["Statements"], err = h.Store.Statements(ctx, c.Creator.ID); err != nil {
		return err
	}
	if d["Verifications"], err = h.Store.Verifications.List(ctx, own, repository.Order("id DESC"), repository.Limit(10)); err != nil {
		return err
	}
	if d["Currency"], err = h.Platform.Currency(ctx, c.Creator.Currency); err != nil {
		return err
	}
	return render(c, "payouts", "Thu nhập và chi trả", d)
}

func (h *Handler) payoutRequest(c *httpx.Context) error {
	amount, err := c.Money("amount", c.Creator.Currency)
	if err != nil {
		return err
	}
	if _, err := h.Payouts.Request(c.Ctx(), c.Creator, amount, false); err != nil {
		return err
	}
	return c.Done("Đã gửi yêu cầu rút tiền", "/studio/payouts")
}

func (h *Handler) payoutAuto(c *httpx.Context) error {
	if err := h.Payouts.SetAuto(c.Ctx(), c.Creator.ID, c.On("auto")); err != nil {
		return err
	}
	return c.Done("Đã lưu lịch rút tiền", "/studio/payouts")
}

func (h *Handler) payoutMethodAdd(c *httpx.Context) error {
	if err := h.Payouts.AddMethod(c.Ctx(), c.Creator.ID, service.PayoutMethodInput{Kind: c.Str("kind"), Holder: c.Str("holder"), Bank: c.Str("bank"), Account: c.Str("account")}); err != nil {
		return err
	}
	return c.Done("Đã thêm nơi nhận tiền", "/studio/payouts")
}

func (h *Handler) payoutMethodDefault(c *httpx.Context) error {
	if err := h.Payouts.SetDefault(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã đổi nơi nhận tiền mặc định", "/studio/payouts")
}

func (h *Handler) payoutMethodDelete(c *httpx.Context) error {
	if err := h.Payouts.RemoveMethod(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá nơi nhận tiền", "/studio/payouts")
}

func (h *Handler) statementsCSV(c *httpx.Context) error {
	rows, err := h.Store.Statements(c.Ctx(), c.Creator.ID)
	if err != nil {
		return err
	}
	m := func(v int64) string { return domain.MoneyInput(v, c.Creator.Currency) }
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{r.Month, c.Creator.Currency, m(r.Earnings), m(r.Refunds), m(r.Disputes), m(r.Adjusted), m(r.Net()), m(r.Payouts)})
	}
	return c.CSV("statements-"+c.Creator.Slug, []string{"Tháng", "Tiền tệ", "Thu nhập", "Hoàn tiền", "Khiếu nại", "Điều chỉnh", "Thực nhận", "Chi trả"}, out)
}

func (h *Handler) verification(c *httpx.Context) error {
	in := service.VerificationInput{Kind: c.Str("kind"), LegalName: c.Str("legal_name"), EntityType: c.Str("entity_type"), Country: c.Str("country"), TaxForm: c.Str("tax_form"), Number: c.Str("number")}
	f, err := c.File("document")
	if err != nil {
		return err
	}
	if f != nil {
		// Without a creator id the scan stays out of the media library of the team.
		m, err := h.Media.Upload(c.Ctx(), service.UploadInput{UserID: c.Me.ID, Header: f})
		if err != nil {
			return err
		}
		in.DocumentID = m.ID
	}
	if err := h.Creators.SubmitVerification(c.Ctx(), c.Creator, in); err != nil {
		return err
	}
	return c.Done("Đã gửi hồ sơ. Chúng tôi sẽ phản hồi trong 1–3 ngày.", "/studio/payouts#verification")
}
