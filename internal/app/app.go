// Package app is the composition root: it builds the adapters, the services, the
// HTTP server and the background jobs, and nothing else.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/i18n"
	"github.com/npbtruong/gotreon/internal/jobs"
	"github.com/npbtruong/gotreon/internal/platform/cache"
	"github.com/npbtruong/gotreon/internal/platform/database"
	"github.com/npbtruong/gotreon/internal/platform/mailer"
	"github.com/npbtruong/gotreon/internal/platform/oauth"
	"github.com/npbtruong/gotreon/internal/platform/payment"
	"github.com/npbtruong/gotreon/internal/platform/realtime"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/platform/storage"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	transport "github.com/npbtruong/gotreon/internal/transport/http"
	"github.com/npbtruong/gotreon/migrations"
	"github.com/npbtruong/gotreon/web"
)

type App struct {
	Config   config.Config
	Log      *slog.Logger
	Deps     service.Deps
	Services *service.Services
	Jobs     *jobs.Scheduler
	Handler  http.Handler
	db       *gorm.DB
	redis    *redis.Client
}

// New wires the application. ctx bounds the lifetime of background subscriptions.
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	a := &App{Config: cfg, Log: log}
	var err error
	if a.db, err = database.Open(cfg.DatabasePath, log); err != nil {
		return nil, err
	}
	sqlDB, err := a.db.DB()
	if err != nil {
		return nil, err
	}
	if err := database.Migrate(ctx, sqlDB, migrations.Files); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}

	d := service.Deps{Config: cfg, Log: log, Store: repository.New(a.db), Cache: cache.NewMemory(), Broker: realtime.NewMemory(), Mailer: mailer.Log{Logger: log}}
	if cfg.RedisURL != "" {
		opt, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			return nil, fmt.Errorf("REDIS_URL: %w", err)
		}
		a.redis = redis.NewClient(opt)
		if err := a.redis.Ping(ctx).Err(); err != nil {
			return nil, fmt.Errorf("redis: %w", err)
		}
		d.Cache, d.Broker = cache.NewRedis(a.redis), realtime.NewRedis(ctx, a.redis)
	}
	if cfg.SMTPAddr != "" {
		d.Mailer = mailer.SMTP{Addr: cfg.SMTPAddr, User: cfg.SMTPUser, Pass: cfg.SMTPPass, From: cfg.MailFrom}
	}
	if d.Keys, err = security.NewKeyring(cfg.Secret); err != nil {
		return nil, err
	}
	if d.Files, err = storage.NewLocal(cfg.StoragePath); err != nil {
		return nil, err
	}
	if d.Gateway, err = payment.New(cfg.PaymentGateway); err != nil {
		return nil, err
	}
	if d.Redirects, err = payment.NewRedirects(payment.VNPayConfig{TmnCode: cfg.VNPayTmnCode, HashSecret: cfg.VNPayHashSecret, PayURL: cfg.VNPayPayURL, APIURL: cfg.VNPayAPIURL},
		payment.MoMoConfig{PartnerCode: cfg.MoMoPartnerCode, AccessKey: cfg.MoMoAccessKey, SecretKey: cfg.MoMoSecretKey, Endpoint: cfg.MoMoEndpoint}); err != nil {
		return nil, err
	}
	if err := checkPayments(cfg, d.Gateway, d.Redirects); err != nil {
		return nil, err
	}
	if d.I18n, err = i18n.Load(web.Files, "locales"); err != nil {
		return nil, err
	}
	if cfg.GoogleClientID != "" {
		d.Providers = append(d.Providers, oauth.Google(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.BaseURL+"/auth/google/callback"))
	}
	a.Deps, a.Services = d, service.New(d)
	a.Jobs = jobs.New(a.Services, d.Store, d.Cache, log)
	if a.Handler, err = transport.NewRouter(d, a.Services, a.Jobs, ctx.Done()); err != nil {
		return nil, err
	}
	return a, nil
}

// checkPayments keeps test money and real money apart.
func checkPayments(cfg config.Config, cards payment.Gateway, redirects payment.Redirects) error {
	if err := payment.CheckMix(cards, redirects); err != nil {
		return err
	}
	if redirects.Live() && !cfg.IsPublicHost() {
		return errors.New("live payment keys need a public APP_BASE_URL: the provider reports payments to it")
	}
	if redirects.Live() && cfg.Demo {
		return errors.New("a demo must not take real money: remove the live payment keys")
	}
	test := cards.Name() == "sandbox" || len(redirects) > 0 && !redirects.Live()
	if cfg.IsProduction() && test && !cfg.AllowTestPayments {
		return errors.New("production would accept test payments; use PAYMENT_GATEWAY=none with live keys, or ALLOW_TEST_PAYMENTS=true for a staging copy")
	}
	return nil
}

// Run serves HTTP until ctx is cancelled, then shuts down gracefully.
func (a *App) Run(ctx context.Context) error {
	srv := &http.Server{Addr: a.Config.Addr, Handler: a.Handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	if a.Config.JobsOn {
		if err := a.Jobs.Start(ctx); err != nil {
			return err
		}
		defer a.Jobs.Stop()
	}
	fail := make(chan error, 1)
	go func() { fail <- srv.ListenAndServe() }()
	a.Log.Info("gotreon is running", "url", a.Config.BaseURL, "cache", a.Deps.Cache.Name(), "mailer", a.Deps.Mailer.Name(), "gateway", a.Deps.Gateway.Name())
	select {
	case err := <-fail:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}
	// Open event streams end with ctx, so a short grace period is enough.
	stop, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(stop)
}

// Close releases the connections.
func (a *App) Close() {
	if a.redis != nil {
		_ = a.redis.Close()
	}
	if files, ok := a.Deps.Files.(io.Closer); ok {
		_ = files.Close()
	}
	if db, err := a.db.DB(); err == nil {
		_ = db.Close()
	}
}
