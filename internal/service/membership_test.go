package service_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/testkit"
)

const (
	okCard     = "4242424242424242"
	declined   = "4000000000000002"
	failsLater = "4000000000000341"
)

func rewind(k *testkit.Kit, m *domain.Membership, days int) {
	k.T.Helper()
	d := time.Duration(days) * 24 * time.Hour
	v := map[string]any{"period_start": m.PeriodStart.Add(-d), "period_end": m.PeriodEnd.Add(-d)}
	_, err := k.Deps.Store.Memberships.Update(k.T.Context(), v, repository.ByID(m.ID))
	testkit.Must(k.T, err)
}

func eq[T comparable](t *testing.T, what string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

func TestSubscribeChargesAndSplitsFees(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000)
	u := k.User("Fan One", okCard)
	m, _, err := k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	eq(t, "paid access", m.HasPaidAccess(), true)
	p, err := k.Deps.Store.Payments.First(ctx)
	testkit.Must(t, err)
	// 8% platform + 2.9% + $0.30 processing
	eq(t, "total", p.Total, 1000)
	eq(t, "platform fee", p.PlatformFee, 80)
	eq(t, "processing fee", p.ProcessingFee, 59)
	eq(t, "creator net", p.CreatorNet, 861)
	available, pending, err := k.Deps.Store.Balance(ctx, c.ID, domain.Now())
	testkit.Must(t, err)
	eq(t, "available", available, 0)
	eq(t, "pending", pending, 861)
	eq(t, "paid count", k.Reload(c).PaidCount, 1)
	if _, _, err := k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly}); err == nil {
		t.Error("subscribing twice to the same tier must fail")
	}
}

func TestDeclinedCardGrantsNothing(t *testing.T) {
	k := testkit.New(t)
	c, tiers := k.Creator("Lan Anh", 1000)
	u := k.User("Fan", declined)
	_, _, err := k.Memberships.Subscribe(t.Context(), u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly})
	var v *domain.ValidationError
	if !errors.As(err, &v) {
		t.Fatalf("want a validation error, got %v", err)
	}
	m, err := k.Memberships.Find(t.Context(), u.ID, c.ID)
	testkit.Must(t, err)
	if m != nil {
		t.Error("a declined charge must not create a membership")
	}
	p, err := k.Deps.Store.Payments.First(t.Context())
	testkit.Must(t, err)
	eq(t, "status", p.Status, domain.PaymentFailed)
}

func TestUpgradeCreditsUnusedTimeAndDowngradeWaits(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000, 3000)
	u := k.User("Fan", okCard)
	m, _, err := k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	// half of the period used
	half := m.PeriodEnd.Sub(*m.PeriodStart) / 2
	_, err = k.Deps.Store.Memberships.Update(ctx, map[string]any{"period_start": m.PeriodStart.Add(-half), "period_end": m.PeriodEnd.Add(-half)}, repository.ByID(m.ID))
	testkit.Must(t, err)
	q, _, err := k.Memberships.Quote(ctx, u, c, service.SubscribeInput{TierID: tiers[1].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	if q.Total < 2499 || q.Total > 2501 {
		t.Errorf("upgrade due = %d, want about 2500", q.Total)
	}
	m, _, err = k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[1].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	eq(t, "tier after upgrade", *m.TierID, tiers[1].ID)

	m, q, err = k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	eq(t, "downgrade", q.Downgrade, true)
	eq(t, "tier kept until renewal", *m.TierID, tiers[1].ID)
	rewind(k, m, 40)
	testkit.Must(t, k.Memberships.Renew(ctx, m.ID))
	m, err = k.Memberships.Find(ctx, u.ID, c.ID)
	testkit.Must(t, err)
	eq(t, "tier after renewal", *m.TierID, tiers[0].ID)
	eq(t, "price after renewal", m.PriceMinor, 1000)
}

func TestFailedRenewalRetriesThenEnds(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000)
	u := k.User("Fan", failsLater)
	m, _, err := k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	rewind(k, m, 32)
	for i := 1; i <= 3; i++ {
		n, err := k.Memberships.RenewDue(ctx)
		testkit.Must(t, err)
		eq(t, "processed", n, 1)
		m, _ = k.Memberships.Find(ctx, u.ID, c.ID)
		eq(t, "status", m.Status, domain.MemberPastDue)
		eq(t, "retries", m.RetryCount, i)
		eq(t, "access during retry", m.HasPaidAccess(), true)
		n, _ = k.Memberships.RenewDue(ctx)
		eq(t, "nothing due before the retry date", n, 0)
		_, err = k.Deps.Store.Memberships.Update(ctx, map[string]any{"next_retry_at": domain.Now().Add(-time.Minute)}, repository.ByID(m.ID))
		testkit.Must(t, err)
	}
	_, err = k.Memberships.RenewDue(ctx)
	testkit.Must(t, err)
	m, _ = k.Memberships.Find(ctx, u.ID, c.ID)
	eq(t, "kind after last retry", m.Kind, domain.KindFree)
	eq(t, "paid access", m.HasPaidAccess(), false)
	eq(t, "still following", m.Live(), true)
}

