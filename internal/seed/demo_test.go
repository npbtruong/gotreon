package seed

import (
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/testkit"
)

// An image is built once and started for weeks, each time on a fresh copy.
func TestOldDemoDataStartsToday(t *testing.T) {
	image, err := security.NewKeyring(config.DevSecret)
	testkit.Must(t, err)
	k := testkit.New(t, func(d *service.Deps) { d.Keys = image })
	ctx := t.Context()
	testkit.Must(t, Run(ctx, k.Deps, k.Services, 20))
	text := func(sql string) (v string) {
		t.Helper()
		testkit.Must(t, k.DB.Raw(sql).Scan(&v).Error)
		return v
	}
	const lastPayment, lastView = "SELECT substr(max(created_at), 1, 10) FROM payments", "SELECT max(day) FROM page_views"
	payment, view, views := text(lastPayment), text(lastView), text("SELECT count(*) FROM page_views")
	later := func(day string, days int) string {
		d, err := time.Parse(time.DateOnly, day)
		testkit.Must(t, err)
		return d.AddDate(0, 0, days).Format(time.DateOnly)
	}

	d := k.Deps
	d.Config.BaseURL, d.Config.Demo = "https://demo.example", true
	d.Keys, err = security.NewKeyring("the-secret-of-the-server-that-shows-it")
	testkit.Must(t, err)
	if Demo(ctx, d, k.Services) == nil {
		t.Error("a public demo starts without a password for its owner")
	}
	d.Config.DemoAdminPassword = "a-password-from-the-server"
	opens := func(password string) bool {
		t.Helper()
		fan, err := d.Store.Users.First(ctx, repository.Where("email = ?", FanEmail))
		testkit.Must(t, err)
		return security.VerifyPassword(fan.PasswordHash, password)
	}
	d.Config.DemoUserPassword = "short"
	if Demo(ctx, d, k.Services) == nil {
		t.Error("the sample accounts take a short password")
	}
	d.Config.DemoUserPassword = "handed-out-by-the-owner"
	testkit.Must(t, Demo(ctx, d, k.Services))
	if !opens("handed-out-by-the-owner") || opens(Password) {
		t.Error("the sample accounts do not use the password of the server")
	}
	d.Config.DemoUserPassword = ""
	testkit.Must(t, Demo(ctx, d, k.Services))
	if opens(Password) || opens("handed-out-by-the-owner") || opens("") {
		t.Error("the sample accounts of a public demo are open although nobody set their password")
	}

	defer domain.SetClockShift(0)
	domain.SetClockShift(40*24*time.Hour + time.Hour)
	for range 2 { // the second start finds nothing left to move
		testkit.Must(t, Demo(ctx, d, k.Services))
		if got, want := text(lastPayment), later(payment, 40); got != want {
			t.Errorf("last payment on %s, want %s", got, want)
		}
		if got, want := text(lastView), later(view, 40); got != want {
			t.Errorf("last page view on %s, want %s", got, want)
		}
	}
	if got := text("SELECT count(*) FROM page_views"); got != views {
		t.Errorf("%s page views, want %s", got, views)
	}
	due, err := k.Deps.Store.DueMemberships(ctx, domain.Now(), 1000)
	testkit.Must(t, err)
	if len(due) > 10 {
		t.Errorf("%d renewals are overdue", len(due))
	}

	testkit.Must(t, Guard(ctx, d))
	admin, err := d.Store.Users.First(ctx, repository.Where("email = ?", AdminEmail))
	testkit.Must(t, err)
	if !security.VerifyPassword(admin.PasswordHash, d.Config.DemoAdminPassword) {
		t.Error("the owner cannot sign in with the password of the server")
	}
	accounts, err := d.Store.PayoutMethods.List(ctx)
	testkit.Must(t, err)
	for _, a := range accounts {
		if _, err := d.Keys.Decrypt(a.AccountEnc); err != nil {
			t.Errorf("payout account %d: %v", a.ID, err)
		}
	}
	if len(accounts) == 0 {
		t.Error("the demo has no payout accounts")
	}
}

func TestDemoLeavesOtherDataAlone(t *testing.T) {
	k := testkit.New(t)
	k.Creator("Lan")
	if err := Demo(t.Context(), k.Deps, k.Services); err == nil {
		t.Error("the demo took over a database that somebody uses")
	}
}
