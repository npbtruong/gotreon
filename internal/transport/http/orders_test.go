package transport_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/app"
	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/seed"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/testkit"
)

// leaves posts a form without following redirects and returns the address of the
// other site, once the way a plain browser sees it and once the way htmx does.
func (b browser) leaves(path string, htmx bool, pairs ...string) string {
	b.t.Helper()
	v := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		v.Add(pairs[i], pairs[i+1])
	}
	req, _ := http.NewRequestWithContext(b.t.Context(), http.MethodPost, b.srv.URL+path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	want, header := http.StatusSeeOther, "Location"
	if htmx {
		req.Header.Set("HX-Request", "true")
		want, header = http.StatusNoContent, "HX-Redirect"
	}
	c := *b.c
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != want || res.Header.Get(header) == "" {
		b.t.Fatalf("POST %s = %d without %s", path, res.StatusCode, header)
	}
	return res.Header.Get(header)
}

func (b browser) clean(path string, want ...string) string {
	b.t.Helper()
	status, _, body := b.get(path)
	if status != 200 {
		b.t.Fatalf("GET %s = %d", path, status)
	}
	for _, bad := range broken {
		if strings.Contains(body, bad) {
			b.t.Errorf("GET %s contains %q", path, bad)
		}
	}
	for _, w := range want {
		if !strings.Contains(body, w) {
			b.t.Errorf("GET %s does not show %q", path, w)
		}
	}
	return body
}

// tierOf returns a tier that the demo fan does not have yet.
func tierOf(t *testing.T, a *app.App, u *domain.User) *domain.Tier {
	return find(t, a.Deps.Store.Tiers, repository.Where("status = 'published' AND trial_days = 0 AND needs_shipping = 0 AND seat_limit = 0 AND creator_id NOT IN (SELECT creator_id FROM memberships WHERE user_id = ?) AND creator_id IN (SELECT id FROM creators WHERE status = 'published')", u.ID))
}

func maintenance(t *testing.T, a *app.App, value string) {
	t.Helper()
	all := map[string]string{}
	for _, d := range service.SettingDefs {
		all[d.Key] = a.Services.Platform.Setting(t.Context(), d.Key)
	}
	all["maintenance"] = value
	testkit.Must(t, a.Services.Platform.SaveSettings(t.Context(), all))
}

