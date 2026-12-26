package service_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/payment"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/testkit"
)

// These tests replay tricks that once gave away paid time or money.

func join(k *testkit.Kit, u *domain.User, c *domain.Creator, t domain.Tier, cadence domain.Cadence) *domain.Membership {
	k.T.Helper()
	m, _, err := k.Memberships.Subscribe(k.T.Context(), u, c, service.SubscribeInput{TierID: t.ID, Cadence: cadence})
	testkit.Must(k.T, err)
	return m
}

func member(k *testkit.Kit, u *domain.User, c *domain.Creator) *domain.Membership {
	k.T.Helper()
	m, err := k.Memberships.Find(k.T.Context(), u.ID, c.ID)
	testkit.Must(k.T, err)
	return m
}

func daysLeft(m *domain.Membership) int { return int(time.Until(*m.PeriodEnd).Hours()/24 + 0.5) }

func between(t *testing.T, what string, got, least, most int64) {
	t.Helper()
	if got < least || got > most {
		t.Errorf("%s = %d, want %d to %d", what, got, least, most)
	}
}

func redeem(k *testkit.Kit, buyer, to *domain.User, c *domain.Creator, t domain.Tier, months int) *domain.Gift {
	k.T.Helper()
	g, err := k.Memberships.BuyGift(k.T.Context(), buyer, c, service.GiftInput{TierID: t.ID, Months: months})
	testkit.Must(k.T, err)
	_, err = k.Memberships.Redeem(k.T.Context(), to, g.Code)
	testkit.Must(k.T, err)
	return g
}

func TestPauseDoesNotRenewTheCredit(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan", 1000)
	u := k.User("Fan", okCard)
	for _, cadence := range []domain.Cadence{domain.Monthly} {
		m := join(k, u, c, tiers[0], cadence)
		rewind(k, m, 27)
		testkit.Must(t, k.Memberships.Pause(ctx, u.ID, m.ID, 1))
		testkit.Must(t, k.Memberships.Resume(ctx, u.ID, m.ID))
		testkit.Must(t, k.Memberships.Cancel(ctx, u, m.ID, "", ""))
		_, q, err := k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: cadence})
		testkit.Must(t, err)
		between(t, "credit for 1 to 4 days", q.Credit, 0, 140)
	}
}

func TestScheduledChangeKeepsItsCycle(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan", 1000)
	u := k.User("Fan", okCard)
	m := join(k, u, c, tiers[0], domain.Annual)
	_, q, err := k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly, Amount: 1001})
	testkit.Must(t, err)
	eq(t, "waits for the renewal", q.Downgrade, true)
	rewind(k, member(k, u, c), daysLeft(m)+1)
	testkit.Must(t, k.Memberships.Renew(ctx, m.ID))
	m = member(k, u, c)
	eq(t, "cycle", m.Cadence, domain.Monthly)
	between(t, "days for one month's price", int64(daysLeft(m)), 26, 31)
}

func TestGiftsAreWorthWhatTheyCost(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan", 500, 5000)

	// A cheap gift extends an expensive tier only by its value: 6000 (12 × 500) of 5000 a month.
	u := k.User("Fan", okCard)
	join(k, u, c, tiers[1], domain.Monthly)
	redeem(k, u, u, c, tiers[0], 12)
	m := member(k, u, c)
	eq(t, "tier", *m.TierID, tiers[1].ID)
	between(t, "days", int64(daysLeft(m)), 28+34, 31+38)

	// A month of a better tier ends after a month, whatever the member clicks.
	v := k.User("Second", okCard)
	m = join(k, v, c, tiers[0], domain.Annual)
	left := daysLeft(m)
	redeem(k, v, v, c, tiers[1], 1)
	m = member(k, v, c)
	eq(t, "gifted tier", *m.TierID, tiers[1].ID)
	between(t, "own period waits", int64(daysLeft(m)), int64(left+28), int64(left+31))
	between(t, "credit without the gift", m.Unused(domain.Now()), m.PeriodValue-1, m.PeriodValue)
	testkit.Must(t, k.Memberships.Cancel(ctx, v, m.ID, "", ""))
	testkit.Must(t, k.Memberships.Resume(ctx, v.ID, m.ID))
	if _, _, err := k.Memberships.Quote(ctx, v, c, service.SubscribeInput{TierID: tiers[1].ID, Cadence: domain.Annual}); err == nil {
		t.Error("a new period would throw the gift away")
	}
	_, err := k.Deps.Store.Memberships.Update(ctx, map[string]any{"gift_until": domain.Now().Add(-time.Minute)}, repository.ByID(m.ID))
	testkit.Must(t, err)
	n, err := k.Memberships.RenewDue(ctx)
	testkit.Must(t, err)
	eq(t, "due", n, 1)
	m = member(k, v, c)
	eq(t, "own tier is back", *m.TierID, tiers[0].ID)
	eq(t, "price", m.Cadence, domain.Annual)
	eq(t, "gift over", m.GiftUntil == nil && m.OwnTierID == nil, true)
}

