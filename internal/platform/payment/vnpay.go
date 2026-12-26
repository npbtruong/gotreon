package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha512"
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

// VNPay implements the "PAY", "querydr" and "refund" APIs, version 2.1.0.
// Reference: https://sandbox.vnpayment.vn/apis/docs/thanh-toan-pay/pay.html
type VNPay struct{ cfg VNPayConfig }

type VNPayConfig struct {
	TmnCode, HashSecret string
	PayURL              string // payment page
	APIURL              string // query and refund
}

const (
	VNPaySandboxPayURL = "https://sandbox.vnpayment.vn/paymentv2/vpcpay.html"
	VNPaySandboxAPIURL = "https://sandbox.vnpayment.vn/merchant_webapi/api/transaction"
	vnpayTime          = "20060102150405"
)

// vietnam is UTC+7 all year; VNPay expects local time.
var vietnam = time.FixedZone("ICT", 7*3600)

func NewVNPay(cfg VNPayConfig) *VNPay {
	if cfg.PayURL == "" {
		cfg.PayURL = VNPaySandboxPayURL
	}
	if cfg.APIURL == "" {
		cfg.APIURL = VNPaySandboxAPIURL
	}
	return &VNPay{cfg}
}

func (*VNPay) Name() string  { return "vnpay" }
func (*VNPay) Label() string { return "VNPay" }

// Live is false only for the two test domains of VNPay, so an unknown address
// always counts as real money.
func (g *VNPay) Live() bool { return !vnpayTest(g.cfg.PayURL) }

func vnpayTest(address string) bool {
	host := hostOf(address)
	return host == "sandbox.vnpayment.vn" || strings.HasSuffix(host, ".vnpaytest.vn") || loopback(address)
}

// Limits are our own bounds, well inside the 12 digits VNPay accepts.
func (*VNPay) Limits() (int64, int64) { return 5_000, 1_000_000_000 }

func (*VNPay) Window() time.Duration { return 15 * time.Minute }

func (g *VNPay) sign(data string) string {
	h := hmac.New(sha512.New, []byte(g.cfg.HashSecret))
	h.Write([]byte(data))
	return hex.EncodeToString(h.Sum(nil))
}

func (g *VNPay) signed(data, signature string) bool {
	return hmac.Equal([]byte(g.sign(data)), []byte(strings.ToLower(signature)))
}

func (g *VNPay) Create(_ context.Context, o Order) (string, error) {
	locale := "vn"
	if o.Locale == "en" {
		locale = "en"
	}
	q := url.Values{
		"vnp_Version": {"2.1.0"}, "vnp_Command": {"pay"}, "vnp_TmnCode": {g.cfg.TmnCode}, "vnp_CurrCode": {"VND"},
		"vnp_Amount": {strconv.FormatInt(o.Amount*100, 10)}, "vnp_TxnRef": {o.Ref}, "vnp_OrderInfo": {o.Description}, "vnp_OrderType": {"other"},
		"vnp_Locale": {locale}, "vnp_ReturnUrl": {o.ReturnURL}, "vnp_IpAddr": {address(o.IP)},
		"vnp_CreateDate": {o.CreatedAt.In(vietnam).Format(vnpayTime)}, "vnp_ExpireDate": {o.ExpireAt.In(vietnam).Format(vnpayTime)},
	}
	// Encode sorts by name and writes spaces as "+", which is the form that is signed.
	query := q.Encode()
	return g.cfg.PayURL + "?" + query + "&vnp_SecureHash=" + g.sign(query), nil
}

// address returns an IP the API accepts: it wants at least seven characters, so
// the short form of the IPv6 loopback is replaced.
func address(ip string) string {
	if len(ip) < 7 {
		return "127.0.0.1"
	}
	return ip
}

