package payment_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/platform/payment"
	"github.com/npbtruong/gotreon/internal/testkit"
)

func order(p payment.Redirector) payment.Order {
	at := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	return payment.Order{Ref: "GT261225ABC", Amount: 150_000, Description: "Gotreon GT261225ABC", ReturnURL: "https://gotreon.example/pay/" + p.Name() + "/return", NotifyURL: "https://gotreon.example/pay/" + p.Name() + "/ipn",
		IP: "203.0.113.7", Locale: "vi", CreatedAt: at, ExpireAt: at.Add(15 * time.Minute)}
}

// The expected address and signature were computed outside Go.
func TestVNPayAddressIsSigned(t *testing.T) {
	g := payment.NewVNPay(payment.VNPayConfig{TmnCode: "DEMOSHOP", HashSecret: "SECRET"})
	got, err := g.Create(t.Context(), order(g))
	testkit.Must(t, err)
	want := "https://sandbox.vnpayment.vn/paymentv2/vpcpay.html?vnp_Amount=15000000&vnp_Command=pay&vnp_CreateDate=20261225070000&vnp_CurrCode=VND&vnp_ExpireDate=20261225071500&vnp_IpAddr=203.0.113.7&vnp_Locale=vn&vnp_OrderInfo=Gotreon+GT261225ABC&vnp_OrderType=other&vnp_ReturnUrl=https%3A%2F%2Fgotreon.example%2Fpay%2Fvnpay%2Freturn&vnp_TmnCode=DEMOSHOP&vnp_TxnRef=GT261225ABC&vnp_Version=2.1.0" +
		"&vnp_SecureHash=da700d90a0eae9f36a9d318c3534cefe15196fb1f876d635951660429d271f4e8dc3821697f68e5410def3c160a58b0369269716d5652a6acd4185f9a050cbc4"
	if got != want {
		t.Errorf("payment page\n got %s\nwant %s", got, want)
	}
	for page, live := range map[string]bool{"": false, "https://pay.vnpaytest.vn/paymentv2/vpcpay.html": false, "https://pay.vnpay.example/vpcpay.html": true, "https://vnpaytest.vn.example/": true, "https://notvnpaytest.vn/": true} {
		if got := payment.NewVNPay(payment.VNPayConfig{PayURL: page}).Live(); got != live {
			t.Errorf("address %q moves real money = %v, want %v", page, got, live)
		}
	}
}

// Both providers follow the same life of a payment.
func TestProvidersPayQueryAndRefund(t *testing.T) {
	for _, name := range []string{"vnpay", "momo"} {
		t.Run(name, func(t *testing.T) {
			ctx, p := t.Context(), testkit.NewProviders(t)
			g := p.Redirects().Get(name)
			o := order(g)
			if _, err := g.Query(ctx, o); !errors.Is(err, payment.ErrUnknownOrder) {
				t.Errorf("query before the payment page = %v, want unknown order", err)
			}
			page, err := g.Create(ctx, o)
			testkit.Must(t, err)
			if ref := p.Open(page); ref != o.Ref || p.Order(ref).Amount != o.Amount || p.Order(ref).ReturnURL != o.ReturnURL {
				t.Fatalf("the provider received %+v", p.Order(ref))
			}
			r, err := g.Query(ctx, o)
			testkit.Must(t, err)
			if r.State != payment.Waiting {
				t.Errorf("state before paying = %v", r.State)
			}
			p.Pay(o.Ref)
			r, err = g.Query(ctx, o)
			testkit.Must(t, err)
			if r.State != payment.Paid || r.Amount != o.Amount || r.Reference != p.Order(o.Ref).Trans {
				t.Errorf("query after paying = %+v", r)
			}
			back, err := g.Return(p.Result(o.Ref))
			testkit.Must(t, err)
			told, err := g.Notify(p.Notification("http://shop.example", p.Order(o.Ref)))
			testkit.Must(t, err)
			if back != told || told.State != payment.Paid || told.Ref != o.Ref || told.Amount != o.Amount || told.Reference != r.Reference {
				t.Errorf("return %+v and notification %+v differ from the payment", back, told)
			}
			for _, amount := range []int64{50_000, 100_000} {
				if _, err := g.Refund(ctx, payment.Refund{Order: o, Reference: r.Reference, Amount: amount, Reason: "Hoan tien"}); err != nil {
					t.Fatalf("refund %d: %v", amount, err)
				}
			}
			if d, ok := payment.IsDeclined(func() error {
				_, err := g.Refund(ctx, payment.Refund{Order: o, Reference: r.Reference, Amount: 1_000, Reason: "Hoan tien"})
				return err
			}()); !ok || d.Code == "" {
				t.Error("refunding more than was paid must be declined with the code of the provider")
			}
			p.Down(true)
			if _, err := g.Query(ctx, o); !errors.Is(err, payment.ErrNoAnswer) {
				t.Errorf("query while the provider is down = %v", err)
			}
			if _, err := g.Refund(ctx, payment.Refund{Order: o, Reference: r.Reference, Amount: 1_000}); !errors.Is(err, payment.ErrNoAnswer) {
				t.Errorf("refund while the provider is down = %v", err)
			}
		})
	}
}

