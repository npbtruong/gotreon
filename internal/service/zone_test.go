package service_test

import (
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/testkit"
)

// Money reports are cut at midnight in Vietnam, whatever UTC says.
func TestMonthsOfTheReports(t *testing.T) {
	k := testkit.New(t)
	ctx, s := t.Context(), k.Deps.Store
	c, _ := k.Creator("Lan Anh", 1000)
	month := domain.MonthStart(domain.Now(), 0)
	for at, amount := range map[time.Time]int64{month.Add(-time.Minute): 100, month: 20, month.Add(time.Minute): 3} {
		testkit.Must(t, s.Ledger.Create(ctx, &domain.LedgerEntry{Model: domain.Model{CreatedAt: at}, CreatorID: c.ID, Kind: "earning", Amount: amount, Currency: "USD", AvailableAt: at}))
	}
	this, last := domain.MonthOf(domain.Now()), domain.MonthOf(domain.MonthStart(domain.Now(), -1))
	rows, err := s.Statements(ctx, c.ID)
	testkit.Must(t, err)
	eq(t, "statements", len(rows), 2)
	eq(t, "this month", rows[0], repository.Statement{Month: this, Earnings: 23})
	eq(t, "last month", rows[1], repository.Statement{Month: last, Earnings: 100})
	o, err := k.Insights.Overview(ctx, c.ID)
	testkit.Must(t, err)
	eq(t, "card of this month", o.ThisMonth, 23)
	eq(t, "card of last month", o.LastMonth, 100)
	eq(t, "bars", len(o.Earnings), 12)
	eq(t, "last bar", o.Earnings[11], repository.Point{Label: this, Value: 23})
	eq(t, "bar before", o.Earnings[10], repository.Point{Label: last, Value: 100})
}

// The database groups with a fixed distance to UTC; it has to agree with the zone.
func TestDatabaseAgreesWithTheHomeZone(t *testing.T) {
	k := testkit.New(t)
	for at := time.Date(2020, 1, 1, 0, 30, 0, 0, time.UTC); at.Year() < 2040; at = at.Add(97*time.Hour + 13*time.Minute) {
		if _, s := at.In(domain.HomeZone).Zone(); s != 7*3600 {
			t.Fatalf("%s is %d seconds from UTC", at, s)
		}
	}
	var got string
	testkit.Must(t, k.DB.Raw("SELECT strftime('%Y-%m', ?, '+7 hours')", time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC)).Scan(&got).Error)
	eq(t, "month", got, "2027-01")
}

// A year and a joining date are meant in the zone of the reader.
func TestFiltersUseTheReadersZone(t *testing.T) {
	k := testkit.New(t)
	ctx, s := t.Context(), k.Deps.Store
	c, _ := k.Creator("Lan Anh", 1000)
	u := k.User("Fan", "")
	at := time.Date(2025, 12, 31, 20, 0, 0, 0, time.UTC) // New Year in Vietnam, not yet in Paris
	testkit.Must(t, s.Payments.Create(ctx, &domain.Payment{Model: domain.Model{CreatedAt: at}, UserID: u.ID, CreatorID: c.ID, Kind: "tip", Status: domain.PaymentSucceeded, Currency: "USD", Total: 100, Invoice: "GT-X"}))
	m := domain.NewMembership(u.ID, c.ID)
	m.JoinedAt = at
	testkit.Must(t, s.Memberships.Create(ctx, m))
	for zone, year := range map[string]int{"Asia/Ho_Chi_Minh": 2026, "Europe/Paris": 2025} {
		l := domain.LoadZone(zone)
		day := at.In(l).Format(time.DateOnly)
		for _, y := range []int{2025, 2026} {
			page, err := k.Billing.History(ctx, u.ID, y, l, 1)
			testkit.Must(t, err)
			eq(t, zone+" payments of the year", len(page.Items) == 1, y == year)
		}
		for _, d := range []string{"2025-12-31", "2026-01-01"} {
			rows, err := s.AudienceAll(ctx, c.ID, repository.AudienceFilter{JoinedFrom: d, JoinedTo: d, Zone: l})
			testkit.Must(t, err)
			eq(t, zone+" members of "+d, len(rows) == 1, d == day)
		}
	}
}

// Dates in notifications and emails are those of the person who gets them.
func TestRemindersUseTheZoneOfTheMember(t *testing.T) {
	k := testkit.New(t)
	ctx, s := t.Context(), k.Deps.Store
	c, tiers := k.Creator("Lan Anh", 1000)
	end := time.Now().UTC().Truncate(24 * time.Hour).Add(44 * time.Hour) // 20:00 UTC: already the next day in Vietnam
	for name, zone := range map[string]string{"Home": "", "New York": "America/New_York"} {
		u := k.User(name, "")
		u.Timezone = zone
		testkit.Must(t, s.Users.Save(ctx, u))
		m := domain.NewMembership(u.ID, c.ID)
		m.Kind, m.Cadence, m.TierID, m.PriceMinor, m.Currency, m.PeriodStart, m.PeriodEnd = domain.KindPaid, domain.Annual, &tiers[0].ID, 1000, "USD", domain.Ptr(end.AddDate(-1, 0, 0)), &end
		testkit.Must(t, s.Memberships.Create(ctx, m))
	}
	n, err := k.Memberships.RemindRenewals(ctx)
	testkit.Must(t, err)
	eq(t, "reminders", n, 2)
	for name, zone := range map[string]string{"Home": "Asia/Ho_Chi_Minh", "New York": "America/New_York"} {
		u, err := s.Users.First(ctx, repository.Where("display_name = ?", name))
		testkit.Must(t, err)
		note, err := s.Notifications.First(ctx, repository.Where("user_id = ? AND kind = ?", u.ID, "membership_ending"))
		testkit.Must(t, err)
		eq(t, "date for "+name, note.Params["date"], end.In(domain.LoadZone(zone)).Format("02/01/2006"))
	}
}
