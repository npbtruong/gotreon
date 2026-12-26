package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/platform/security"
)

// MoMo implements one-time wallet payments (captureWallet) of the v2 gateway.
// Reference: https://developers.momo.vn/v3/docs/payment/api/wallet/onetime/
type MoMo struct{ cfg MoMoConfig }

type MoMoConfig struct {
	PartnerCode, AccessKey, SecretKey string
	Endpoint                          string // scheme and host
}

const MoMoTestEndpoint = "https://test-payment.momo.vn"

func NewMoMo(cfg MoMoConfig) *MoMo {
	if cfg.Endpoint == "" {
		cfg.Endpoint = MoMoTestEndpoint
	}
	cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	return &MoMo{cfg}
}

func (*MoMo) Name() string  { return "momo" }
func (*MoMo) Label() string { return "MoMo" }

func (g *MoMo) Live() bool {
	return hostOf(g.cfg.Endpoint) != "test-payment.momo.vn" && !loopback(g.cfg.Endpoint)
}

func (*MoMo) Limits() (int64, int64) { return 1_000, 50_000_000 }

// Window is how long we keep asking for a result. MoMo closes its page itself.
func (*MoMo) Window() time.Duration { return 2 * time.Hour }

// sign computes HMAC-SHA256 over "key=value&…" in the given order; MoMo wants the
// keys sorted and the values as they are, without URL encoding.
func (g *MoMo) sign(keys []string, value func(string) string) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		v := value(k)
		if k == "accessKey" {
			v = g.cfg.AccessKey
		}
		parts[i] = k + "=" + v
	}
	h := hmac.New(sha256.New, []byte(g.cfg.SecretKey))
	h.Write([]byte(strings.Join(parts, "&")))
	return hex.EncodeToString(h.Sum(nil))
}

// send completes a request with the common fields and the signature.
func (g *MoMo) send(ctx context.Context, path string, body map[string]any, keys ...string) (map[string]any, error) {
	body["partnerCode"], body["requestId"] = g.cfg.PartnerCode, security.Code(1, 24)
	if body["lang"] == nil {
		body["lang"] = "vi"
	}
	body["signature"] = g.sign(keys, func(k string) string { return text(body, k) })
	return postJSON(ctx, g.cfg.Endpoint+"/v2/gateway/api/"+path, body)
}

func (g *MoMo) Create(ctx context.Context, o Order) (string, error) {
	lang := "vi"
	if o.Locale == "en" {
		lang = "en"
	}
	out, err := g.send(ctx, "create", map[string]any{"requestType": "captureWallet", "orderId": o.Ref, "amount": o.Amount, "orderInfo": o.Description, "redirectUrl": o.ReturnURL, "ipnUrl": o.NotifyURL, "extraData": "", "lang": lang},
		"accessKey", "amount", "extraData", "ipnUrl", "orderId", "orderInfo", "partnerCode", "redirectUrl", "requestId", "requestType")
	if err != nil {
		return "", err
	}
	if code := text(out, "resultCode"); code != "0" {
		return "", fmt.Errorf("%w: momo create %s: %s", ErrNoAnswer, code, text(out, "message"))
	}
	pay := text(out, "payUrl")
	if u, err := url.Parse(pay); err != nil || u.Scheme != "https" && !loopback(pay) {
		return "", fmt.Errorf("%w: momo returned no payment page", ErrNoAnswer)
	}
	return pay, nil
}

var momoResultKeys = []string{"accessKey", "amount", "extraData", "message", "orderId", "orderInfo", "orderType", "partnerCode", "payType", "requestId", "responseTime", "resultCode", "transId"}

func (g *MoMo) result(value func(string) string) (Result, error) {
	if !hmac.Equal([]byte(g.sign(momoResultKeys, value)), []byte(strings.ToLower(value("signature")))) || value("partnerCode") != g.cfg.PartnerCode {
		return Result{}, ErrSignature
	}
	return momoResult(value)
}