// Every field of a message is covered by its signature.
func TestTamperedMessagesAreRefused(t *testing.T) {
	for _, name := range []string{"vnpay", "momo"} {
		p := testkit.NewProviders(t)
		g := p.Redirects().Get(name)
		page, err := g.Create(t.Context(), order(g))
		testkit.Must(t, err)
		ref := p.Open(page)
		p.Pay(ref)
		good := p.Result(ref)
		for k := range good {
			q := url.Values{}
			for n := range good {
				q.Set(n, good.Get(n))
			}
			q.Set(k, "1"+q.Get(k))
			if k == "message" || k == "orderInfo" || k == "vnp_OrderInfo" {
				q.Set(k, "x")
			}
			if _, err := g.Return(q); !errors.Is(err, payment.ErrSignature) {
				t.Errorf("%s accepted a changed %s: %v", g.Name(), k, err)
			}
		}
		for _, q := range []url.Values{{}, {"vnp_SecureHash": {""}}, {"signature": {""}}} {
			if _, err := g.Return(q); !errors.Is(err, payment.ErrSignature) {
				t.Errorf("%s accepted an empty message: %v", g.Name(), err)
			}
		}
		for _, body := range []string{"", "null", "[]", `{"amount":`} {
			if _, err := g.Notify(httptest.NewRequest(http.MethodPost, "/ipn", strings.NewReader(body))); !errors.Is(err, payment.ErrSignature) {
				t.Errorf("%s accepted the body %q: %v", g.Name(), body, err)
			}
		}
		p.Decide(ref, map[string]string{"vnpay": "24", "momo": "1006"}[g.Name()])
		r, err := g.Return(p.Result(ref))
		testkit.Must(t, err)
		if r.State != payment.Failed || r.Reason != "Bạn đã huỷ thanh toán" {
			t.Errorf("%s cancelled payment = %+v", g.Name(), r)
		}
	}
}

func TestAnswersToNotifications(t *testing.T) {
	v, m := payment.NewVNPay(payment.VNPayConfig{}), payment.NewMoMo(payment.MoMoConfig{})
	for _, c := range []struct {
		err   error
		vnpay string
		momo  int
	}{{nil, "00", 204}, {payment.ErrSettled, "02", 204}, {payment.ErrUnknownOrder, "01", 404}, {payment.ErrAmount, "04", 400}, {payment.ErrSignature, "97", 400}, {errors.New("disk full"), "99", 500}} {
		status, body := v.Answer(c.err)
		if got := body.(map[string]string)["RspCode"]; status != 200 || got != c.vnpay {
			t.Errorf("VNPay answer to %v = %d %s, want %s", c.err, status, got, c.vnpay)
		}
		if status, body := m.Answer(c.err); status != c.momo || body != nil {
			t.Errorf("MoMo answer to %v = %d %v, want %d", c.err, status, body, c.momo)
		}
	}
}

func TestProviderSettings(t *testing.T) {
	if r, err := payment.NewRedirects(payment.VNPayConfig{}, payment.MoMoConfig{}); err != nil || len(r) != 0 {
		t.Errorf("without keys = %v, %v", r, err)
	}
	if _, err := payment.NewRedirects(payment.VNPayConfig{TmnCode: "X"}, payment.MoMoConfig{}); err == nil {
		t.Error("half of the VNPay keys must stop the start")
	}
	if _, err := payment.NewRedirects(payment.VNPayConfig{}, payment.MoMoConfig{PartnerCode: "X", AccessKey: "Y"}); err == nil {
		t.Error("half of the MoMo keys must stop the start")
	}
	live, err := payment.NewRedirects(payment.VNPayConfig{TmnCode: "X", HashSecret: "Y", PayURL: "https://pay.vnpay.example/", APIURL: "https://api.vnpay.example/"}, payment.MoMoConfig{})
	testkit.Must(t, err)
	if payment.CheckMix(payment.NewSandbox(), live) == nil {
		t.Error("test cards next to real money must stop the start")
	}
	none, err := payment.New("none")
	testkit.Must(t, err)
	testkit.Must(t, payment.CheckMix(none, live))

	keys := payment.VNPayConfig{TmnCode: "X", HashSecret: "Y"}
	halfLive, plain := keys, keys
	halfLive.PayURL = "https://pay.vnpay.example/" // refunds would go to the test address
	plain.PayURL, plain.APIURL = "http://pay.vnpay.example/", "http://api.vnpay.example/"
	for name, v := range map[string]payment.VNPayConfig{"live page with the test API": halfLive, "addresses without TLS": plain} {
		if _, err := payment.NewRedirects(v, payment.MoMoConfig{}); err == nil {
			t.Errorf("%s must stop the start", name)
		}
	}
	test, err := payment.NewRedirects(keys, payment.MoMoConfig{})
	testkit.Must(t, err)
	testkit.Must(t, payment.CheckMix(payment.NewSandbox(), test))
	if payment.CheckMix(none, append(live, test...)) == nil {
		t.Error("a test wallet next to real money must stop the start")
	}
}

// Our own payment address carries a valid signature, but it is no result.
func TestPaymentAddressIsNoResult(t *testing.T) {
	p := testkit.NewProviders(t)
	g := p.Redirects().Get("vnpay")
	link, err := g.Create(t.Context(), order(g))
	testkit.Must(t, err)
	u, err := url.Parse(link)
	testkit.Must(t, err)
	if r, err := g.Return(u.Query()); !errors.Is(err, payment.ErrSignature) {
		t.Errorf("the payment address was read as a result: %+v, %v", r, err)
	}
}
