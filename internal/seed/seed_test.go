package seed

import (
	"testing"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/testkit"
)

// The demo lives through real renewals, payouts and refunds, so it doubles as a
// long scenario test: the ledger has to agree with the payments at the end.
func TestDemoDataIsConsistent(t *testing.T) {
	k := testkit.New(t)
	testkit.Must(t, Run(t.Context(), k.Deps, k.Services, 75))

	var wrong int64
	testkit.Must(t, k.DB.Raw(`SELECT count(*) FROM payments p WHERE p.status IN ('succeeded','partially_refunded','refunded')
		AND p.creator_net <> (SELECT coalesce(sum(l.amount), 0) FROM ledger_entries l WHERE l.payment_id = p.id AND l.kind = 'earning')`).Scan(&wrong).Error)
	if wrong != 0 {
		t.Errorf("%d payments do not match their ledger entry", wrong)
	}
	testkit.Must(t, k.DB.Raw(`SELECT count(*) FROM creators c WHERE c.paid_count <> (SELECT count(*) FROM memberships m WHERE m.creator_id = c.id AND m.kind <> 'free' AND m.tier_id IS NOT NULL AND m.is_blocked = 0 AND m.status IN ('active','trialing','past_due'))`).Scan(&wrong).Error)
	if wrong != 0 {
		t.Errorf("%d pages show a wrong member count", wrong)
	}
	testkit.Must(t, k.DB.Raw(`SELECT count(*) FROM creators WHERE is_verified = 1 AND (avatar_url = '' OR cover_url = '')`).Scan(&wrong).Error)
	if wrong != 0 {
		t.Errorf("%d pages lost their artwork", wrong)
	}
	testkit.Must(t, k.DB.Raw(`SELECT count(*) FROM polls l JOIN posts p ON p.id = l.post_id WHERE p.status = 'published' AND l.ends_at > ? AND EXISTS (SELECT 1 FROM poll_votes v JOIN poll_options o ON o.id = v.option_id WHERE o.poll_id = l.id)`, domain.Now().AddDate(0, 0, 7)).Scan(&wrong).Error)
	if wrong == 0 {
		t.Error("no poll is open for a visitor")
	}
	for _, table := range []string{"memberships", "payments", "payouts", "posts", "comments", "chat_messages", "messages", "gifts", "purchases", "reports", "strikes", "support_tickets", "niches", "disputes", "refunds", "checkouts"} {
		var n int64
		testkit.Must(t, k.DB.Table(table).Count(&n).Error)
		if n == 0 {
			t.Errorf("demo has no %s", table)
		}
	}
}

// The demo password is in the source code, so demo accounts stay on this computer.
func TestGuardKeepsTheDemoPrivate(t *testing.T) {
	ctx, k := t.Context(), testkit.New(t)
	owner := func(password string) {
		t.Helper()
		_, err := k.Admin.EnsureOwner(ctx, AdminEmail, password)
		testkit.Must(t, err)
	}
	at := func(env, base string) error {
		d := k.Deps
		d.Config.Env, d.Config.BaseURL = env, base
		return Guard(ctx, d)
	}
	owner(Password)
	testkit.Must(t, at("development", "http://localhost:8080"))
	if at("development", "https://demo.tunnel.example") == nil {
		t.Error("a public address accepted the published password")
	}
	owner("another-long-password")
	testkit.Must(t, at("development", "https://demo.tunnel.example"))
	if at("production", "https://gotreon.example") == nil {
		t.Error("production accepted demo accounts")
	}
}