func TestRefundedGiftIsTakenBack(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan", 500, 5000)
	buyer := k.User("Buyer", okCard)
	refund := func(g *domain.Gift) {
		t.Helper()
		p, err := k.Deps.Store.Payments.Get(ctx, *g.PaymentID)
		testkit.Must(t, err)
		testkit.Must(t, k.Billing.Refund(ctx, p.ID, c.ID, p.Total, c.UserID, ""))
	}
	only := k.User("Only Gift", "")
	refund(redeem(k, buyer, only, c, tiers[1], 12))
	eq(t, "access from a refunded gift", member(k, only, c).HasPaidAccess(), false)

	paying := k.User("Paying", okCard)
	before := join(k, paying, c, tiers[0], domain.Monthly)
	refund(redeem(k, buyer, paying, c, tiers[1], 6)) // a better tier
	refund(redeem(k, buyer, paying, c, tiers[0], 6)) // the same tier
	m := member(k, paying, c)
	eq(t, "own tier", *m.TierID, tiers[0].ID)
	eq(t, "own access", m.HasPaidAccess(), true)
	if diff := m.PeriodEnd.Sub(*before.PeriodEnd).Abs(); diff > time.Minute {
		t.Errorf("own period moved by %v", diff)
	}
}

func TestOnlyPaidTimeIsCredited(t *testing.T) {
	p := testkit.NewProviders(t)
	k := testkit.New(t, func(d *service.Deps) { d.Redirects = p.Redirects() })
	ctx := t.Context()
	c, tiers := k.Creator("Lan", 1000, 2000)
	tiers[0].TrialDays = 14
	testkit.Must(t, k.Tiers.Save(ctx, c, &tiers[0], nil))

	// Paying the first period during the trial does not turn the trial into money.
	u := k.User("Fan", "")
	in := service.StartInput{Gateway: "vnpay", Purchase: service.Purchase{Subscribe: &service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly}}}
	_, err := k.Checkouts.Start(ctx, u, in)
	testkit.Must(t, err)
	co, err := k.Checkouts.Start(ctx, u, service.StartInput{Gateway: "vnpay", Purchase: service.Purchase{Renew: member(k, u, c).ID}})
	testkit.Must(t, err)
	p.Pay(p.Open(co.PayURL))
	_, err = k.Checkouts.Returned(ctx, "vnpay", p.Result(co.Ref))
	testkit.Must(t, err)
	q, _, err := k.Memberships.Quote(ctx, u, c, service.SubscribeInput{TierID: tiers[1].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	between(t, "credit after paying 1000", q.Credit, 995, 1000)

	// A later discount does not rewrite what the current period cost.
	testkit.Must(t, k.Promotions.Save(ctx, c.ID, &domain.Promotion{Title: "Welcome", Kind: "discount", PercentOff: 90, Periods: 1, Active: true}))
	testkit.Must(t, k.Promotions.Save(ctx, c.ID, &domain.Promotion{Title: "Stay", Kind: "discount", PercentOff: 5, Periods: 1, Active: true, Retention: true}))
	v := k.User("Second", okCard)
	m := join(k, v, c, tiers[1], domain.Monthly)
	testkit.Must(t, k.Memberships.AcceptRetention(ctx, v, m.ID))
	q, _, err = k.Memberships.Quote(ctx, v, c, service.SubscribeInput{TierID: tiers[1].ID, Cadence: domain.Annual})
	testkit.Must(t, err)
	between(t, "credit after paying 200", q.Credit, 195, 200)

	// Money that went back is no credit either.
	pay, err := k.Deps.Store.Payments.First(ctx, repository.Where("user_id = ?", v.ID))
	testkit.Must(t, err)
	testkit.Must(t, k.Billing.Refund(ctx, pay.ID, c.ID, 150, c.UserID, ""))
	between(t, "credit after a partial refund", member(k, v, c).Unused(domain.Now()), 45, 50)
}

func TestStaleCopyCannotOverwriteAMembership(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan", 1000)
	u := k.User("Fan", okCard)
	stale := join(k, u, c, tiers[0], domain.Monthly)
	p, err := k.Deps.Store.Payments.First(ctx)
	testkit.Must(t, err)
	testkit.Must(t, k.Billing.Refund(ctx, p.ID, c.ID, p.Total, c.UserID, ""))
	if err := k.Deps.Store.SaveMembership(ctx, stale); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("saving a copy from before the refund = %v, want a conflict", err)
	}
	testkit.Must(t, k.Memberships.UpdatePrefs(ctx, u, stale.ID, service.MembershipPrefs{EmailPosts: true}))
	eq(t, "access after the refund", member(k, u, c).HasPaidAccess(), false)
}

