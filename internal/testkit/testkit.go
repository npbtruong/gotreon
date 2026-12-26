// Package testkit builds real services on a temporary database for tests.
package testkit

import (
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/cache"
	"github.com/npbtruong/gotreon/internal/platform/database"
	"github.com/npbtruong/gotreon/internal/platform/mailer"
	"github.com/npbtruong/gotreon/internal/platform/payment"
	"github.com/npbtruong/gotreon/internal/platform/realtime"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/platform/storage"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/migrations"
)

type Kit struct {
	*service.Services
	Deps service.Deps
	DB   *gorm.DB
	T    *testing.T
}

// New returns services backed by a fresh migrated database. An option may replace
// parts, for example the redirect payment providers.
func New(t *testing.T, options ...func(*service.Deps)) *Kit {
	t.Helper()
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := database.Open(filepath.Join(dir, "test.db"), log)
	Must(t, err)
	sqlDB, _ := db.DB()
	Must(t, database.Migrate(t.Context(), sqlDB, migrations.Files))
	keys, err := security.NewKeyring("test-secret-test-secret-test-secret")
	Must(t, err)
	files, err := storage.NewLocal(filepath.Join(dir, "files"))
	Must(t, err)
	t.Cleanup(func() { _ = files.Close(); _ = sqlDB.Close() })
	d := service.Deps{Config: config.Config{Env: "test", BaseURL: "http://localhost", MaxUploadMB: 10, SessionTTL: 3600e9}, Log: log, Store: repository.New(db), Cache: cache.NewMemory(),
		Broker: realtime.NewMemory(), Keys: keys, Files: files, Gateway: payment.NewSandbox(), Mailer: mailer.Log{Logger: log}}
	for _, option := range options {
		option(&d)
	}
	return &Kit{Services: service.New(d), Deps: d, DB: db, T: t}
}

func Must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// User creates a verified user with a card (behaviour from the test number).
func (k *Kit) User(name, card string) *domain.User {
	k.T.Helper()
	u := domain.NewUser(domain.Slugify(name)+"@example.com", domain.Slugify(name), name)
	u.EmailVerifiedAt = domain.Ptr(domain.Now())
	Must(k.T, k.Deps.Store.Users.Create(k.T.Context(), u))
	if card != "" {
		_, err := k.Billing.AddCard(k.T.Context(), u.ID, service.CardInput{Number: card, CVC: "123", Month: 12, Year: 2090})
		Must(k.T, err)
	}
	return u
}

// Creator creates a published USD page with monthly tiers at the given prices.
func (k *Kit) Creator(name string, prices ...int64) (*domain.Creator, []domain.Tier) {
	k.T.Helper()
	ctx := k.T.Context()
	c, err := k.Creators.Create(ctx, k.User(name, ""), name, domain.Slugify(name), "USD", 0, false)
	Must(k.T, err)
	Must(k.T, k.Creators.MarkPublished(ctx, c))
	for i, p := range prices {
		Must(k.T, k.Tiers.Save(ctx, c, &domain.Tier{Name: "Tier " + string(rune('A'+i)), PriceMinor: p, AnnualEnabled: true, AnnualDiscount: 10, Status: domain.TierPublished}, nil))
	}
	tiers, err := k.Tiers.List(ctx, c.ID, true)
	Must(k.T, err)
	return k.Reload(c), tiers
}

func (k *Kit) Reload(c *domain.Creator) *domain.Creator {
	k.T.Helper()
	c, err := k.Deps.Store.Creators.Get(k.T.Context(), c.ID)
	Must(k.T, err)
	return c
}