// A fan pays on the page of VNPay or MoMo and comes back to an open membership.
func TestPayOnAnotherSite(t *testing.T) {
	t.Parallel()
	for _, gateway := range []string{"vnpay", "momo"} {
		t.Run(gateway, func(t *testing.T) {
			t.Parallel()
			pay := testkit.NewProviders(t)
			a, srv := newServer(t, withProviders(pay))
			fan := open(t, srv, seed.FanEmail)
			u := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail))
			tier := tierOf(t, a, u)
			form := "/checkout/" + id(tier.ID)
			fan.clean(form, `value="vnpay"`, `value="momo"`, "Cổng đang ở chế độ thử")

			ref := pay.Open(fan.leaves(form, gateway == "momo", "cadence", "monthly", "method", gateway))
			fan.clean("/orders/"+ref, "Đang chờ kết quả thanh toán", `hx-get="/orders/`+ref+`/status"`)
			fan.clean("/settings/billing", ref)
			if status, _, _ := open(t, srv, seed.CreatorEmail).get("/orders/" + ref); status != http.StatusNotFound {
				t.Errorf("a stranger sees the order: %d", status)
			}
			if status, path, _ := open(t, srv, "").get("/orders/" + ref); path != "/login" {
				t.Errorf("a guest reached %s (%d)", path, status)
			}

			// The provider speaks first, during maintenance, without cookies.
			maintenance(t, a, "true")
			pay.Pay(ref)
			res, err := http.DefaultClient.Do(pay.Notification(srv.URL, pay.Order(ref)))
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if want := map[string]int{"vnpay": 200, "momo": 204}[gateway]; res.StatusCode != want {
				t.Errorf("notification answered %d, want %d", res.StatusCode, want)
			}
			maintenance(t, a, "false")
			status, path, body := fan.get("/pay/" + gateway + "/return?" + pay.Result(ref).Encode())
			if status != 200 || !strings.HasPrefix(path, "/checkout/done/") || !strings.Contains(body, "Thanh toán thành công") {
				t.Fatalf("return ended at %s (%d)", path, status)
			}

			m := find(t, a.Deps.Store.Memberships, repository.Where("user_id = ? AND creator_id = ?", u.ID, tier.CreatorID))
			fan.clean("/settings/memberships", "Hạn thanh toán")
			fan.clean("/settings/memberships/"+id(m.ID), "Tự thanh toán qua")
			p := find(t, a.Deps.Store.Payments, repository.Where("user_id = ? AND gateway = ?", u.ID, gateway))
			fan.clean("/settings/billing/"+p.Invoice, p.Invoice)
			admin := open(t, srv, seed.AdminEmail)
			admin.clean("/admin/payments/"+id(p.ID), ref)
			order := find(t, a.Deps.Store.Checkouts, repository.Where("ref = ?", ref))
			admin.clean("/admin/checkouts/"+id(order.ID), ref, p.Invoice)
			admin.clean("/admin/checkouts?q="+ref, ref)

			// The last days of the period: pay the next one from the settings.
			end := domain.Now().AddDate(0, 0, 2)
			if _, err := a.Deps.Store.Memberships.Update(t.Context(), map[string]any{"period_end": end}, repository.ByID(m.ID)); err != nil {
				t.Fatal(err)
			}
			renew := "/settings/memberships/" + id(m.ID) + "/renew"
			fan.clean("/settings/memberships/"+id(m.ID), renew)
			fan.clean(renew, "Gia hạn gói thành viên")
			ref = pay.Open(fan.leaves(renew, false, "method", gateway))
			pay.Pay(ref)
			if status, path, _ = fan.get("/pay/" + gateway + "/return?" + pay.Result(ref).Encode()); path != "/settings/memberships/"+id(m.ID) {
				t.Errorf("renewal ended at %s (%d)", path, status)
			}
			if m = find(t, a.Deps.Store.Memberships, repository.ByID(m.ID)); !m.PeriodEnd.After(end.AddDate(0, 0, 27)) {
				t.Errorf("the period still ends at %s", m.PeriodEnd)
			}
		})
	}
}

