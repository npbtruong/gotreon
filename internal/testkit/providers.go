package testkit

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/npbtruong/gotreon/internal/platform/payment"
	"github.com/npbtruong/gotreon/internal/platform/payment/standin"
)

// Providers are the stand-ins for VNPay and MoMo, with failures reported to the test.
type Providers struct {
	*standin.Server
	t *testing.T
}

// ProviderOrder is a payment as the provider sees it.
type ProviderOrder = standin.Order

func NewProviders(t *testing.T) *Providers {
	p := &Providers{Server: standin.New("", slog.New(slog.NewTextHandler(t.Output(), nil))), t: t}
	srv := httptest.NewServer(p.Handler())
	t.Cleanup(srv.Close)
	p.URL = srv.URL
	return p
}

func (p *Providers) Redirects() payment.Redirects {
	r, err := payment.NewRedirects(p.Configs())
	Must(p.t, err)
	return r
}

// Order returns a copy of what the provider knows about an order.
func (p *Providers) Order(ref string) ProviderOrder {
	p.t.Helper()
	o, ok := p.Server.Order(ref)
	if !ok {
		p.t.Fatalf("the provider does not know order %q", ref)
	}
	return o
}

// Open is the buyer's browser reaching the payment page. It returns the order.
func (p *Providers) Open(payURL string) string {
	p.t.Helper()
	u, err := url.Parse(payURL)
	Must(p.t, err)
	ref, err := p.Server.Open(u)
	if err != nil {
		p.t.Fatalf("%s: %v", payURL, err)
	}
	return ref
}

// Result is the signed message about an order, as a query string.
func (p *Providers) Result(ref string) url.Values {
	p.t.Helper()
	return p.Signed(p.Order(ref))
}

// Notification is the server-to-server request that carries a result.
func (p *Providers) Notification(base string, o ProviderOrder) *http.Request {
	p.t.Helper()
	r, err := p.Server.Notification(p.t.Context(), base+"/pay/"+o.Gateway+"/ipn", o)
	Must(p.t, err)
	return r
}
