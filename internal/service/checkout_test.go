package service_test

import (
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/testkit"
)

// shop is a kit with both redirect providers, a page in USD and a buyer without a card.
type shop struct {
	*testkit.Kit
	pay   *testkit.Providers
	page  *domain.Creator
	tiers []domain.Tier
	buyer *domain.User
}

func newShop(t *testing.T, prices ...int64) *shop {
	t.Helper()
	p := testkit.NewProviders(t)
	k := testkit.New(t, func(d *service.Deps) { d.Redirects = p.Redirects() })
	s := &shop{Kit: k, pay: p}
	s.page, s.tiers = k.Creator("Lan Anh", prices...)
	s.buyer = k.User("Fan", "")
	return s
}

func (s *shop) subscribe(tier int) service.Purchase {
	return service.Purchase{Subscribe: &service.SubscribeInput{TierID: s.tiers[tier].ID, Cadence: domain.Monthly}}
}

// start opens an order and the payment page.
func (s *shop) start(gateway string, p service.Purchase) *domain.Checkout {
	s.T.Helper()
	co, err := s.Checkouts.Start(s.T.Context(), s.buyer, service.StartInput{Gateway: gateway, Purchase: p, IP: "203.0.113.7", Locale: "vi", RetryURL: "/retry"})
	testkit.Must(s.T, err)
	if co.PayURL != "" {
		eq(s.T, "opened order", s.pay.Open(co.PayURL), co.Ref)
	}
	return co
}

// notify delivers the current result of an order and returns the reply.
func (s *shop) notify(o testkit.ProviderOrder) (int, string) {
	status, body := s.Checkouts.Notified(s.T.Context(), o.Gateway, s.pay.Notification("http://localhost", o))
	if m, ok := body.(map[string]string); ok {
		return status, m["RspCode"]
	}
	return status, ""
}

func (s *shop) paid(co *domain.Checkout) {
	s.T.Helper()
	s.pay.Pay(co.Ref)
	s.notify(s.pay.Order(co.Ref))
}

func (s *shop) order(co *domain.Checkout) *domain.Checkout {
	s.T.Helper()
	fresh, err := s.Deps.Store.Checkouts.Get(s.T.Context(), co.ID)
	testkit.Must(s.T, err)
	return fresh
}

func (s *shop) member() *domain.Membership {
	s.T.Helper()
	m, err := s.Memberships.Find(s.T.Context(), s.buyer.ID, s.page.ID)
	testkit.Must(s.T, err)
	return m
}

func (s *shop) payments() []domain.Payment {
	s.T.Helper()
	rows, err := s.Deps.Store.Payments.List(s.T.Context(), repository.Order("id"))
	testkit.Must(s.T, err)
	return rows
}

// due makes the background check of an order run now.
func (s *shop) sweep(co *domain.Checkout, change map[string]any) {
	s.T.Helper()
	set := map[string]any{"next_check_at": domain.Now().Add(-time.Second)}
	for k, v := range change {
		set[k] = v
	}
	_, err := s.Deps.Store.Checkouts.Update(s.T.Context(), set, repository.ByID(co.ID))
	testkit.Must(s.T, err)
	_, err = s.Checkouts.Sweep(s.T.Context())
	testkit.Must(s.T, err)
}

func (s *shop) told(kind string) int64 {
	s.T.Helper()
	n, err := s.Deps.Store.Notifications.Count(s.T.Context(), repository.Where("user_id = ? AND kind = ?", s.buyer.ID, kind))
	testkit.Must(s.T, err)
	return n
}