// Every button on the page of "gotreon fakepay" leads to the state it promises.
func TestStandInPage(t *testing.T) {
	t.Parallel()
	for _, gateway := range []string{"vnpay", "momo"} {
		t.Run(gateway, func(t *testing.T) {
			t.Parallel()
			var shop http.Handler
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { shop.ServeHTTP(w, r) }))
			t.Cleanup(srv.Close)
			pay := testkit.NewProviders(t)
			a, _ := newServer(t, withProviders(pay), func(cfg *config.Config) { cfg.BaseURL = srv.URL })
			shop = a.Handler
			fan := open(t, srv, seed.FanEmail)
			u := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail))
			for _, c := range []struct {
				outcome   string
				want      domain.CheckoutStatus
				comesBack bool
			}{
				{"cancelled", domain.CheckoutFailed, true}, {"poor", domain.CheckoutFailed, true},
				{"paid", domain.CheckoutCompleted, true}, {"closed", domain.CheckoutCompleted, false}, {"lost", domain.CheckoutPending, false},
			} {
				form := "/checkout/" + id(tierOf(t, a, u).ID)
				// From here on the browser is on the page of the provider.
				atBank := browser{t: t, c: fan.c, srv: &httptest.Server{URL: pay.URL}}
				_, _, body := atBank.get(strings.TrimPrefix(fan.leaves(form, false, "cadence", "monthly", "method", gateway), pay.URL))
				found := regexp.MustCompile(`action="(/orders/([^"]+))"`).FindStringSubmatch(body)
				if found == nil || !strings.Contains(body, " ₫") {
					t.Fatalf("%s: no payment page: %s", c.outcome, body)
				}
				button, ref := found[1], found[2]
				status, _, body := atBank.post(button, "outcome", c.outcome)
				if atShop := !strings.Contains(body, "Giả lập, không có tiền thật"); status != 200 || atShop != c.comesBack {
					t.Errorf("%s: back at the shop = %v (%d)", c.outcome, atShop, status)
				}
				order := find(t, a.Deps.Store.Checkouts, repository.Where("ref = ?", ref))
				if order.Status != c.want {
					t.Errorf("%s: order is %s, want %s", c.outcome, order.Status, c.want)
				}
				if c.outcome == "lost" { // the background job asks the provider
					if _, err := a.Deps.Store.Checkouts.Update(t.Context(), map[string]any{"next_check_at": domain.Now().Add(-time.Minute)}, repository.ByID(order.ID)); err != nil {
						t.Fatal(err)
					}
					if _, err := a.Services.Checkouts.Sweep(t.Context()); err != nil {
						t.Fatal(err)
					}
					if order = find(t, a.Deps.Store.Checkouts, repository.ByID(order.ID)); order.Status != domain.CheckoutCompleted {
						t.Errorf("the paid order was not found: %s", order.Status)
					}
				}
				// Pressing another button later changes nothing.
				before := pay.Order(ref).Code
				atBank.post(button, "outcome", "poor")
				if pay.Order(ref).Code != before {
					t.Errorf("%s: a decided order was decided again", c.outcome)
				}
			}
		})
	}
}

func TestCancelledPaymentCanBeRepeated(t *testing.T) {
	t.Parallel()
	pay := testkit.NewProviders(t)
	a, srv := newServer(t, withProviders(pay))
	fan := open(t, srv, seed.FanEmail)
	u := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail))
	form := "/checkout/" + id(tierOf(t, a, u).ID)
	ref := pay.Open(fan.leaves(form, false, "cadence", "monthly", "method", "vnpay"))
	pay.Decide(ref, "24")
	status, path, body := fan.get("/pay/vnpay/return?" + pay.Result(ref).Encode())
	if status != 200 || path != "/orders/"+ref || !strings.Contains(body, "Bạn đã huỷ thanh toán") || !strings.Contains(body, "Thử lại") {
		t.Errorf("cancelled payment ended at %s (%d)", path, status)
	}
	if strings.Contains(body, `hx-trigger="every`) {
		t.Error("a finished order is still polled")
	}
	forged := pay.Result(ref)
	forged.Set("vnp_ResponseCode", "00")
	if status, _, _ := fan.get("/pay/vnpay/return?" + forged.Encode()); status < 400 {
		t.Errorf("a forged return answered %d", status)
	}
	if status, _, _ := fan.get("/pay/paypal/return"); status != 404 {
		t.Errorf("an unknown provider answered %d", status)
	}
}

// Prices in dollars show what VNPay and MoMo will collect, and English pages have
// no Vietnamese left in the new screens.
func TestOrderPagesInEnglish(t *testing.T) {
	t.Parallel()
	pay := testkit.NewProviders(t)
	a, srv := newServer(t, withProviders(pay))
	fan := open(t, srv, seed.FanEmail)
	u := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail))
	if _, err := a.Deps.Store.Users.Update(t.Context(), map[string]any{"locale": "en"}, repository.ByID(u.ID)); err != nil {
		t.Fatal(err)
	}
	tier := find(t, a.Deps.Store.Tiers, repository.Where("status = 'published' AND trial_days = 0 AND needs_shipping = 0 AND creator_id IN (SELECT id FROM creators WHERE status = 'published' AND currency = 'USD') AND creator_id NOT IN (SELECT creator_id FROM memberships WHERE user_id = ? AND kind = 'paid')", u.ID))
	form := "/checkout/" + id(tier.ID)
	fan.clean(form, "In Vietnamese dong with VNPay or MoMo", "Nothing is charged automatically")
	ref := pay.Open(fan.leaves(form, false, "cadence", "monthly", "method", "momo"))
	body := fan.clean("/orders/"+ref, "Waiting for your payment", "Open MoMo", "Choose another way")
	for _, m := range regexp.MustCompile(`(?s)<main.*?</main>`).FindAllString(body, -1) {
		for _, word := range []string{"Đang", "Cổng", "Đơn", "thanh toán"} {
			if strings.Contains(m, word) {
				t.Errorf("the English order page contains %q", word)
			}
		}
	}
}

