package standin

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/npbtruong/gotreon/internal/platform/payment"
)

func start(t *testing.T, file string) (*Server, payment.Redirects) {
	t.Helper()
	s := New("", slog.New(slog.DiscardHandler))
	if err := s.Keep(file); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	s.URL = srv.URL
	r, err := payment.NewRedirects(s.Configs())
	if err != nil {
		t.Fatal(err)
	}
	return s, r
}

// An order made today can be refunded after the computer was restarted.
func TestOrdersSurviveARestart(t *testing.T) {
	file := filepath.Join(t.TempDir(), "fakepay.json")
	s, shop := start(t, file)
	order := payment.Order{Ref: "GT1", Amount: 300_000, Description: "Mộc Lam", ReturnURL: "http://localhost:8080/pay/momo/return", NotifyURL: "http://localhost:8080/pay/momo/ipn"}
	if _, err := shop.Get("momo").Create(t.Context(), order); err != nil {
		t.Fatal(err)
	}
	s.Pay("GT1")

	s, shop = start(t, file)
	r, err := shop.Get("momo").Query(t.Context(), order)
	if err != nil || r.State != payment.Paid {
		t.Fatalf("after the restart: %+v, %v", r, err)
	}
	if o, _ := s.Order("GT1"); !o.Paid() || o.Trans != r.Reference {
		t.Errorf("order = %+v", o)
	}

	if err := os.WriteFile(file, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := New("", slog.New(slog.DiscardHandler)).Keep(file); err == nil {
		t.Error("a damaged file was ignored")
	}
}

func TestPageRefusesWhatTheProviderWouldRefuse(t *testing.T) {
	s, _ := start(t, filepath.Join(t.TempDir(), "fakepay.json"))
	for path, want := range map[string]int{"/vnpay/pay?vnp_TxnRef=GT1&vnp_SecureHash=00": http.StatusBadRequest, "/momo/pay/nothing": http.StatusNotFound} {
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != want || strings.Contains(w.Body.String(), "<form") {
			t.Errorf("%s = %d", path, w.Code)
		}
	}
	for n, want := range map[int64]string{999: "999 ₫", 300_000: "300.000 ₫", 12_345_678: "12.345.678 ₫"} {
		if got := dong(n); got != want {
			t.Errorf("%d = %q", n, got)
		}
	}
}