func TestNotificationCompletesTheOrderOnce(t *testing.T) {
	for _, gateway := range []string{"vnpay", "momo"} {
		t.Run(gateway, func(t *testing.T) {
			s := newShop(t, 1000)
			co := s.start(gateway, s.subscribe(0))
			rate, err := s.Checkouts.Dong(t.Context(), 1000, "USD")
			testkit.Must(t, err)
			eq(t, "dong", co.Amount, rate)
			if s.member() != nil {
				t.Fatal("membership before the money arrived")
			}
			s.pay.Pay(co.Ref)
			// The provider repeats itself and the browser returns at the same time.
			var wg sync.WaitGroup
			for i := range 8 {
				wg.Go(func() {
					if i%2 == 0 {
						s.notify(s.pay.Order(co.Ref))
						return
					}
					if _, err := s.Checkouts.Returned(t.Context(), gateway, s.pay.Result(co.Ref)); err != nil {
						t.Errorf("return: %v", err)
					}
				})
			}
			wg.Wait()
			m := s.member()
			if m == nil || !m.HasPaidAccess() || m.PayVia != gateway || m.PaymentMethodID != nil {
				t.Fatalf("membership = %+v", m)
			}
			all := s.payments()
			if len(all) != 1 {
				t.Fatalf("%d payments for one order", len(all))
			}
			eq(t, "total", all[0].Total, 1000)
			eq(t, "gateway", all[0].Gateway, gateway)
			eq(t, "transaction", all[0].GatewayRef, s.pay.Order(co.Ref).Trans)
			done := s.order(co)
			eq(t, "order", done.Status, domain.CheckoutCompleted)
			eq(t, "payment of the order", *done.PaymentID, all[0].ID)
			if !strings.HasPrefix(done.ResultURL, "/checkout/done/") {
				t.Errorf("result page = %q", done.ResultURL)
			}
			if status, code := s.notify(s.pay.Order(co.Ref)); gateway == "vnpay" && code != "02" || gateway == "momo" && status != 204 {
				t.Errorf("reply to a repeated notification = %d %s", status, code)
			}
		})
	}
}

func TestMessagesThatChangeNothing(t *testing.T) {
	s := newShop(t, 1000)
	co := s.start("vnpay", s.subscribe(0))
	forged := s.pay.Notification("http://localhost", s.pay.Order(co.Ref))
	forged.URL.RawQuery = strings.Replace(forged.URL.RawQuery, "vnp_ResponseCode=", "vnp_ResponseCode=00", 1)
	if _, body := s.Checkouts.Notified(t.Context(), "vnpay", forged); body.(map[string]string)["RspCode"] != "97" {
		t.Errorf("forged message answered %v", body)
	}
	stranger := s.pay.Order(co.Ref)
	stranger.Ref, stranger.Code = "GT000000NOBODY", "00"
	if _, code := s.notify(stranger); code != "01" {
		t.Errorf("unknown order answered %s", code)
	}
	if status, _ := s.Checkouts.Notified(t.Context(), "paypal", forged); status != http.StatusNotFound {
		t.Errorf("unknown provider answered %d", status)
	}
	eq(t, "order", s.order(co).Status, domain.CheckoutPending)

	// An order of one provider cannot be settled through the other one.
	other := s.start("momo", s.subscribe(0))
	crossed := s.pay.Order(co.Ref)
	crossed.Ref, crossed.Code, crossed.Amount = other.Ref, "00", other.Amount
	if _, code := s.notify(crossed); code != "01" {
		t.Errorf("order of the other provider answered %s", code)
	}
	if len(s.payments()) != 0 || s.member() != nil {
		t.Error("a refused message changed something")
	}
}

func TestWrongAmountWaitsForStaff(t *testing.T) {
	s := newShop(t, 1000)
	co := s.start("vnpay", s.subscribe(0))
	s.pay.Pay(co.Ref)
	o := s.pay.Order(co.Ref)
	o.Amount -= 1000
	if _, code := s.notify(o); code != "04" {
		t.Errorf("wrong amount answered %s", code)
	}
	eq(t, "order", s.order(co).Status, domain.CheckoutReview)
	eq(t, "payments", len(s.payments()), 0)
	testkit.Must(t, s.Checkouts.Resolve(t.Context(), co.ID, false, "Đã đối soát"))
	eq(t, "resolved order", s.order(co).Status, domain.CheckoutFailed)
}