func TestStaffSettleOrders(t *testing.T) {
	t.Parallel()
	pay := testkit.NewProviders(t)
	a, srv := newServer(t, withProviders(pay))
	fan, admin := open(t, srv, seed.FanEmail), open(t, srv, seed.AdminEmail)
	u := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail))
	tier := tierOf(t, a, u)
	form := "/checkout/" + id(tier.ID)
	order := func(ref string) *domain.Checkout {
		return find(t, a.Deps.Store.Checkouts, repository.Where("ref = ?", ref))
	}

	// The notification never arrived: staff ask the provider.
	lost := pay.Open(fan.leaves(form, false, "cadence", "monthly", "method", "vnpay"))
	second := pay.Open(fan.leaves(form, false, "cadence", "monthly", "method", "momo"))
	pay.Pay(lost)
	if status := fan.try("/admin/checkouts/" + id(order(lost).ID) + "/check"); status != http.StatusNotFound && status != http.StatusForbidden {
		t.Errorf("a fan used a staff action: %d", status)
	}
	admin.post("/admin/checkouts/" + id(order(lost).ID) + "/check")
	if got := order(lost).Status; got != domain.CheckoutCompleted {
		t.Errorf("order after the check = %s", got)
	}

	// Paid twice while MoMo refuses refunds: staff see it and repeat the refund.
	pay.Refuse(true)
	pay.Pay(second)
	fan.get("/pay/momo/return?" + pay.Result(second).Encode())
	fan.clean("/orders/"+second, "Đơn đang được kiểm tra")
	admin.clean("/admin", "Đơn cần đối soát")
	admin.clean("/admin/checkouts?status=review", second)
	admin.clean("/admin/checkouts/"+id(order(second).ID), "Hoàn tiền qua cổng", "Đã xử lý bên ngoài")
	pay.Refuse(false)
	admin.post("/admin/checkouts/" + id(order(second).ID) + "/refund")
	if got := order(second); got.Status != domain.CheckoutRefunded || pay.Order(second).Refunded != got.Amount {
		t.Errorf("order after the refund = %s", got.Status)
	}
	fan.clean("/orders/"+second, "Tiền đang trên đường về")
}

// Without a card gateway only VNPay and MoMo remain.
func TestCardsCanBeSwitchedOff(t *testing.T) {
	t.Parallel()
	pay := testkit.NewProviders(t)
	a, srv := newServer(t, withProviders(pay), func(cfg *config.Config) { cfg.PaymentGateway = "none" })
	fan := open(t, srv, seed.FanEmail)
	u := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail))
	form := "/checkout/" + id(tierOf(t, a, u).ID)
	if body := fan.clean(form, `value="vnpay" checked`); strings.Contains(body, `name="card"`) || strings.Contains(body, "4242") {
		t.Error("the page still asks for a card")
	}
	if status := fan.try(form, "cadence", "monthly", "method", "new", "card", "4242424242424242", "cvc", "123", "exp_month", "12", "exp_year", "2032"); status != http.StatusUnprocessableEntity {
		t.Errorf("a card without a card gateway = %d", status)
	}
	fan.clean("/settings/billing")
	pay.Open(fan.leaves(form, false, "cadence", "monthly", "method", "vnpay"))
}
