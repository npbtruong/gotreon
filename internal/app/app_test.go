package app

import (
	"log/slog"
	"testing"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/platform/payment"
)

// Anybody can press "paid" on the stand-in, so it must not serve a site that others reach.
func TestFakePayStaysOnThisComputer(t *testing.T) {
	for _, cfg := range []config.Config{
		{Env: "production", BaseURL: "https://gotreon.example"},
		{Env: "production", BaseURL: "http://localhost:8080", AllowTestPayments: true},
		{Env: "development", BaseURL: "https://demo.tunnel.example"},
	} {
		if err := FakePay(t.Context(), &cfg, slog.New(slog.DiscardHandler)); err == nil || cfg.VNPayTmnCode != "" {
			t.Errorf("fakepay runs for %s %s", cfg.Env, cfg.BaseURL)
		}
	}
}

// Test money must never turn into earnings that somebody can withdraw.
func TestTestMoneyStaysOutOfProduction(t *testing.T) {
	keys := payment.VNPayConfig{TmnCode: "X", HashSecret: "Y"}
	liveKeys := keys
	liveKeys.PayURL, liveKeys.APIURL = "https://pay.vnpay.example/", "https://api.vnpay.example/"
	test, err := payment.NewRedirects(keys, payment.MoMoConfig{})
	if err != nil {
		t.Fatal(err)
	}
	live, err := payment.NewRedirects(liveKeys, payment.MoMoConfig{})
	if err != nil {
		t.Fatal(err)
	}
	const site, desk = "https://gotreon.example", "http://localhost:8080"
	for _, c := range []struct {
		name, env, base string
		cards           payment.Gateway
		redirects       payment.Redirects
		allow, ok       bool
	}{
		{"development with test cards", "development", desk, payment.NewSandbox(), test, false, true},
		{"development behind a tunnel", "development", site, payment.NewSandbox(), test, false, true},
		{"production with test cards", "production", site, payment.NewSandbox(), nil, false, false},
		{"production with a test wallet", "production", site, payment.Disabled{}, test, false, false},
		{"staging", "production", site, payment.NewSandbox(), test, true, true},
		{"production", "production", site, payment.Disabled{}, live, false, true},
		{"production without payments", "production", site, payment.Disabled{}, nil, false, true},
		{"live keys and test cards", "production", site, payment.NewSandbox(), live, true, false},
		{"live keys on a desk", "development", desk, payment.Disabled{}, live, false, false},
	} {
		err := checkPayments(config.Config{Env: c.env, BaseURL: c.base, AllowTestPayments: c.allow}, c.cards, c.redirects)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if checkPayments(config.Config{Env: "demo", BaseURL: site, Demo: true}, payment.Disabled{}, live) == nil {
		t.Error("a demo takes real money")
	}
}