func TestReturnAsksTheProvider(t *testing.T) {
	s := newShop(t, 1000)
	ctx := t.Context()
	co := s.start("momo", s.subscribe(0))
	s.pay.Pay(co.Ref)
	said := s.pay.Result(co.Ref)
	s.pay.Decide(co.Ref, "1006") // the signed success is stale: the provider now says cancelled
	got, err := s.Checkouts.Returned(ctx, "momo", said)
	testkit.Must(t, err)
	eq(t, "order", got.Status, domain.CheckoutFailed)
	eq(t, "reason", got.Reason, "Bạn đã huỷ thanh toán")

	// The buyer pays after all, on the page that was still open.
	s.paid(co)
	eq(t, "late payment", s.order(co).Status, domain.CheckoutCompleted)

	bad := s.pay.Result(co.Ref)
	bad.Set("amount", "1")
	if _, err := s.Checkouts.Returned(ctx, "momo", bad); err == nil {
		t.Error("a changed return address was accepted")
	}
}

func TestSweepFindsClosedBrowsersAndExpiry(t *testing.T) {
	s := newShop(t, 1000)
	closed := s.start("vnpay", s.subscribe(0))
	s.pay.Pay(closed.Ref) // no return, no notification
	s.sweep(closed, nil)
	eq(t, "found by the sweep", s.order(closed).Status, domain.CheckoutCompleted)

	s.buyer = s.User("Fan Two", "")
	old := map[string]any{"expires_at": domain.Now().Add(-time.Hour)}
	left := s.start("momo", s.subscribe(0))
	s.sweep(left, nil)
	eq(t, "still inside its window", s.order(left).Status, domain.CheckoutPending)
	s.pay.Down(true)
	s.sweep(left, old)
	eq(t, "no answer is not a result", s.order(left).Status, domain.CheckoutPending)
	s.pay.Down(false)
	s.sweep(left, old)
	eq(t, "abandoned", s.order(left).Status, domain.CheckoutExpired)

	// Money that arrives after the expiry still counts.
	s.paid(left)
	eq(t, "paid after expiry", s.order(left).Status, domain.CheckoutCompleted)
}

func TestSoldOutTierIsRefunded(t *testing.T) {
	for _, gateway := range []string{"vnpay", "momo"} {
		t.Run(gateway, func(t *testing.T) {
			s := newShop(t, 1000)
			ctx := t.Context()
			_, err := s.Deps.Store.Tiers.Update(ctx, map[string]any{"seat_limit": 1}, repository.ByID(s.tiers[0].ID))
			testkit.Must(t, err)
			co := s.start(gateway, s.subscribe(0))
			_, _, err = s.Memberships.Subscribe(ctx, s.User("Faster", okCard), s.page, service.SubscribeInput{TierID: s.tiers[0].ID, Cadence: domain.Monthly})
			testkit.Must(t, err)
			s.pay.Refuse(true)
			s.paid(co)
			eq(t, "refund refused", s.order(co).Status, domain.CheckoutReview)
			eq(t, "reason for staff", s.order(co).PaidAt != nil, true)
			s.pay.Refuse(false)
			got, err := s.Checkouts.RetryRefund(ctx, co.ID)
			testkit.Must(t, err)
			eq(t, "order", got.Status, domain.CheckoutRefunded)
			eq(t, "returned dong", s.pay.Order(co.Ref).Refunded, co.Amount)
			eq(t, "told the buyer", s.told("refund"), 1)
			eq(t, "payments", len(s.payments()), 1)
			if s.member() != nil {
				t.Error("a refunded order gave a membership")
			}
			if _, err := s.Checkouts.RetryRefund(ctx, co.ID); err == nil {
				t.Error("an order was refunded twice")
			}
			if status, code := s.notify(s.pay.Order(co.Ref)); gateway == "vnpay" && code != "02" || gateway == "momo" && status != 204 {
				t.Errorf("notification after the refund answered %d %s", status, code)
			}
		})
	}
}

func TestRefundIsRepeatedWhileTheProviderIsDown(t *testing.T) {
	s := newShop(t, 1000)
	co := s.start("momo", s.subscribe(0))
	testkit.Must(t, func() error {
		_, err := s.Deps.Store.Creators.Update(t.Context(), map[string]any{"status": domain.CreatorSuspended}, repository.ByID(s.page.ID))
		return err
	}())
	s.pay.Down(true)
	s.paid(co)
	eq(t, "waiting for the provider", s.order(co).Status, domain.CheckoutRefundDue)
	s.pay.Down(false)
	s.sweep(co, nil)
	eq(t, "order", s.order(co).Status, domain.CheckoutRefunded)
}

