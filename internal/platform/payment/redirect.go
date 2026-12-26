package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Redirector is a provider where the buyer pays on the provider's own page: bank
// apps, QR codes, wallets. The provider reports the outcome with a signed message;
// the checkout service then completes the purchase. All amounts are Vietnamese dong.
type Redirector interface {
	Name() string  // key used in addresses and in the database
	Label() string // shown to buyers
	Live() bool    // moves real money
	// Limits are the smallest and largest amount of one payment.
	Limits() (least, most int64)
	// Window is how long the payment page accepts money.
	Window() time.Duration

	// Create opens a payment and returns the address of the payment page.
	Create(ctx context.Context, o Order) (string, error)
	// Return reads the signed result that the buyer's browser brings back.
	Return(q url.Values) (Result, error)
	// Notify reads the signed result sent from server to server.
	Notify(r *http.Request) (Result, error)
	// Answer is the reply to a notification, given what became of it.
	Answer(err error) (status int, body any)
	// Query asks the provider for the current state of a payment.
	Query(ctx context.Context, o Order) (Result, error)
	// Refund returns money of a settled payment.
	Refund(ctx context.Context, r Refund) (reference string, err error)
}

// Order identifies a payment at the provider.
type Order struct {
	Ref                 string // our unique reference: letters and digits only
	Amount              int64
	Description         string // plain ASCII, without personal data
	ReturnURL           string
	NotifyURL           string
	IP                  string
	Locale              string
	CreatedAt, ExpireAt time.Time
}

type Refund struct {
	Order     Order
	Reference string // the provider's transaction number
	Amount    int64
	Reason    string
}

type State int

const (
	Waiting State = iota // not decided yet
	Paid
	Failed
)

// Result is what a provider says about a payment.
type Result struct {
	Ref       string
	Amount    int64
	State     State
	Reference string // the provider's transaction number
	Method    string // bank or wallet used, when known
	Code      string // raw result code, for staff
	Reason    string // why it failed or is held, for the buyer
}

var (
	// ErrSignature means the message was not signed by the provider.
	ErrSignature = errors.New("payment: invalid signature")
	// ErrUnknownOrder means the order does not exist on the side that was asked.
	ErrUnknownOrder = errors.New("payment: unknown order")
	// ErrAmount means the provider reports another amount than the one ordered.
	ErrAmount = errors.New("payment: amount mismatch")
	// ErrSettled means the order already has its final state.
	ErrSettled = errors.New("payment: already settled")
	// ErrNoAnswer means the provider could not be reached or answered nonsense, so
	// the outcome of the request is unknown.
	ErrNoAnswer = errors.New("payment: no usable answer from the provider")
)

// Redirects are the redirect providers that are switched on.
type Redirects []Redirector

// Get returns a provider by name, or nil.
func (r Redirects) Get(name string) Redirector {
	for _, p := range r {
		if p.Name() == name {
			return p
		}
	}
	return nil
}

// NewRedirects builds the providers that have credentials.
func NewRedirects(v VNPayConfig, m MoMoConfig) (Redirects, error) {
	var out Redirects
	if v.TmnCode != "" || v.HashSecret != "" {
		if v.TmnCode == "" || v.HashSecret == "" {
			return nil, errors.New("VNPAY_TMN_CODE and VNPAY_HASH_SECRET must be set together")
		}
		if err := errors.Join(checkAddress("VNPAY_PAY_URL", v.PayURL), checkAddress("VNPAY_API_URL", v.APIURL)); err != nil {
			return nil, err
		}
		g := NewVNPay(v)
		if vnpayTest(g.cfg.PayURL) != vnpayTest(g.cfg.APIURL) {
			return nil, errors.New("VNPAY_PAY_URL and VNPAY_API_URL must both be live or both be test addresses")
		}
		out = append(out, g)
	}
	if m.PartnerCode != "" || m.AccessKey != "" || m.SecretKey != "" {
		if m.PartnerCode == "" || m.AccessKey == "" || m.SecretKey == "" {
			return nil, errors.New("MOMO_PARTNER_CODE, MOMO_ACCESS_KEY and MOMO_SECRET_KEY must be set together")
		}
		if err := checkAddress("MOMO_ENDPOINT", m.Endpoint); err != nil {
			return nil, err
		}
		out = append(out, NewMoMo(m))
	}
	return out, nil
}

// Live reports whether any provider moves real money.
func (r Redirects) Live() bool {
	return slices.ContainsFunc(r, Redirector.Live)
}

// CheckMix refuses test money next to a provider that moves real money: anybody
// could then buy with a published test card or a test wallet.
func CheckMix(cards Gateway, redirects Redirects) error {
	if !redirects.Live() {
		return nil
	}
	if cards.Name() == "sandbox" {
		return errors.New("PAYMENT_GATEWAY=sandbox accepts test cards and cannot run next to a live gateway; set PAYMENT_GATEWAY=none")
	}
	for _, r := range redirects {
		if !r.Live() {
			return fmt.Errorf("%s runs in test mode next to a live gateway; use live keys and addresses for both, or switch %s off", r.Label(), r.Label())
		}
	}
	return nil
}

// checkAddress accepts https addresses, and plain http on this computer.
func checkAddress(name, raw string) error {
	if raw == "" || strings.HasPrefix(raw, "https://") && hostOf(raw) != "" || strings.HasPrefix(raw, "http://") && loopback(raw) {
		return nil
	}
	return fmt.Errorf("%s must be an https address", name)
}

// loopback reports the stand-in server on this computer (package standin).
func loopback(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// client is shared: MoMo asks callers to wait at least 30 seconds.
var client = &http.Client{Timeout: 35 * time.Second}

const maxMessage = 64 << 10

// postJSON sends a request and decodes the answer with its numbers untouched,
// because signatures are computed over the exact digits.
func postJSON(ctx context.Context, address string, body any) (map[string]any, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoAnswer, err)
	}
	defer res.Body.Close()
	out, err := decode(res.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: HTTP %d: %w", ErrNoAnswer, res.StatusCode, err)
	}
	return out, nil
}

func decode(r io.Reader) (map[string]any, error) {
	d := json.NewDecoder(io.LimitReader(r, maxMessage))
	d.UseNumber()
	var out map[string]any
	if err := d.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// text returns a JSON value the way it was written.
func text(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case nil:
		return ""
	case string:
		return v
	default:
		return fmt.Sprint(v)
	}
}