// interrupted is a card gateway during whose charge something else happens.
type interrupted struct {
	payment.Gateway
	during  func()
	keys    map[string]bool
	refunds int
}

func (g *interrupted) Charge(ctx context.Context, c payment.Charge) (string, error) {
	g.keys[c.IdempotencyKey] = true
	if f := g.during; f != nil {
		g.during = nil
		f()
	}
	return g.Gateway.Charge(ctx, c)
}

func (g *interrupted) Refund(ctx context.Context, ref string, amount int64, currency string) (string, error) {
	g.refunds++
	return g.Gateway.Refund(ctx, ref, amount, currency)
}

func TestRenewalMeetsAnotherChange(t *testing.T) {
	g := &interrupted{Gateway: payment.NewSandbox(), keys: map[string]bool{}}
	k := testkit.New(t, func(d *service.Deps) { d.Gateway = g })
	ctx := t.Context()
	c, tiers := k.Creator("Lan", 1000)
	u := k.User("Fan", okCard)
	m := join(k, u, c, tiers[0], domain.Monthly)

	// Ticking a box does not disturb the renewal, and the renewal keeps the tick.
	rewind(k, m, 32)
	g.during = func() {
		testkit.Must(t, k.Memberships.UpdatePrefs(ctx, u, m.ID, service.MembershipPrefs{EmailPosts: false, NotifyPosts: true}))
	}
	testkit.Must(t, k.Memberships.Renew(ctx, m.ID))
	m = member(k, u, c)
	eq(t, "renewed", m.PeriodEnd.After(domain.Now()), true)
	eq(t, "email switched off", m.EmailPosts, false)

	// A block wins: the charge goes back and the member stays out.
	rewind(k, m, 32)
	clear(g.keys)
	g.during = func() { testkit.Must(t, k.Memberships.SetBlocked(ctx, c.ID, m.ID, true)) }
	if err := k.Memberships.Renew(ctx, m.ID); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("renewing a member who was just blocked = %v", err)
	}
	eq(t, "refunds", g.refunds, 1)
	eq(t, "access after the block", member(k, u, c).HasPaidAccess(), false)

	// Another card during the charge: refunded, then charged again under a new key,
	// because the provider would answer the old key with the refunded charge.
	v := k.User("Second", okCard)
	m = join(k, v, c, tiers[0], domain.Monthly)
	rewind(k, m, 32)
	clear(g.keys)
	g.during = func() { testkit.Must(t, k.Memberships.UseCard(ctx, v, m.ID, *m.PaymentMethodID, false)) }
	if err := k.Memberships.Renew(ctx, m.ID); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("renewing with a changed card = %v", err)
	}
	testkit.Must(t, k.Memberships.Renew(ctx, m.ID))
	eq(t, "different keys", len(g.keys), 2)
	eq(t, "renewed at the second try", member(k, v, c).PeriodEnd.After(domain.Now()), true)
}

func TestReferralBonusNeedsKeptPayments(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	a, _ := k.Creator("Referrer", 1000)
	b, tiers := k.Creator("Invited", 1000)
	testkit.Must(t, k.Deps.Store.Referrals.Create(ctx, &domain.Referral{ReferrerID: a.UserID, UserID: b.UserID, Status: "joined"}))
	owner, err := k.Deps.Store.Users.Get(ctx, b.UserID)
	testkit.Must(t, err)
	bonus := func() int64 {
		t.Helper()
		_, err := k.Creators.CheckProgress(ctx)
		testkit.Must(t, err)
		n, _, err := k.Deps.Store.Balance(ctx, a.ID, domain.Now())
		testkit.Must(t, err)
		return n
	}
	for i := range 10 {
		g, err := k.Memberships.CreatorGift(ctx, owner, b, service.GiftInput{TierID: tiers[0].ID, Months: 1})
		testkit.Must(t, err)
		_, err = k.Memberships.Redeem(ctx, k.User(fmt.Sprintf("gifted %d", i), ""), g.Code)
		testkit.Must(t, err)
	}
	eq(t, "bonus for free gifts", bonus(), 0)
	for i := range 10 {
		join(k, k.User(fmt.Sprintf("paying %d", i), okCard), b, tiers[0], domain.Monthly)
	}
	eq(t, "bonus while the payments can be refunded", bonus(), 0)
	_, err = k.Deps.Store.Payments.Update(ctx, map[string]any{"created_at": domain.Now().AddDate(0, -2, 0)}, repository.Where("creator_id = ?", b.ID))
	testkit.Must(t, err)
	if bonus() == 0 {
		t.Error("ten paying members must earn the bonus")
	}
}