func TestOfflineServerNeverChargesTwoPeriods(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000)
	u := k.User("Fan", okCard)
	m, _, err := k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	rewind(k, m, 120)
	for range 3 {
		_, err := k.Memberships.RenewDue(ctx)
		testkit.Must(t, err)
	}
	n, _ := k.Deps.Store.Payments.Count(ctx)
	eq(t, "payments", n, 2)
}

func TestCancelKeepsAccessUntilPeriodEnd(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000)
	u := k.User("Fan", okCard)
	m, _, err := k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	testkit.Must(t, k.Memberships.Cancel(ctx, u, m.ID, "budget", ""))
	m, _ = k.Memberships.Find(ctx, u.ID, c.ID)
	eq(t, "access after cancel", m.HasPaidAccess(), true)
	rewind(k, m, 40)
	_, err = k.Memberships.RenewDue(ctx)
	testkit.Must(t, err)
	m, _ = k.Memberships.Find(ctx, u.ID, c.ID)
	eq(t, "access after period", m.HasPaidAccess(), false)
	n, _ := k.Deps.Store.Payments.Count(ctx)
	eq(t, "no extra charge", n, 1)
}

func TestTrialDiscountAndSeatLimit(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000)
	tier := tiers[0]
	tier.TrialDays, tier.SeatLimit = 7, 1
	testkit.Must(t, k.Tiers.Save(ctx, c, &tier, nil))
	testkit.Must(t, k.Promotions.Save(ctx, c.ID, &domain.Promotion{Title: "Half", Kind: "discount", Code: "HALF", PercentOff: 50, Periods: 2, Active: true, StartsAt: domain.Now().Add(-time.Hour)}))
	u := k.User("Fan", okCard)
	m, q, err := k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tier.ID, Cadence: domain.Monthly, Code: "half"})
	testkit.Must(t, err)
	eq(t, "due today", q.Total, 0)
	eq(t, "status", m.Status, domain.MemberTrialing)
	if _, _, err := k.Memberships.Subscribe(ctx, k.User("Late", okCard), c, service.SubscribeInput{TierID: tier.ID}); err == nil {
		t.Error("the only seat is taken")
	}
	for i, want := range []int64{500, 500, 1000} { // two discounted periods, then full price
		rewind(k, m, 40)
		testkit.Must(t, k.Memberships.Renew(ctx, m.ID))
		p, err := k.Deps.Store.Payments.First(ctx, repository.Order("id DESC"))
		testkit.Must(t, err)
		eq(t, "charge "+string(rune('1'+i)), p.Total, want)
		m, _ = k.Memberships.Find(ctx, u.ID, c.ID)
	}
}

