package web

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/payment"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

func (h *Handler) checkoutRoutes(me *gin.RouterGroup) {
	me.POST("/c/:id/join", h.H(h.joinFree))
	me.POST("/c/:id/leave", h.H(h.leave))
	me.GET("/checkout/:tier", h.H(h.checkout))
	me.GET("/checkout/:tier/quote", h.H(h.quote))
	me.POST("/checkout/:tier", h.H(h.subscribe))
	me.GET("/checkout/done/:id", h.H(h.subscribed))

	shop := me.Group("/shop")
	shop.GET("/buy/:type/:id", h.H(h.buyForm))
	shop.GET("/buy/:type/:id/quote", h.H(h.buyQuote))
	shop.POST("/buy/:type/:id", h.H(h.buy))

	gifts := me.Group("/gifts", middleware.Flag(h.App, domain.FlagGifts))
	gifts.GET("/:id/quote", h.H(h.giftQuote))
	gifts.POST("/:id", h.H(h.buyGift))
	gifts.GET("/sent/:code", h.H(h.giftSent))
	me.POST("/gift/:code", h.H(h.redeemGift))
}

func (h *Handler) creatorByID(c *httpx.Context) (*domain.Creator, error) {
	return h.Store.Creators.Get(c.Ctx(), c.ID("id"), repository.With("User"))
}

func (h *Handler) joinFree(c *httpx.Context) error {
	page, err := h.creatorByID(c)
	if err != nil {
		return err
	}
	if _, err := h.Memberships.JoinFree(c.Ctx(), c.Me, page); err != nil {
		return err
	}
	return c.Done("Bạn đã tham gia miễn phí. Bài mới sẽ xuất hiện ở trang chủ.", page.URL())
}

func (h *Handler) leave(c *httpx.Context) error {
	page, err := h.creatorByID(c)
	if err != nil {
		return err
	}
	if err := h.Memberships.Leave(c.Ctx(), c.Me.ID, page.ID); err != nil {
		return err
	}
	return c.Done("Bạn đã rời trang này", page.URL())
}

// tier loads the tier of a checkout with its creator.
func (h *Handler) tier(c *httpx.Context) (*domain.Tier, *domain.Creator, error) {
	t, err := h.Store.Tiers.Get(c.Ctx(), c.ID("tier"))
	if err != nil {
		return nil, nil, err
	}
	page, err := h.Store.Creators.Get(c.Ctx(), t.CreatorID, repository.With("User"))
	return t, page, err
}

func (h *Handler) subscribeInput(c *httpx.Context, currency string, get func(string) string) (service.SubscribeInput, error) {
	in := service.SubscribeInput{TierID: c.ID("tier"), Cadence: domain.Cadence(get("cadence")), Code: get("code")}
	in.MethodID, _ = strconv.ParseInt(get("method"), 10, 64)
	in.AddressID, _ = strconv.ParseInt(get("address"), 10, 64)
	amount, err := domain.ParseMoney(get("amount"), currency)
	in.Amount = amount
	return in, err
}

func (h *Handler) checkout(c *httpx.Context) error {
	ctx := c.Ctx()
	t, page, err := h.tier(c)
	if err != nil {
		return err
	}
	in, err := h.subscribeInput(c, page.Currency, c.Q)
	if err != nil {
		return err
	}
	q, m, err := h.Memberships.Quote(ctx, c.Me, page, in)
	var note string
	if err != nil && in.Code != "" { // a stale code in a link must not block the page
		note = err.Error()
		in.Code = ""
		q, m, err = h.Memberships.Quote(ctx, c.Me, page, in)
	}
	if err != nil {
		c.Flash("error", err.Error())
		return c.Go(page.URL() + "/membership")
	}
	d := httpx.Data{"Title": c.T("Thanh toán"), "Creator": page, "Tier": t, "Quote": q, "Membership": m, "Code": in.Code, "CodeError": note, "Recurring": true}
	if err := h.paymentData(c, d); err != nil {
		return err
	}
	if err := h.dong(c, d, q.Total, page.Currency); err != nil {
		return err
	}
	if t.NeedsShipping {
		if d["Addresses"], err = h.Store.Addresses.List(ctx, repository.Where("user_id = ?", c.Me.ID), repository.Order("is_default DESC, id")); err != nil {
			return err
		}
	}
	return c.Render("public/checkout", d)
}

