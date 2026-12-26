package seed

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
)

// madeAt is the setting that tells which moment the demo data calls "now".
const madeAt = "demo_made_at"

const demoNotice = "Đây là bản demo với dữ liệu mẫu, mọi thay đổi sẽ mất khi máy chủ khởi động lại. Đừng nhập thông tin thật."

func mark(ctx context.Context, d service.Deps, t time.Time) error {
	return d.Store.Settings.Upsert(ctx, &domain.Setting{Key: madeAt, Value: t.Format(time.RFC3339), UpdatedAt: domain.Now()})
}

// Demo gets the demo data ready for visitors and creates it when the database is
// empty. An image carries the data ready-made, because creating it takes minutes on
// a small server; Demo then moves it to the present and gives the owner a password
// that is not in the source code.
func Demo(ctx context.Context, d service.Deps, s *service.Services) error {
	password := d.Config.DemoAdminPassword
	if d.Config.IsPublic() && len(password) < 16 {
		return errors.New("a public demo needs DEMO_ADMIN_PASSWORD with at least 16 characters")
	}
	made, err := d.Store.Settings.Maybe(ctx, repository.Where("key = ?", madeAt))
	if err != nil {
		return err
	}
	if made != nil {
		err = bringToToday(ctx, d, made.Value)
	} else if n, e := d.Store.Users.Count(ctx); e != nil || n > 0 {
		err = errors.Join(e, errors.New("this database holds other data than the demo; choose an empty one with DATABASE_PATH"))
	} else {
		err = Run(ctx, d, s, DefaultDays)
	}
	if err != nil {
		return err
	}
	if err := rekey(ctx, d); err != nil {
		return err
	}
	if password != "" {
		if _, err := s.Admin.EnsureOwner(ctx, AdminEmail, password); err != nil {
			return err
		}
	}
	if err := lockSamples(ctx, d); err != nil {
		return err
	}
	return d.Store.Settings.Upsert(ctx, &domain.Setting{Key: "announcement_bar", Value: demoNotice, UpdatedAt: domain.Now()})
}

// lockSamples gives the other sample accounts a password that is not in the source
// code. Without one of its own a public demo keeps them closed: a stranger who read
// the code could otherwise change every page of it.
func lockSamples(ctx context.Context, d service.Deps) error {
	password := d.Config.DemoUserPassword
	switch {
	case password == "" && !d.Config.IsPublic():
		return nil
	case password == "":
		d.Log.Warn("the sample accounts are closed; set DEMO_USER_PASSWORD to open them")
		password = security.Token(32)
	case len(password) < 12:
		return errors.New("DEMO_USER_PASSWORD needs at least 12 characters")
	}
	_, err := d.Store.Users.Update(ctx, map[string]any{"password_hash": security.HashPassword(password)},
		repository.Where("email LIKE ? AND email <> ?", "%"+domain.SampleDomain, AdminEmail))
	return err
}

// bringToToday moves the data forward by whole days, so that charts end today and no
// month of overdue renewals is waiting.
func bringToToday(ctx context.Context, d service.Deps, made string) error {
	at, err := time.Parse(time.RFC3339, made)
	if err != nil {
		return fmt.Errorf("%s: %w", madeAt, err)
	}
	days := int(domain.Now().Sub(at) / (24 * time.Hour))
	if days <= 0 {
		return nil
	}
	return d.Store.Tx(ctx, func(ctx context.Context) error {
		if err := d.Store.ShiftDates(ctx, days); err != nil {
			return err
		}
		return mark(ctx, d, at.AddDate(0, 0, days))
	})
}

// rekey encrypts the payout accounts with the secret of this server. An image is
// built without that secret, so they arrive encrypted with the development one.
func rekey(ctx context.Context, d service.Deps) error {
	old, err := security.NewKeyring(config.DevSecret)
	if err != nil {
		return err
	}
	rows, err := d.Store.PayoutMethods.List(ctx)
	if err != nil {
		return err
	}
	for _, m := range rows {
		if _, err := d.Keys.Decrypt(m.AccountEnc); err == nil {
			continue
		}
		number, err := old.Decrypt(m.AccountEnc)
		if err != nil {
			continue // added by a visitor under another secret
		}
		if _, err := d.Store.PayoutMethods.Update(ctx, map[string]any{"account_enc": d.Keys.Encrypt(number)}, repository.ByID(m.ID)); err != nil {
			return err
		}
	}
	return nil
}
