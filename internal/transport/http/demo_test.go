package transport_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/seed"
)

func TestDemoVisitorsCannotLockEachOtherOut(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t, func(c *config.Config) { c.Demo = true })
	fan := open(t, srv, seed.FanEmail)
	for path, form := range map[string][]string{
		"/settings/password":       {"current", seed.Password, "password", "taken-over-by-me"},
		"/settings/email":          {"password", seed.Password, "email", "me@example.com"},
		"/settings/2fa/enable":     {"code", "123456"},
		"/settings/2fa/disable":    {"password", seed.Password},
		"/settings/deactivate":     {"password", seed.Password},
		"/settings/privacy/delete": {"password", seed.Password},
	} {
		if got := fan.try(path, form...); got != http.StatusUnprocessableEntity {
			t.Errorf("%s of a shared account got %d", path, got)
		}
	}
	u := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail))
	if !security.VerifyPassword(u.PasswordHash, seed.Password) || u.TOTPSecret != "" || u.Status != domain.UserActive {
		t.Error("the shared account was changed")
	}
	if status, _, _ := fan.get("/settings/security"); status != 200 {
		t.Errorf("the page of the settings got %d", status)
	}

	guest := open(t, srv, "")
	join := func(email string) string {
		_, at, _ := guest.post("/register", "name", "Khách", "email", email, "password", "first-password", "terms", "on")
		return at
	}
	if at := join("admin2@gotreon.test"); at == "/home" {
		t.Error("a stranger got an address that looks like a sample account")
	}
	if at := join("me@example.com"); at != "/home" {
		t.Fatalf("sign-up ended at %s", at)
	}
	guest.post("/settings/password", "current", "first-password", "password", "second-password")
	me := find(t, a.Deps.Store.Users, repository.Where("email = ?", "me@example.com"))
	if !security.VerifyPassword(me.PasswordHash, "second-password") {
		t.Error("visitors cannot manage their own account")
	}
}

func TestDemoStaysOutOfSearchResults(t *testing.T) {
	t.Parallel()
	for _, demo := range []bool{true, false} {
		_, srv := newServer(t, func(c *config.Config) { c.Demo = demo })
		b := open(t, srv, "")
		_, h, _ := b.with(http.MethodGet, "/explore", "")
		_, _, robots := b.get("/robots.txt")
		if hidden := strings.Contains(h.Get("X-Robots-Tag"), "noindex"); hidden != demo || strings.Contains(robots, "Disallow: /\n") != demo {
			t.Errorf("demo %v: %q, %q", demo, h.Get("X-Robots-Tag"), robots)
		}
	}
}