func TestPauseKeepsUnusedDays(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000)
	u := k.User("Fan", okCard)
	m, _, err := k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	left := m.PeriodEnd.Sub(domain.Now())
	testkit.Must(t, k.Memberships.Pause(ctx, u.ID, m.ID, 2))
	m, _ = k.Memberships.Find(ctx, u.ID, c.ID)
	eq(t, "access while paused", m.HasPaidAccess(), false)
	testkit.Must(t, k.Memberships.Resume(ctx, u.ID, m.ID))
	m, _ = k.Memberships.Find(ctx, u.ID, c.ID)
	eq(t, "access after resume", m.HasPaidAccess(), true)
	if diff := (m.PeriodEnd.Sub(domain.Now()) - left).Abs(); diff > time.Minute {
		t.Errorf("remaining time changed by %v", diff)
	}
}

func TestGiftIsSingleUseAndExtendsPayingMembers(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000)
	buyer, fan, other := k.User("Buyer", okCard), k.User("Fan", okCard), k.User("Other", "")
	g, err := k.Memberships.BuyGift(ctx, buyer, c, service.GiftInput{TierID: tiers[0].ID, Months: 2})
	testkit.Must(t, err)
	m, _, err := k.Memberships.Subscribe(ctx, fan, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	end := *m.PeriodEnd
	_, err = k.Memberships.Redeem(ctx, fan, g.Code)
	testkit.Must(t, err)
	m, _ = k.Memberships.Find(ctx, fan.ID, c.ID)
	eq(t, "period end", m.PeriodEnd.Equal(domain.AddMonths(end, 2)), true)
	if _, err := k.Memberships.Redeem(ctx, other, g.Code); err == nil {
		t.Error("a gift code must work only once")
	}
}

func TestRefundReversesLedgerAndAccess(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000)
	u := k.User("Fan", okCard)
	_, _, err := k.Memberships.Subscribe(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	p, _ := k.Deps.Store.Payments.First(ctx)
	testkit.Must(t, k.Billing.Refund(ctx, p.ID, c.ID, 400, c.UserID, "goodwill"))
	if err := k.Billing.Refund(ctx, p.ID, c.ID, 700, c.UserID, "too much"); err == nil {
		t.Error("cannot refund more than what is left")
	}
	m, _ := k.Memberships.Find(ctx, u.ID, c.ID)
	eq(t, "access after partial refund", m.HasPaidAccess(), true)
	testkit.Must(t, k.Billing.Refund(ctx, p.ID, c.ID, 600, c.UserID, "rest"))
	m, _ = k.Memberships.Find(ctx, u.ID, c.ID)
	eq(t, "access after full refund", m.HasPaidAccess(), false)
	available, pending, _ := k.Deps.Store.Balance(ctx, c.ID, domain.Now())
	if sum := available + pending; sum < 0 || sum > 1 { // at most one cent of rounding, in the creator's favour
		t.Errorf("balance after full refund = %d", sum)
	}
}

func TestPayoutCannotSpendBalanceTwice(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, _ := k.Creator("Lan Anh", 1000)
	staff := k.User("Staff", "")
	testkit.Must(t, k.Admin.Adjust(ctx, c.ID, 5000, "opening balance"))
	testkit.Must(t, k.Payouts.AddMethod(ctx, c.ID, service.PayoutMethodInput{Kind: "paypal", Holder: "Lan", Account: "lan@example.com"}))
	if _, err := k.Payouts.Request(ctx, c, 0, false); err == nil {
		t.Error("an unverified creator cannot withdraw")
	}
	c.IsVerified = true
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 5 {
		wg.Go(func() {
			if _, err := k.Payouts.Request(ctx, c, 5000, false); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	eq(t, "successful payouts", ok, 1)
	p, _ := k.Deps.Store.Payouts.First(ctx)
	testkit.Must(t, k.Payouts.Process(ctx, staff, p.ID, domain.PayoutFailed, "", "wrong account"))
	available, _, _ := k.Deps.Store.Balance(ctx, c.ID, domain.Now())
	eq(t, "balance after failed payout", available, 5000)
	if err := k.Payouts.Process(ctx, staff, p.ID, domain.PayoutPaid, "REF", ""); err == nil {
		t.Error("a failed payout cannot be paid")
	}
}
