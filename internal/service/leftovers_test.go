package service_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/testkit"
)

// A member in payment retry tries another card. A typed card that the bank refuses
// must be free to go; a saved one stays the chosen one for the next retry.
func TestRefusedCardIsNotKept(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000)
	u := k.User("Fan", failsLater)
	m := join(k, u, c, tiers[0], domain.Monthly)
	first := *m.PaymentMethodID
	rewind(k, m, 40)
	_ = k.Memberships.Renew(ctx, m.ID)
	eq(t, "status before", member(k, u, c).Status, domain.MemberPastDue)

	bad, err := k.Billing.AddCard(ctx, u.ID, service.CardInput{Number: declined, CVC: "123", Month: 12, Year: 2090})
	testkit.Must(t, err)
	if k.Memberships.UseCard(ctx, u, m.ID, bad.ID, true) == nil {
		t.Fatal("a refused card settled the payment")
	}
	eq(t, "card after a refused typed one", *member(k, u, c).PaymentMethodID, first)
	k.Billing.DropMethod(ctx, u.ID, bad.ID)
	n, err := k.Deps.Store.PaymentMethods.Count(ctx, repository.Where("user_id = ?", u.ID))
	testkit.Must(t, err)
	eq(t, "saved cards", n, 1)

	bad, err = k.Billing.AddCard(ctx, u.ID, service.CardInput{Number: declined, CVC: "123", Month: 12, Year: 2090})
	testkit.Must(t, err)
	_ = k.Memberships.UseCard(ctx, u, m.ID, bad.ID, false)
	eq(t, "card after a refused saved one", *member(k, u, c).PaymentMethodID, bad.ID)
}