// --- Refunds -------------------------------------------------------------------------------

func TestPageCannotRefundMoneyItWithdrew(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan", 5000)
	c.IsVerified = true
	join(k, k.User("Fan", okCard), c, tiers[0], domain.Monthly)
	_, err := k.Deps.Store.Ledger.Update(ctx, map[string]any{"available_at": domain.Now().AddDate(0, 0, -1)}, repository.Where("creator_id = ?", c.ID))
	testkit.Must(t, err)
	testkit.Must(t, k.Payouts.AddMethod(ctx, c.ID, service.PayoutMethodInput{Kind: "paypal", Holder: "Lan", Account: "lan@example.com"}))
	_, err = k.Payouts.Request(ctx, c, 0, false)
	testkit.Must(t, err)
	p, err := k.Deps.Store.Payments.First(ctx)
	testkit.Must(t, err)
	if err := k.Billing.Refund(ctx, p.ID, c.ID, p.Total, c.UserID, ""); err == nil {
		t.Error("the platform paid for a refund of the page")
	}
	p, _ = k.Deps.Store.Payments.Get(ctx, p.ID)
	eq(t, "nothing refunded", p.Refunded, 0)
	testkit.Must(t, k.Billing.Refund(ctx, p.ID, 0, p.Total, 1, "decided by staff"))
}

func TestSmallRefundsAddUp(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan", 100)
	join(k, k.User("Fan", okCard), c, tiers[0], domain.Monthly)
	p, err := k.Deps.Store.Payments.First(ctx)
	testkit.Must(t, err)
	for range p.Total {
		testkit.Must(t, k.Billing.Refund(ctx, p.ID, c.ID, 1, c.UserID, ""))
	}
	available, pending, err := k.Deps.Store.Balance(ctx, c.ID, domain.Now())
	testkit.Must(t, err)
	eq(t, "balance after refunding everything cent by cent", available+pending, 0)
}

// hangUp is a provider whose caller disappears, or that never answers a refund.
type hangUp struct {
	payment.Redirector
	during func()
	err    error
	calls  int
}

func (h *hangUp) Refund(ctx context.Context, r payment.Refund) (string, error) {
	h.calls++
	if h.during != nil {
		h.during()
	}
	if h.err != nil {
		return "", h.err
	}
	return h.Redirector.Refund(ctx, r)
}

func TestRefundSurvivesAClosedConnectionAndSilence(t *testing.T) {
	p := testkit.NewProviders(t)
	h := &hangUp{Redirector: p.Redirects().Get("vnpay")}
	k := testkit.New(t, func(d *service.Deps) { d.Redirects = payment.Redirects{h} })
	ctx := t.Context()
	c, tiers := k.Creator("Lan", 1000)
	buy := func(name string) (*domain.User, *domain.Payment) {
		t.Helper()
		u := k.User(name, "")
		co, err := k.Checkouts.Start(ctx, u, service.StartInput{Gateway: "vnpay", Purchase: service.Purchase{Subscribe: &service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly}}})
		testkit.Must(t, err)
		p.Pay(p.Open(co.PayURL))
		_, err = k.Checkouts.Returned(ctx, "vnpay", p.Result(co.Ref))
		testkit.Must(t, err)
		pay, err := k.Deps.Store.Payments.First(ctx, repository.Where("user_id = ?", u.ID))
		testkit.Must(t, err)
		return u, pay
	}
	balance := func() int64 {
		a, b, err := k.Deps.Store.Balance(ctx, c.ID, domain.Now())
		testkit.Must(t, err)
		return a + b
	}

	u, pay := buy("First")
	gone, cancel := context.WithCancel(ctx)
	h.during = cancel
	testkit.Must(t, k.Billing.Refund(gone, pay.ID, c.ID, pay.Total, c.UserID, ""))
	eq(t, "access", member(k, u, c).HasPaidAccess(), false)
	eq(t, "balance", balance(), 0)
	h.during = nil

	// Without an answer the amount stays reserved until staff know what happened.
	u, pay = buy("Second")
	full := balance()
	h.err = payment.ErrNoAnswer
	if err := k.Billing.Refund(ctx, pay.ID, c.ID, pay.Total, c.UserID, ""); err == nil {
		t.Error("an unanswered refund looks successful")
	}
	eq(t, "reserved", balance(), 0)
	if err := k.Billing.Refund(ctx, pay.ID, c.ID, pay.Total, c.UserID, ""); err == nil {
		t.Error("the same money was refunded twice")
	}
	r, err := k.Deps.Store.Refunds.First(ctx, repository.Where("unconfirmed = ?", true))
	testkit.Must(t, err)
	h.err = &payment.DeclinedError{Reason: "no"}
	if err := k.Billing.SettleRefund(ctx, r.ID, false); err == nil {
		t.Error("a refused refund looks successful")
	}
	eq(t, "released", balance(), full)
	eq(t, "access without a refund", member(k, u, c).HasPaidAccess(), true)
	h.err = payment.ErrNoAnswer
	_ = k.Billing.Refund(ctx, pay.ID, c.ID, pay.Total, c.UserID, "")
	r, err = k.Deps.Store.Refunds.First(ctx, repository.Where("unconfirmed = ?", true))
	testkit.Must(t, err)
	calls := h.calls
	testkit.Must(t, k.Billing.SettleRefund(ctx, r.ID, true))
	eq(t, "requests for a confirmed refund", h.calls, calls)
	eq(t, "access after the refund", member(k, u, c).HasPaidAccess(), false)
}