func TestRefundOfACompletedOrder(t *testing.T) {
	s := newShop(t, 1000)
	ctx := t.Context()
	co := s.start("vnpay", s.subscribe(0))
	s.paid(co)
	p := s.payments()[0]
	testkit.Must(t, s.Billing.Refund(ctx, p.ID, 0, 333, s.page.UserID, "một phần"))
	part := s.pay.Order(co.Ref).Refunded
	if want := co.Amount * 333 / 1000; part < want-1 || part > want+1 {
		t.Errorf("a third of %d dong was returned as %d", co.Amount, part)
	}
	eq(t, "access after a partial refund", s.member().HasPaidAccess(), true)
	s.pay.Refuse(true)
	if err := s.Billing.Refund(ctx, p.ID, 0, 667, s.page.UserID, "phần còn lại"); err == nil {
		t.Error("a refused refund was recorded")
	}
	s.pay.Refuse(false)
	testkit.Must(t, s.Billing.Refund(ctx, p.ID, 0, 667, s.page.UserID, "phần còn lại"))
	eq(t, "returned in two parts", s.pay.Order(co.Ref).Refunded, co.Amount)
	eq(t, "access after a full refund", s.member() != nil && s.member().HasPaidAccess(), false)
}

func TestRenewalByHand(t *testing.T) {
	s := newShop(t, 1000)
	ctx := t.Context()
	s.paid(s.start("momo", s.subscribe(0)))
	m := s.member()
	if _, err := s.Memberships.Renewal(ctx, s.buyer, m.ID); err == nil {
		t.Error("a period that just began must not be payable again")
	}

	// Three days before the end: a reminder, and paying early loses no day.
	rewind(s.Kit, m, 28)
	end := *s.member().PeriodEnd
	for range 2 {
		_, err := s.Memberships.RemindRenewals(ctx)
		testkit.Must(t, err)
	}
	eq(t, "reminders", s.told("renewal_due"), 1)
	co := s.start("vnpay", service.Purchase{Renew: m.ID})
	s.paid(co)
	eq(t, "renewal", s.order(co).Status, domain.CheckoutCompleted)
	m = s.member()
	eq(t, "next period", m.PeriodEnd.Equal(domain.Monthly.Advance(end)), true)
	eq(t, "way to pay", m.PayVia, "vnpay")
	eq(t, "payments", len(s.payments()), 2)

	// Not paid in time: some days of grace, then the membership ends.
	rewind(s.Kit, m, 70)
	testkit.Must(t, s.Memberships.Renew(ctx, m.ID))
	m = s.member()
	eq(t, "status", m.Status, domain.MemberPastDue)
	eq(t, "access during the grace days", m.HasPaidAccess(), true)
	eq(t, "reminders", s.told("renewal_due"), 2)
	late := s.start("momo", service.Purchase{Renew: m.ID})
	s.paid(late)
	m = s.member()
	eq(t, "paid late", m.Status, domain.MemberActive)
	eq(t, "retries", m.RetryCount, 0)

	rewind(s.Kit, m, 70)
	for range 4 {
		testkit.Must(t, s.Memberships.Renew(ctx, m.ID))
	}
	if m = s.member(); m != nil && m.HasPaidAccess() {
		t.Error("an unpaid membership kept its access")
	}
	eq(t, "payments", len(s.payments()), 3)
}

func TestCardTakesOverRenewals(t *testing.T) {
	s := newShop(t, 1000)
	ctx := t.Context()
	s.paid(s.start("momo", s.subscribe(0)))
	m := s.member()
	rewind(s.Kit, m, 32)
	testkit.Must(t, s.Memberships.Renew(ctx, m.ID))
	card, err := s.Billing.AddCard(ctx, s.buyer.ID, service.CardInput{Number: okCard, CVC: "123", Month: 12, Year: 2090})
	testkit.Must(t, err)
	testkit.Must(t, s.Memberships.UseCard(ctx, s.buyer, m.ID, card.ID, false))
	m = s.member()
	eq(t, "status", m.Status, domain.MemberActive)
	eq(t, "pays by hand", m.PaysByHand(), false)
	eq(t, "gateway", s.payments()[1].Gateway, "sandbox")
}

