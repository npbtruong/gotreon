package web

import (
	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/payment"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

// RegisterNotifications mounts the addresses that payment providers call. They run
// before the session, maintenance and rate limit middleware: the sender is a
// server, proves itself with a signature and must always get an answer.
func RegisterNotifications(r *gin.Engine, app *httpx.App) {
	ipn := func(g *gin.Context) {
		status, body := app.Checkouts.Notified(g.Request.Context(), g.Param("gateway"), g.Request)
		if body == nil {
			g.Status(status)
			return
		}
		g.JSON(status, body)
	}
	r.GET("/pay/:gateway/ipn", ipn)                   // VNPay
	r.POST("/pay/:gateway/ipn", middleware.Body, ipn) // MoMo
}

func (h *Handler) orderRoutes(me *gin.RouterGroup) {
	me.GET("/orders/:ref", h.H(h.order))
	me.GET("/orders/:ref/status", h.H(h.orderStatus))
}

// redirect returns the provider chosen in a payment form, or "" for a card.
func (h *Handler) redirect(c *httpx.Context) string {
	if g := h.Redirects.Get(c.Str("method")); g != nil {
		return g.Name()
	}
	return ""
}

// payElsewhere starts an order and sends the buyer to the payment page.
func (h *Handler) payElsewhere(c *httpx.Context, gateway string, p service.Purchase, retry string) error {
	co, err := h.Checkouts.Start(c.Ctx(), c.Me, service.StartInput{Gateway: gateway, Purchase: p, IP: c.ClientIP(), Locale: c.Locale, RetryURL: retry})
	if err != nil {
		return err
	}
	if co.Status == domain.CheckoutCompleted {
		return c.Go(co.ResultURL)
	}
	return c.Leave(co.PayURL)
}

// payReturn receives the buyer from the payment page. The order is updated even
// when the browser is not signed in, for example after a jump from the MoMo app.
func (h *Handler) payReturn(c *httpx.Context) error {
	co, err := h.Checkouts.Returned(c.Ctx(), c.Param("gateway"), c.Request.URL.Query())
	if err != nil {
		return err
	}
	return c.Go("/orders/" + co.Ref)
}

func (h *Handler) loadOrder(c *httpx.Context) (*domain.Checkout, httpx.Data, error) {
	co, err := h.Checkouts.Mine(c.Ctx(), c.Me.ID, c.Param("ref"))
	if err != nil {
		return nil, nil, err
	}
	d := httpx.Data{"Title": c.T("Đơn thanh toán"), "Order": co, "Creator": co.Creator, "Provider": co.Gateway, "Expired": domain.Now().After(co.ExpiresAt)}
	if g := h.Redirects.Get(co.Gateway); g != nil {
		d["Provider"] = g.Label()
	}
	return co, d, nil
}

// orderDone is the page that shows what was bought.
func (h *Handler) orderDone(c *httpx.Context, co *domain.Checkout) error {
	if co.ResultURL == "" { // booked a moment ago, or the server stopped in between
		if co.PaymentID == nil {
			return domain.ErrNotFound
		}
		p, err := h.Store.Payments.Get(c.Ctx(), *co.PaymentID)
		if err != nil {
			return err
		}
		return c.Done("Thanh toán thành công", "/settings/billing/"+p.Invoice)
	}
	return c.Done("Thanh toán thành công", co.ResultURL)
}

func (h *Handler) order(c *httpx.Context) error {
	co, d, err := h.loadOrder(c)
	if err != nil {
		return err
	}
	if co.Status == domain.CheckoutCompleted {
		return h.orderDone(c, co)
	}
	return c.Render("public/order", d)
}

// orderStatus is polled by the page of an order that is still open.
func (h *Handler) orderStatus(c *httpx.Context) error {
	co, d, err := h.loadOrder(c)
	if err != nil {
		return err
	}
	if co.Status == domain.CheckoutCompleted {
		return h.orderDone(c, co)
	}
	return c.Partial("order-state", d)
}

// --- Renewing by hand ----------------------------------------------------------------------

func (h *Handler) renewForm(c *httpx.Context) error {
	r, err := h.Memberships.Renewal(c.Ctx(), c.Me, c.ID("id"))
	if err != nil {
		if c.IsFragment() {
			return err
		}
		c.Flash("error", err.Error())
		return c.Go("/settings/memberships/" + c.Param("id"))
	}
	d := httpx.Data{"Title": c.T("Gia hạn gói thành viên"), "Renewal": r, "M": r.Membership, "Creator": r.Membership.Creator, "Recurring": true}
	if err := h.paymentData(c, d); err != nil {
		return err
	}
	if err := h.dong(c, d, r.Total, r.Membership.Currency); err != nil {
		return err
	}
	return c.Render("public/renew", d)
}

func (h *Handler) renew(c *httpx.Context) error {
	home := "/settings/memberships/" + c.Param("id")
	if gateway := h.redirect(c); gateway != "" {
		return h.payElsewhere(c, gateway, service.Purchase{Renew: c.ID("id")}, home+"/renew")
	}
	return h.withCard(c, func(card int64) error {
		if err := h.Memberships.UseCard(c.Ctx(), c.Me, c.ID("id"), card, typedCard(c)); err != nil {
			return err
		}
		return c.Done("Gói thành viên sẽ tự gia hạn bằng thẻ này", home)
	})
}

// dong adds what VNPay and MoMo collect for a price in another currency.
func (h *Handler) dong(c *httpx.Context, d httpx.Data, total int64, currency string) error {
	if len(h.Redirects) == 0 || total == 0 || currency == domain.ChargeCurrency {
		return nil
	}
	n, err := h.Checkouts.Dong(c.Ctx(), total, currency)
	d["Dong"] = n
	return err
}

// provider describes a redirect provider for the payment form.
type provider struct {
	Name, Label, Icon, Hint string
	Test                    bool
}

func providers(list payment.Redirects) []provider {
	out := make([]provider, 0, len(list))
	for _, g := range list {
		p := provider{Name: g.Name(), Label: g.Label(), Icon: "landmark", Hint: "Quét mã QR ngân hàng, thẻ ATM nội địa hoặc thẻ quốc tế", Test: !g.Live()}
		if g.Name() == "momo" {
			p.Icon, p.Hint = "wallet", "Trả bằng ứng dụng ví MoMo"
		}
		out = append(out, p)
	}
	return out
}
