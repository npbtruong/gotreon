package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"time"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/platform/payment/standin"
)

const fakePayAddr = "127.0.0.1:9191"

// FakePay starts the stand-ins for VNPay and MoMo and points cfg to them, whatever
// keys it holds. They stop with ctx.
func FakePay(ctx context.Context, cfg *config.Config, log *slog.Logger) error {
	if cfg.IsPublic() { // anybody could press "paid" and get everything for free
		return errors.New("fakepay only runs on this computer: it needs APP_ENV=development and a localhost APP_BASE_URL")
	}
	s := standin.New("http://"+fakePayAddr, log)
	if err := s.Keep(filepath.Join(filepath.Dir(cfg.DatabasePath), "fakepay.json")); err != nil {
		return err
	}
	l, err := net.Listen("tcp", fakePayAddr)
	if err != nil {
		return fmt.Errorf("fakepay: %w", err)
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	context.AfterFunc(ctx, func() { _ = srv.Close() })
	go func() {
		if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			log.Error("fakepay stopped", "err", err)
		}
	}()
	v, m := s.Configs()
	cfg.VNPayTmnCode, cfg.VNPayHashSecret, cfg.VNPayPayURL, cfg.VNPayAPIURL = v.TmnCode, v.HashSecret, v.PayURL, v.APIURL
	cfg.MoMoPartnerCode, cfg.MoMoAccessKey, cfg.MoMoSecretKey, cfg.MoMoEndpoint = m.PartnerCode, m.AccessKey, m.SecretKey, m.Endpoint
	log.Info("fakepay plays VNPay and MoMo: no keys, no real money", "url", s.URL)
	return nil
}