// paymentData adds the ways to pay: saved cards, the test cards of the sandbox and
// the providers with their own payment page.
func (h *Handler) paymentData(c *httpx.Context, d httpx.Data) (err error) {
	if d["Methods"], err = h.Billing.Methods(c.Ctx(), c.Me.ID); err != nil {
		return err
	}
	switch h.Gateway.Name() {
	case "sandbox":
		d["TestCards"] = payment.TestCards
	case "none":
		d["Methods"], d["NoCards"] = nil, true
	}
	d["Providers"] = providers(h.Redirects)
	return nil
}

// quote refreshes the summary while the buyer changes options.
func (h *Handler) quote(c *httpx.Context) error {
	_, page, err := h.tier(c)
	if err != nil {
		return err
	}
	in, err := h.subscribeInput(c, page.Currency, c.Q)
	if err != nil {
		return err
	}
	q, m, err := h.Memberships.Quote(c.Ctx(), c.Me, page, in)
	if err != nil {
		return err
	}
	d := httpx.Data{"Quote": q, "Creator": page, "Membership": m}
	if err := h.dong(c, d, q.Total, page.Currency); err != nil {
		return err
	}
	return c.Partial("quote", d)
}

// withCard pays with the chosen card, or saves the one typed in the form first. When
// the purchase fails the typed card is forgotten again.
func (h *Handler) withCard(c *httpx.Context, pay func(card int64) error) error {
	if !typedCard(c) {
		return pay(c.I64("method"))
	}
	card, err := h.newCard(c)
	if err != nil {
		return err
	}
	if err := pay(card); err != nil {
		h.Billing.DropMethod(c.Ctx(), c.Me.ID, card)
		return err
	}
	return nil
}

func typedCard(c *httpx.Context) bool { return c.Str("method") == "new" }

// newCard saves the card typed into the form.
func (h *Handler) newCard(c *httpx.Context) (int64, error) {
	m, err := h.Billing.AddCard(c.Ctx(), c.Me.ID, service.CardInput{Number: c.Str("card"), CVC: c.Str("cvc"), Month: c.Num("exp_month"), Year: c.Num("exp_year")})
	if err != nil {
		return 0, err
	}
	return m.ID, nil
}

func (h *Handler) address(c *httpx.Context) (int64, error) {
	if c.Str("address") != "new" {
		return c.I64("address"), nil
	}
	a, err := h.Users.SaveAddress(c.Ctx(), c.Me.ID, addressForm(c))
	if err != nil {
		return 0, err
	}
	return a.ID, nil
}

func addressForm(c *httpx.Context) domain.Address {
	a := domain.Address{FullName: c.Str("full_name"), Phone: c.Str("phone"), Line1: c.Str("line1"), Line2: c.Str("line2"), City: c.Str("city"), Region: c.Str("region"), Postcode: c.Str("postcode"), Country: c.Str("country")}
	a.ID = c.I64("id")
	return a
}

func (h *Handler) subscribe(c *httpx.Context) error {
	t, page, err := h.tier(c)
	if err != nil {
		return err
	}
	in, err := h.subscribeInput(c, page.Currency, c.Str)
	if err != nil {
		return err
	}
	// Price first: a wrong code or a sold-out tier is no reason to save anything.
	if _, _, err := h.Memberships.Quote(c.Ctx(), c.Me, page, in); err != nil {
		return err
	}
	ship := func() (err error) {
		if t.NeedsShipping {
			in.AddressID, err = h.address(c)
		}
		return err
	}
	if gateway := h.redirect(c); gateway != "" {
		if err := ship(); err != nil {
			return err
		}
		return h.payElsewhere(c, gateway, service.Purchase{Subscribe: &in}, c.Referer("/checkout/"+c.Param("tier")))
	}
	return h.withCard(c, func(card int64) error {
		if err := ship(); err != nil {
			return err
		}
		in.MethodID = card
		m, _, err := h.Memberships.Subscribe(c.Ctx(), c.Me, page, in)
		if err != nil {
			return err
		}
		return c.Go("/checkout/done/" + strconv.FormatInt(m.ID, 10))
	})
}