// --- Orders ---------------------------------------------------------------------------------

type counting struct {
	payment.Redirector
	queries int
}

func (q *counting) Query(ctx context.Context, o payment.Order) (payment.Result, error) {
	q.queries++
	return q.Redirector.Query(ctx, o)
}

func TestRepeatedReturnsAndManyOrders(t *testing.T) {
	p := testkit.NewProviders(t)
	g := &counting{Redirector: p.Redirects().Get("vnpay")}
	k := testkit.New(t, func(d *service.Deps) { d.Redirects = payment.Redirects{g} })
	ctx := t.Context()
	_, tiers := k.Creator("Lan", 1000)
	in := func() service.StartInput {
		return service.StartInput{Gateway: "vnpay", Purchase: service.Purchase{Subscribe: &service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly}}}
	}
	co, err := k.Checkouts.Start(ctx, k.User("Fan", ""), in())
	testkit.Must(t, err)
	eq(t, "test order is marked", co.Live, false)
	p.Pay(p.Open(co.PayURL))
	for range 5 {
		_, err = k.Checkouts.Returned(ctx, "vnpay", p.Result(co.Ref))
		testkit.Must(t, err)
	}
	eq(t, "questions to the provider", g.queries, 1)

	u := k.User("Flood", "")
	for err = nil; err == nil && g.queries < 100; g.queries++ {
		_, err = k.Checkouts.Start(ctx, u, in())
	}
	n, _ := k.Deps.Store.Checkouts.Count(ctx, repository.Where("user_id = ?", u.ID))
	eq(t, "open orders of one buyer", n, 10)
}

type live struct{ payment.Redirector }

func (live) Live() bool { return true }

func TestLiveKeysRefuseATestDatabase(t *testing.T) {
	p := testkit.NewProviders(t)
	k := testkit.New(t, func(d *service.Deps) {
		d.Redirects, d.Gateway = payment.Redirects{live{p.Redirects().Get("vnpay")}}, payment.Disabled{}
	})
	ctx := t.Context()
	testkit.Must(t, k.Checkouts.Guard(ctx))
	_, tiers := k.Creator("Lan", 1000)
	co, err := k.Checkouts.Start(ctx, k.User("Fan", ""), service.StartInput{Gateway: "vnpay", Purchase: service.Purchase{Subscribe: &service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly}}})
	testkit.Must(t, err)
	p.Pay(p.Open(co.PayURL))
	r, err := http.NewRequest(http.MethodGet, "/?"+url.Values(p.Result(co.Ref)).Encode(), nil)
	testkit.Must(t, err)
	k.Checkouts.Notified(ctx, "vnpay", r)
	testkit.Must(t, k.Checkouts.Guard(ctx))
	_, err = k.Deps.Store.Checkouts.Update(ctx, map[string]any{"live": false}, repository.ByID(co.ID))
	testkit.Must(t, err)
	if k.Checkouts.Guard(ctx) == nil {
		t.Error("live keys were accepted on a database with test payments")
	}
}
