// Package config loads settings from the environment (and an optional .env file).
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/caarlos0/env/v11"
	"github.com/joho/godotenv"
)

type Config struct {
	Env     string `env:"APP_ENV" envDefault:"development"`
	Addr    string `env:"APP_ADDR" envDefault:"127.0.0.1:8080"` // this computer only
	BaseURL string `env:"APP_BASE_URL" envDefault:"http://localhost:8080"`
	Secret  string `env:"APP_SECRET"`

	// Proxies whose X-Forwarded-For header is believed; empty = none.
	TrustedProxies []string `env:"TRUSTED_PROXIES"`

	DatabasePath string `env:"DATABASE_PATH" envDefault:"data/gotreon.db"`
	StoragePath  string `env:"STORAGE_PATH" envDefault:"data/uploads"`
	MaxUploadMB  int64  `env:"MAX_UPLOAD_MB" envDefault:"512"`

	WriteLimit int64 `env:"WRITES_PER_MINUTE" envDefault:"240"` // form posts allowed per address
	ReadLimit  int64 `env:"READS_PER_MINUTE" envDefault:"600"`  // pages allowed per address, on a public site
	MaxBusy    int   `env:"MAX_BUSY" envDefault:"256"`          // pages worked on at the same time
	DailyMB    int64 `env:"DAILY_TRAFFIC_MB"`                   // sent in a day before the site closes; 0 = no limit

	RedisURL string `env:"REDIS_URL"` // empty = in-memory cache and pub/sub

	SMTPAddr string `env:"SMTP_ADDR"` // empty = emails are only logged and kept in the outbox
	SMTPUser string `env:"SMTP_USER"`
	SMTPPass string `env:"SMTP_PASS"`
	MailFrom string `env:"MAIL_FROM" envDefault:"Gotreon <no-reply@gotreon.local>"`

	PaymentGateway string `env:"PAYMENT_GATEWAY" envDefault:"sandbox"` // saved cards: sandbox | none

	// A production site refuses test money, because its earnings could be withdrawn.
	// Set this for a staging copy without real payouts.
	AllowTestPayments bool `env:"ALLOW_TEST_PAYMENTS"`

	// Redirect providers are on when their credentials are set. Empty addresses mean
	// the test environment of the provider.
	VNPayTmnCode    string `env:"VNPAY_TMN_CODE"`
	VNPayHashSecret string `env:"VNPAY_HASH_SECRET"`
	VNPayPayURL     string `env:"VNPAY_PAY_URL"`
	VNPayAPIURL     string `env:"VNPAY_API_URL"`
	MoMoPartnerCode string `env:"MOMO_PARTNER_CODE"`
	MoMoAccessKey   string `env:"MOMO_ACCESS_KEY"`
	MoMoSecretKey   string `env:"MOMO_SECRET_KEY"`
	MoMoEndpoint    string `env:"MOMO_ENDPOINT"`

	GoogleClientID     string `env:"GOOGLE_CLIENT_ID"`
	GoogleClientSecret string `env:"GOOGLE_CLIENT_SECRET"`

	// Demo is set by the command "gotreon demo" and never by the environment, so that
	// the easier rules of a demo cannot reach a site with real data.
	Demo              bool
	DemoAdminPassword string `env:"DEMO_ADMIN_PASSWORD"`
	DemoUserPassword  string `env:"DEMO_USER_PASSWORD"` // of the other sample accounts

	SessionTTL time.Duration `env:"SESSION_TTL" envDefault:"720h"`
	JobsOn     bool          `env:"JOBS_ENABLED" envDefault:"true"`
}

func (c Config) IsProduction() bool { return c.Env == "production" }

// IsPublic reports a site that other people can reach: production, or a
// development copy behind a tunnel. Conveniences for developers are off there.
func (c Config) IsPublic() bool { return c.IsProduction() || c.IsPublicHost() }

// IsPublicHost reports whether APP_BASE_URL points anywhere but this computer.
func (c Config) IsPublicHost() bool {
	u, err := url.Parse(c.BaseURL)
	if err != nil {
		return true
	}
	return !IsLocalHost(u.Hostname())
}

// IsLocalHost reports a name or an address of this computer.
func IsLocalHost(host string) bool {
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || err == nil && ip.Unmap().IsLoopback()
}

// DevSecret is only good enough for a copy that nobody else can reach.
const DevSecret = "gotreon-development-secret-change-me"

// Load reads .env when present, then the process environment.
func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Config{}, fmt.Errorf(".env: %w", err) // never start with half of the settings
	}
	cfg, err := env.ParseAs[Config]()
	if err != nil {
		return cfg, err
	}
	if cfg.Secret == "" {
		if cfg.IsPublic() { // the default is in the source code: it would let anybody sign links
			return cfg, errors.New("APP_SECRET is required in production and whenever APP_BASE_URL is not this computer")
		}
		cfg.Secret = DevSecret
	}
	if cfg.IsPublic() && cfg.Secret == DevSecret {
		return cfg, errors.New("APP_SECRET must not be the development default on a public site")
	}
	if len(cfg.Secret) < 32 {
		return cfg, errors.New("APP_SECRET must have at least 32 characters")
	}
	if cfg.IsProduction() && cfg.IsPublicHost() && !strings.HasPrefix(cfg.BaseURL, "https://") {
		return cfg, errors.New("APP_BASE_URL must start with https:// in production, otherwise login cookies travel unprotected")
	}
	return cfg, nil
}