func (h *Handler) subscribed(c *httpx.Context) error {
	m, err := h.Memberships.Get(c.Ctx(), c.Me.ID, c.ID("id"))
	if err != nil {
		return err
	}
	rooms, err := h.Chats.RoomsOf(c.Ctx(), c.Me, m.CreatorID)
	if err != nil {
		return err
	}
	return c.Render("public/subscribed", httpx.Data{"Title": c.T("Cảm ơn bạn"), "M": m, "Creator": m.Creator, "Chats": rooms})
}

// --- Shop ------------------------------------------------------------------------------------------

func (h *Handler) product(c *httpx.Context) error {
	ctx := c.Ctx()
	p, err := h.Shop.Get(ctx, c.ID("id"))
	if err != nil {
		return err
	}
	owned, err := h.Shop.Owns(ctx, c.Me, p)
	if err != nil {
		return err
	}
	if (p.Status != "published" || !p.Creator.IsPublished()) && !owned && !c.Me.Can(domain.PermContent) {
		return domain.ErrNotFound
	}
	d := httpx.Data{"Title": p.Title, "Product": p, "Creator": p.Creator, "Owned": owned, "Description": p.Description, "Image": p.CoverURL}
	if p.Status == "published" {
		if d["Item"], err = h.Shop.Quote(ctx, c.Me, domain.ItemProduct, p.ID, ""); err != nil {
			return err
		}
	}
	if p.CollectionID != nil {
		if d["Feed"], err = h.Posts.Feed(ctx, c.Me, repository.PostFilter{Scope: repository.FeedCreator, CreatorID: p.CreatorID, CollectionID: *p.CollectionID, PerPage: 24, ShowAdult: true}); err != nil {
			return err
		}
	}
	return c.Render("public/product", d)
}

func (h *Handler) buyForm(c *httpx.Context) error {
	it, err := h.Shop.Quote(c.Ctx(), c.Me, c.Param("type"), c.ID("id"), "")
	if err != nil {
		return err
	}
	if it.Owned {
		return c.Go(it.URL)
	}
	d := httpx.Data{"Title": c.T("Thanh toán"), "Item": it, "Creator": it.Creator}
	if err := h.paymentData(c, d); err != nil {
		return err
	}
	if err := h.dong(c, d, it.Total, it.Creator.Currency); err != nil {
		return err
	}
	return c.Render("public/buy", d)
}

func (h *Handler) buyQuote(c *httpx.Context) error {
	it, err := h.Shop.Quote(c.Ctx(), c.Me, c.Param("type"), c.ID("id"), c.Q("code"))
	if err != nil {
		return err
	}
	d := httpx.Data{"Item": it}
	if err := h.dong(c, d, it.Total, it.Creator.Currency); err != nil {
		return err
	}
	return c.Partial("item-quote", d)
}

func (h *Handler) buy(c *httpx.Context) error {
	if _, err := h.Shop.Quote(c.Ctx(), c.Me, c.Param("type"), c.ID("id"), c.Str("code")); err != nil {
		return err
	}
	in := service.ItemInput{Type: c.Param("type"), ID: c.ID("id"), Code: c.Str("code")}
	if gateway := h.redirect(c); gateway != "" {
		return h.payElsewhere(c, gateway, service.Purchase{Item: &in}, "/shop/buy/"+in.Type+"/"+c.Param("id"))
	}
	return h.withCard(c, func(card int64) error {
		in.MethodID = card
		it, err := h.Shop.Buy(c.Ctx(), c.Me, in)
		if err != nil {
			return err
		}
		return c.Done("Thanh toán thành công. Nội dung đã được mở khoá.", it.URL)
	})
}

// --- Gifts -------------------------------------------------------------------------------------------