func (g *VNPay) Return(q url.Values) (Result, error) {
	data := url.Values{}
	for k := range q {
		if strings.HasPrefix(k, "vnp_") && k != "vnp_SecureHash" && k != "vnp_SecureHashType" && q.Get(k) != "" {
			data.Set(k, q.Get(k))
		}
	}
	if !g.signed(data.Encode(), q.Get("vnp_SecureHash")) || q.Get("vnp_TmnCode") != g.cfg.TmnCode {
		return Result{}, ErrSignature
	}
	if q.Get("vnp_ResponseCode") == "" { // our own payment address is signed with the same key
		return Result{}, ErrSignature
	}
	r := Result{Ref: q.Get("vnp_TxnRef"), Reference: q.Get("vnp_TransactionNo"), Method: q.Get("vnp_BankCode"), Code: q.Get("vnp_ResponseCode"), State: Failed}
	var err error
	if r.Amount, err = vnpayAmount(q.Get("vnp_Amount")); err != nil {
		return Result{}, err
	}
	status := q.Get("vnp_TransactionStatus")
	switch {
	case r.Code == "00" && (status == "00" || status == ""):
		r.State = Paid
	case r.Code == "07" || status == "07" || status == "04":
		r.State, r.Reason = Waiting, vnpayReasons["07"]
	default:
		if r.Code == "00" {
			r.Code = status
		}
		r.Reason = vnpayReason(r.Code)
	}
	return r, nil
}

// vnpayAmount reads an amount, which VNPay multiplies by 100.
func vnpayAmount(s string) (int64, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 || n%100 != 0 {
		return 0, fmt.Errorf("%w: %q", ErrAmount, s)
	}
	return n / 100, nil
}

// Notify handles the IPN call, a GET request with the same fields as the return.
func (g *VNPay) Notify(r *http.Request) (Result, error) { return g.Return(r.URL.Query()) }

func (*VNPay) Answer(err error) (int, any) {
	code, message := "00", "Confirm Success"
	switch {
	case err == nil:
	case errors.Is(err, ErrSettled):
		code, message = "02", "Order already confirmed"
	case errors.Is(err, ErrUnknownOrder):
		code, message = "01", "Order not found"
	case errors.Is(err, ErrAmount):
		code, message = "04", "Invalid amount"
	case errors.Is(err, ErrSignature):
		code, message = "97", "Invalid signature"
	default:
		code, message = "99", "Unknown error"
	}
	return http.StatusOK, map[string]string{"RspCode": code, "Message": message}
}

// call signs the fields in the documented order, sends them and checks the
// signature of the answer, whose fields have their own order.
func (g *VNPay) call(ctx context.Context, body map[string]string, order, answer []string) (map[string]any, error) {
	parts := make([]string, len(order))
	for i, k := range order {
		parts[i] = body[k]
	}
	body["vnp_SecureHash"] = g.sign(strings.Join(parts, "|"))
	out, err := postJSON(ctx, g.cfg.APIURL, body)
	if err != nil {
		return nil, err
	}
	parts = make([]string, len(answer))
	for i, k := range answer {
		parts[i] = text(out, k)
	}
	if g.signed(strings.Join(parts, "|"), text(out, "vnp_SecureHash")) {
		return out, nil
	}
	// Requests refused before processing come back unsigned; they never carry good news.
	if code := text(out, "vnp_ResponseCode"); code != "" && code != "00" {
		return map[string]any{"vnp_ResponseCode": code, "vnp_Message": text(out, "vnp_Message")}, nil
	}
	return nil, fmt.Errorf("%w: %w", ErrNoAnswer, ErrSignature)
}

func (g *VNPay) request(command string, o Order) map[string]string {
	return map[string]string{
		"vnp_RequestId": security.Code(1, 24), "vnp_Version": "2.1.0", "vnp_Command": command, "vnp_TmnCode": g.cfg.TmnCode, "vnp_TxnRef": o.Ref,
		"vnp_TransactionDate": o.CreatedAt.In(vietnam).Format(vnpayTime), "vnp_CreateDate": time.Now().In(vietnam).Format(vnpayTime), "vnp_IpAddr": "127.0.0.1", "vnp_OrderInfo": o.Description,
	}
}