func TestTrialUpgradeAndGiftByRedirect(t *testing.T) {
	s := newShop(t, 1000, 3000)
	ctx := t.Context()
	_, err := s.Deps.Store.Tiers.Update(ctx, map[string]any{"trial_days": 7}, repository.ByID(s.tiers[0].ID))
	testkit.Must(t, err)

	// A free trial needs no payment today, and ends when nobody pays.
	co := s.start("vnpay", s.subscribe(0))
	eq(t, "free order", co.Status, domain.CheckoutCompleted)
	eq(t, "trial", s.member().Status, domain.MemberTrialing)

	// Upgrading during the trial is paid in full.
	up := s.start("vnpay", s.subscribe(1))
	s.paid(up)
	eq(t, "upgrade", s.order(up).Status, domain.CheckoutCompleted)
	eq(t, "tier", *s.member().TierID, s.tiers[1].ID)

	gift := s.start("momo", service.Purchase{Gift: &service.GiftInput{TierID: s.tiers[1].ID, Months: 3, Email: "friend@example.com"}})
	eq(t, "price of the gift", gift.Total, 9000)
	s.paid(gift)
	done := s.order(gift)
	eq(t, "gift", done.Status, domain.CheckoutCompleted)
	if !strings.HasPrefix(done.ResultURL, "/gifts/sent/") {
		t.Errorf("result page = %q", done.ResultURL)
	}

	s.buyer = s.User("Trial Fan", "")
	s.start("momo", s.subscribe(0))
	m := s.member()
	rewind(s.Kit, m, 8)
	testkit.Must(t, s.Memberships.Renew(ctx, m.ID))
	if m = s.member(); m != nil && m.HasPaidAccess() {
		t.Error("an unpaid trial kept its access")
	}
}

func TestProductByRedirect(t *testing.T) {
	s := newShop(t)
	ctx := t.Context()
	p := &domain.Product{CreatorID: s.page.ID, Title: "Sách ảnh", Kind: "download", PriceMinor: 700, Status: "published"}
	testkit.Must(t, s.Deps.Store.Products.Create(ctx, p))
	want := service.Purchase{Item: &service.ItemInput{Type: domain.ItemProduct, ID: p.ID}}
	first, second := s.start("vnpay", want), s.start("momo", want)
	s.paid(first)
	eq(t, "order", s.order(first).Status, domain.CheckoutCompleted)
	s.paid(second) // paid twice from two tabs: the second one goes back
	eq(t, "second order", s.order(second).Status, domain.CheckoutRefunded)
	eq(t, "returned", s.pay.Order(second.Ref).Refunded, second.Amount)
	eq(t, "payments", len(s.payments()), 1)
}

func TestStartRefusesWhatCannotBePaid(t *testing.T) {
	s := newShop(t, 100, 1_000_000)
	ctx := t.Context()
	_, err := s.Deps.Store.Tiers.Update(ctx, map[string]any{"price_minor": 5}, repository.ByID(s.tiers[0].ID))
	testkit.Must(t, err)
	start := func(gateway string, tier int) error {
		_, err := s.Checkouts.Start(ctx, s.buyer, service.StartInput{Gateway: gateway, Purchase: s.subscribe(tier)})
		return err
	}
	for what, err := range map[string]error{"unknown provider": start("paypal", 0), "too little": start("vnpay", 0), "too much": start("momo", 1)} {
		if err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	s2 := newShop(t, 1000)
	s2.pay.Down(true)
	if _, err := s2.Checkouts.Start(ctx, s2.buyer, service.StartInput{Gateway: "momo", Purchase: s2.subscribe(0)}); err == nil {
		t.Error("an order was opened while MoMo is down")
	}
	co, err := s2.Deps.Store.Checkouts.First(ctx)
	testkit.Must(t, err)
	eq(t, "order", co.Status, domain.CheckoutFailed)
}
