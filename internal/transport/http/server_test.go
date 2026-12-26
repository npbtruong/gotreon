package transport_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/app"
	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/seed"
	"github.com/npbtruong/gotreon/internal/testkit"
)

// servers numbers the test servers, so each one gets its own Redis database.
var servers atomic.Int32

// configIn uses memory for cache and events; TEST_REDIS_URL=redis://host:port runs
// the same tests over an empty Redis.
func configIn(dir string) config.Config {
	redisURL := os.Getenv("TEST_REDIS_URL")
	if redisURL != "" {
		redisURL = fmt.Sprintf("%s/%d", redisURL, servers.Add(1)%16)
	}
	return config.Config{RedisURL: redisURL, Env: "test", BaseURL: "http://localhost", Secret: strings.Repeat("s", 40), DatabasePath: filepath.Join(dir, "test.db"), StoragePath: filepath.Join(dir, "files"),
		MaxUploadMB: 20, SessionTTL: time.Hour, PaymentGateway: "sandbox", WriteLimit: 100_000}
}

var demoDir string

// demo builds the demo data once; every test then works on its own copy.
var demo = sync.OnceValue(func() error {
	a, err := app.New(context.Background(), configIn(demoDir), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		return err
	}
	defer a.Close()
	return seed.Run(context.Background(), a.Deps, a.Services, 45)
})

func TestMain(m *testing.M) {
	var err error
	if demoDir, err = os.MkdirTemp("", "gotreon-demo"); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(demoDir)
	os.Exit(code)
}

// newServer runs the whole application on its own copy of the demo data.
func newServer(t *testing.T, options ...func(*config.Config)) (*app.App, *httptest.Server) {
	t.Helper()
	if err := demo(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(demoDir)); err != nil {
		t.Fatal(err)
	}
	cfg := configIn(dir)
	for _, option := range options {
		option(&cfg)
	}
	a, err := app.New(t.Context(), cfg, slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelError})))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler)
	t.Cleanup(func() { srv.Close(); a.Close() })
	return a, srv
}

// withProviders switches VNPay and MoMo on, served by a stand-in.
func withProviders(p *testkit.Providers) func(*config.Config) {
	return func(cfg *config.Config) {
		v, m := p.Configs()
		cfg.VNPayTmnCode, cfg.VNPayHashSecret, cfg.VNPayPayURL, cfg.VNPayAPIURL = v.TmnCode, v.HashSecret, v.PayURL, v.APIURL
		cfg.MoMoPartnerCode, cfg.MoMoAccessKey, cfg.MoMoSecretKey, cfg.MoMoEndpoint = m.PartnerCode, m.AccessKey, m.SecretKey, m.Endpoint
	}
}