func (g *VNPay) Query(ctx context.Context, o Order) (Result, error) {
	out, err := g.call(ctx, g.request("querydr", o),
		[]string{"vnp_RequestId", "vnp_Version", "vnp_Command", "vnp_TmnCode", "vnp_TxnRef", "vnp_TransactionDate", "vnp_CreateDate", "vnp_IpAddr", "vnp_OrderInfo"},
		[]string{"vnp_ResponseId", "vnp_Command", "vnp_ResponseCode", "vnp_Message", "vnp_TmnCode", "vnp_TxnRef", "vnp_Amount", "vnp_BankCode", "vnp_PayDate", "vnp_TransactionNo",
			"vnp_TransactionType", "vnp_TransactionStatus", "vnp_OrderInfo", "vnp_PromotionCode", "vnp_PromotionAmount"})
	if err != nil {
		return Result{}, err
	}
	switch code := text(out, "vnp_ResponseCode"); code {
	case "00":
	case "91":
		return Result{}, ErrUnknownOrder
	default:
		return Result{}, fmt.Errorf("%w: vnpay query %s: %s", ErrNoAnswer, code, text(out, "vnp_Message"))
	}
	if text(out, "vnp_TxnRef") != o.Ref {
		return Result{}, fmt.Errorf("%w: answer for another order", ErrNoAnswer)
	}
	r := Result{Ref: o.Ref, Reference: text(out, "vnp_TransactionNo"), Method: text(out, "vnp_BankCode"), Code: text(out, "vnp_TransactionStatus")}
	if r.Amount, err = vnpayAmount(text(out, "vnp_Amount")); err != nil && r.Code == "00" {
		return Result{}, err
	}
	switch r.Code {
	case "00":
		r.State = Paid
	case "02":
		r.State, r.Reason = Failed, vnpayReason("")
	case "04", "07":
		r.Reason = vnpayReasons["07"]
	}
	return r, nil
}

func (g *VNPay) Refund(ctx context.Context, r Refund) (string, error) {
	kind := "03" // partial
	if r.Amount == r.Order.Amount {
		kind = "02"
	}
	body := g.request("refund", r.Order)
	body["vnp_TransactionType"], body["vnp_Amount"], body["vnp_TransactionNo"], body["vnp_CreateBy"], body["vnp_OrderInfo"] = kind, strconv.FormatInt(r.Amount*100, 10), r.Reference, "gotreon", r.Reason
	out, err := g.call(ctx, body,
		[]string{"vnp_RequestId", "vnp_Version", "vnp_Command", "vnp_TmnCode", "vnp_TransactionType", "vnp_TxnRef", "vnp_Amount", "vnp_TransactionNo", "vnp_TransactionDate", "vnp_CreateBy", "vnp_CreateDate", "vnp_IpAddr", "vnp_OrderInfo"},
		[]string{"vnp_ResponseId", "vnp_Command", "vnp_ResponseCode", "vnp_Message", "vnp_TmnCode", "vnp_TxnRef", "vnp_Amount", "vnp_BankCode", "vnp_PayDate", "vnp_TransactionNo",
			"vnp_TransactionType", "vnp_TransactionStatus", "vnp_OrderInfo"})
	if err != nil {
		return "", err
	}
	if code := text(out, "vnp_ResponseCode"); code != "00" {
		return "", refused(code, text(out, "vnp_Message"))
	}
	return text(out, "vnp_TransactionNo"), nil
}

// refused is a refund the provider did not accept.
func refused(code, message string) error {
	return &DeclinedError{Reason: "Cổng thanh toán từ chối yêu cầu hoàn tiền. Hãy kiểm tra giao dịch trên trang quản lý của cổng.", Code: code, Detail: message}
}

func vnpayReason(code string) string {
	if s, ok := vnpayReasons[code]; ok {
		return s
	}
	return "Giao dịch không thành công. Bạn chưa bị trừ tiền."
}

var vnpayReasons = map[string]string{
	"07": "Cổng thanh toán đang kiểm tra giao dịch này. Chúng tôi sẽ báo ngay khi có kết quả.",
	"09": "Thẻ hoặc tài khoản chưa đăng ký thanh toán trực tuyến",
	"10": "Thông tin thẻ hoặc tài khoản không đúng quá 3 lần",
	"11": "Đã hết thời gian chờ thanh toán",
	"12": "Thẻ hoặc tài khoản đang bị khoá",
	"13": "Mã xác thực OTP không đúng",
	"24": "Bạn đã huỷ thanh toán",
	"51": "Tài khoản không đủ số dư",
	"65": "Tài khoản đã vượt hạn mức giao dịch trong ngày",
	"75": "Ngân hàng đang bảo trì",
	"79": "Nhập sai mật khẩu thanh toán quá số lần cho phép",
}