// The offer shown before paying promises as many renewals as the membership then has.
func TestOfferCountsTheRenewalsThatAreLeft(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000)
	testkit.Must(t, k.Promotions.Save(ctx, c.ID, &domain.Promotion{Title: "Mở hàng", Kind: "discount", Scope: "membership", PercentOff: 20, Periods: 3, StartsAt: domain.Now().AddDate(0, 0, -1), Active: true}))
	for cadence, want := range map[domain.Cadence]int{domain.Monthly: 2, domain.Annual: 0} {
		u := k.User("Fan "+string(cadence), okCard)
		q, _, err := k.Memberships.Quote(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: cadence})
		testkit.Must(t, err)
		eq(t, "shown "+string(cadence), q.DiscountNext(), want)
		eq(t, "booked "+string(cadence), join(k, u, c, tiers[0], cadence).DiscountLeft, want)
	}
	tiers[0].TrialDays = 7
	testkit.Must(t, k.Tiers.Save(ctx, c, &tiers[0], nil))
	u := k.User("Trial", okCard)
	q, _, err := k.Memberships.Quote(ctx, u, c, service.SubscribeInput{TierID: tiers[0].ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	eq(t, "after a trial", q.DiscountNext(), 3)
	eq(t, "booked after a trial", join(k, u, c, tiers[0], domain.Monthly).DiscountLeft, 3)
}

// Only emails that a switch in the settings controls may say that they can be turned off.
func TestEmailFooterIsTrue(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	u := k.User("Fan", "")
	testkit.Must(t, k.Users.UpdateNotifications(ctx, u, nil, nil)) // everything off
	for _, kind := range domain.NotificationKinds {
		eq(t, kind.Key+" can be turned off", slices.Contains(u.MutedEmails, kind.Key), domain.EmailOptional(kind.Key))
	}
	u = k.User("Reader", "")
	testkit.Must(t, k.Notify.Send(ctx, service.Note{UserID: u.ID, Kind: "payment_receipt", Params: map[string]string{"amount": "1", "creator": "Lan"}, URL: "/"}))
	testkit.Must(t, k.Notify.Send(ctx, service.Note{UserID: u.ID, Kind: "security", Params: map[string]string{"title": "x"}, URL: "/"}))
	for _, tpl := range service.DefaultEmailTemplates {
		testkit.Must(t, k.Notify.Template(ctx, u.Email, "vi", tpl.Key, nil, "/", "Mở"))
	}
	testkit.Must(t, k.Notify.Plain(ctx, u.Email, "vi", "automation", "Chào", "Chào", "/"))
	mails, err := k.Deps.Store.Emails.List(ctx, repository.Where("recipient = ?", u.Email))
	testkit.Must(t, err)
	eq(t, "emails", len(mails), len(service.DefaultEmailTemplates)+3)
	for _, e := range mails {
		eq(t, e.Kind+" offers to turn it off", strings.Contains(e.HTML, "tắt loại email"), e.Kind == "payment_receipt")
	}
}

// The total of a member covers the shop and forgets refunds, on every screen.
func TestTotalSupport(t *testing.T) {
	k := testkit.New(t)
	ctx := t.Context()
	c, tiers := k.Creator("Lan Anh", 1000)
	other, _ := k.Creator("Page Two", 1000)
	testkit.Must(t, k.DB.Exec("DELETE FROM tax_rates").Error)
	testkit.Must(t, k.Deps.Store.TaxRates.Create(ctx, &domain.TaxRate{Country: "VN", Name: "VAT", RateBps: 1000, Active: true}))
	big, small := k.User("Big", okCard), k.User("Small", okCard)
	for _, u := range []*domain.User{big, small} {
		_, err := k.Deps.Store.Users.Update(ctx, map[string]any{"country": "VN"}, repository.ByID(u.ID))
		testkit.Must(t, err)
		u.Country = "VN"
	}
	buy := func(u *domain.User, page *domain.Creator, price int64) {
		t.Helper()
		p := &domain.Product{CreatorID: page.ID, Title: "Sách ảnh", Kind: "download", PriceMinor: price, Status: "published"}
		testkit.Must(t, k.Deps.Store.Products.Create(ctx, p))
		_, err := k.Shop.Buy(ctx, u, service.ItemInput{Type: domain.ItemProduct, ID: p.ID})
		testkit.Must(t, err)
	}
	total := func(u *domain.User) int64 {
		t.Helper()
		m, _, _, err := k.Memberships.Member(ctx, c.ID, member(k, u, c).ID)
		testkit.Must(t, err)
		own, err := k.Memberships.Get(ctx, u.ID, m.ID)
		testkit.Must(t, err)
		eq(t, "the member sees", own.Supported, m.Supported)
		return m.Supported
	}
	buy(big, c, 700) // before joining
	buy(big, other, 5000)
	join(k, big, c, tiers[0], domain.Monthly)
	join(k, small, c, tiers[0], domain.Monthly)
	eq(t, "membership and shop", total(big), 1700)
	eq(t, "membership only", total(small), 1000)

	list := func(f repository.AudienceFilter) []domain.Membership {
		t.Helper()
		p, err := k.Memberships.Audience(ctx, c.ID, f, 1, 10)
		testkit.Must(t, err)
		eq(t, "count", int(p.Total), len(p.Items))
		return p.Items
	}
	if got := list(repository.AudienceFilter{Sort: "lifetime"}); got[0].UserID != big.ID || got[0].Supported != 1700 || got[1].Supported != 1000 {
		t.Errorf("sorted by total: %d, %d", got[0].Supported, got[1].Supported)
	}
	eq(t, "members from 1500", len(list(repository.AudienceFilter{MinLifetime: 1500})), 1)

	p, err := k.Deps.Store.Payments.First(ctx, repository.Where("user_id = ? AND creator_id = ? AND kind = ?", big.ID, c.ID, domain.PayProduct))
	testkit.Must(t, err)
	testkit.Must(t, k.Billing.Refund(ctx, p.ID, c.ID, p.Total/2, c.UserID, "half"))
	eq(t, "after half a refund", total(big), 1350)
	testkit.Must(t, k.Billing.Refund(ctx, p.ID, c.ID, p.Total-p.Total/2, c.UserID, "rest"))
	eq(t, "after a full refund", total(big), 1000)

	// A purchase in the shop does not use up the trial of a tier.
	buy(small, other, 300)
	otherTier := domain.Tier{Name: "Thử", PriceMinor: 900, TrialDays: 7, Status: domain.TierPublished}
	testkit.Must(t, k.Tiers.Save(ctx, other, &otherTier, nil))
	q, _, err := k.Memberships.Quote(ctx, small, other, service.SubscribeInput{TierID: otherTier.ID, Cadence: domain.Monthly})
	testkit.Must(t, err)
	eq(t, "trial after a purchase", q.TrialDays, 7)
}

// The chart is named after twelve months, so it has twelve.
func TestOverviewCoversAYear(t *testing.T) {
	k := testkit.New(t)
	c, _ := k.Creator("Lan Anh", 1000)
	o, err := k.Insights.Overview(t.Context(), c.ID)
	testkit.Must(t, err)
	eq(t, "months", len(o.Earnings), 12)
	eq(t, "last month", o.Earnings[11].Label, domain.Now().Format("2006-01"))
}