func (h *Handler) buyGiftForm(c *httpx.Context) error {
	page, err := h.Creators.BySlug(c.Ctx(), c.Param("slug"))
	if err != nil {
		return err
	}
	tiers, err := h.Tiers.List(c.Ctx(), page.ID, true)
	if err != nil {
		return err
	}
	if !page.IsPublished() || !page.AllowGifts || len(tiers) == 0 {
		return domain.ErrNotFound
	}
	q, err := h.quoteGift(c, page, tiers)
	if err != nil {
		return err
	}
	d := httpx.Data{"Title": c.T("Tặng gói thành viên"), "Creator": page, "Tiers": tiers, "Quote": q}
	if err := h.paymentData(c, d); err != nil {
		return err
	}
	if err := h.dong(c, d, q.Total, page.Currency); err != nil {
		return err
	}
	return c.Render("public/gift-buy", d)
}

func (h *Handler) giftQuote(c *httpx.Context) error {
	page, err := h.creatorByID(c)
	if err != nil {
		return err
	}
	tiers, err := h.Tiers.List(c.Ctx(), page.ID, true)
	if err != nil {
		return err
	}
	if !page.IsPublished() || !page.AllowGifts || len(tiers) == 0 {
		return domain.ErrNotFound
	}
	q, err := h.quoteGift(c, page, tiers)
	if err != nil {
		return err
	}
	d := httpx.Data{"Quote": q, "Creator": page}
	if err := h.dong(c, d, q.Total, page.Currency); err != nil {
		return err
	}
	return c.Partial("gift-quote", d)
}

// quoteGift prices the tier and duration of the query, or the first tier for
// three months when nothing was chosen yet.
func (h *Handler) quoteGift(c *httpx.Context, page *domain.Creator, tiers []domain.Tier) (*service.GiftQuote, error) {
	tier, months := tiers[0].ID, 3
	for _, t := range tiers {
		if t.ID == c.QInt("tier") {
			tier = t.ID
		}
	}
	if n := c.QInt("months"); n != 0 {
		months = int(n)
	}
	return h.Memberships.GiftQuote(c.Ctx(), c.Me, page, tier, months)
}

func (h *Handler) buyGift(c *httpx.Context) error {
	page, err := h.creatorByID(c)
	if err != nil {
		return err
	}
	in := service.GiftInput{TierID: c.I64("tier"), Months: c.Num("months"), Email: c.Str("email"), Message: c.Str("message")}
	if gateway := h.redirect(c); gateway != "" {
		return h.payElsewhere(c, gateway, service.Purchase{Gift: &in}, page.URL()+"/gift")
	}
	return h.withCard(c, func(card int64) error {
		in.MethodID = card
		g, err := h.Memberships.BuyGift(c.Ctx(), c.Me, page, in)
		if err != nil {
			return err
		}
		return c.Go("/gifts/sent/" + g.Code)
	})
}

func (h *Handler) giftSent(c *httpx.Context) error {
	g, err := h.Memberships.Gift(c.Ctx(), c.Param("code"))
	if err != nil {
		return err
	}
	if g.BuyerID != c.Me.ID {
		return domain.ErrNotFound
	}
	return c.Render("public/gift-sent", httpx.Data{"Title": c.T("Quà đã sẵn sàng"), "Gift": g, "Creator": g.Creator})
}

func (h *Handler) giftForm(c *httpx.Context) error {
	if code := c.Q("code"); code != "" {
		return c.Go("/gift/" + code)
	}
	return c.Render("public/gift", httpx.Data{"Title": c.T("Nhận quà tặng")})
}

func (h *Handler) gift(c *httpx.Context) error {
	if err := h.Auth.Limit(c.Ctx(), "gift:"+c.Client().Network(), 30, 3600e9); err != nil {
		return err
	}
	g, err := h.Memberships.Gift(c.Ctx(), c.Param("code"))
	if err != nil {
		c.Flash("error", "Mã quà tặng không đúng")
		return c.Go("/gift")
	}
	return c.Render("public/gift", httpx.Data{"Title": c.T("Nhận quà tặng"), "Gift": g, "Creator": g.Creator})
}

func (h *Handler) redeemGift(c *httpx.Context) error {
	g, err := h.Memberships.Redeem(c.Ctx(), c.Me, c.Param("code"))
	if err != nil {
		return err
	}
	return c.Done("Quà tặng đã được kích hoạt. Chúc bạn vui!", g.Creator.URL())
}