func momoResult(value func(string) string) (Result, error) {
	r := Result{Ref: value("orderId"), Reference: value("transId"), Code: value("resultCode"), Method: value("payType")}
	amount, err := strconv.ParseInt(value("amount"), 10, 64)
	r.Amount = amount
	switch r.Code {
	case "0", "9000": // 9000 is final for payments captured in one step
		if err != nil {
			return Result{}, fmt.Errorf("%w: %q", ErrAmount, value("amount"))
		}
		r.State = Paid
	case "1000", "7000", "7002":
		r.State = Waiting
	default:
		r.State, r.Reason = Failed, "Giao dịch không thành công. Bạn chưa bị trừ tiền."
		if s, ok := momoReasons[r.Code]; ok {
			r.Reason = s
		}
	}
	return r, nil
}

func (g *MoMo) Return(q url.Values) (Result, error) { return g.result(q.Get) }

// Notify handles the IPN call, a JSON POST with the same fields as the return.
func (g *MoMo) Notify(r *http.Request) (Result, error) {
	body, err := decode(r.Body)
	if err != nil {
		return Result{}, ErrSignature
	}
	return g.result(func(k string) string { return text(body, k) })
}

func (*MoMo) Answer(err error) (int, any) {
	switch {
	case err == nil, errors.Is(err, ErrSettled):
		return http.StatusNoContent, nil
	case errors.Is(err, ErrSignature), errors.Is(err, ErrAmount):
		return http.StatusBadRequest, nil
	case errors.Is(err, ErrUnknownOrder):
		return http.StatusNotFound, nil
	}
	return http.StatusInternalServerError, nil
}

func (g *MoMo) Query(ctx context.Context, o Order) (Result, error) {
	out, err := g.send(ctx, "query", map[string]any{"orderId": o.Ref}, "accessKey", "orderId", "partnerCode", "requestId")
	if err != nil {
		return Result{}, err
	}
	code := text(out, "resultCode")
	if code == "42" {
		return Result{}, ErrUnknownOrder
	}
	// Codes below 100 describe the request itself, not the payment.
	if n, err := strconv.Atoi(code); err != nil || n > 0 && n < 100 {
		return Result{}, fmt.Errorf("%w: momo query %s: %s", ErrNoAnswer, code, text(out, "message"))
	}
	if text(out, "orderId") != o.Ref {
		return Result{}, fmt.Errorf("%w: answer for another order", ErrNoAnswer)
	}
	return momoResult(func(k string) string { return text(out, k) })
}

func (g *MoMo) Refund(ctx context.Context, r Refund) (string, error) {
	trans, err := strconv.ParseInt(r.Reference, 10, 64)
	if err != nil {
		return "", fmt.Errorf("momo refund: transaction number %q", r.Reference)
	}
	out, err := g.send(ctx, "refund", map[string]any{"orderId": r.Order.Ref + "-R" + security.Code(1, 6), "amount": r.Amount, "transId": trans, "description": r.Reason},
		"accessKey", "amount", "description", "orderId", "partnerCode", "requestId", "transId")
	if err != nil {
		return "", err
	}
	switch code := text(out, "resultCode"); code {
	case "0", "7000", "7002": // the last two are accepted and still being processed
		return text(out, "transId"), nil
	case "":
		return "", ErrNoAnswer
	default:
		return "", refused(code, text(out, "message"))
	}
}

var momoReasons = map[string]string{
	"1001": "Tài khoản không đủ số dư",
	"1002": "Ngân hàng từ chối giao dịch",
	"1003": "Giao dịch đã bị huỷ",
	"1004": "Tài khoản đã vượt hạn mức giao dịch trong ngày",
	"1005": "Đã hết thời gian chờ thanh toán",
	"1006": "Bạn đã huỷ thanh toán",
	"1007": "Tài khoản MoMo không tồn tại hoặc chưa kích hoạt",
	"1017": "Giao dịch đã bị huỷ",
	"4001": "Tài khoản MoMo đang bị hạn chế",
	"4002": "Tài khoản MoMo chưa xác thực sinh trắc học",
	"4100": "Đăng nhập MoMo không thành công",
}
