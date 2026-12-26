// Package standin plays the part of the VNPay and MoMo servers on this computer, so
// payments can be tried without keys from them. The tests and the command
// "gotreon fakepay" use it. No money is involved.
//
// It checks every signature with its own code, written from the documentation of the
// providers, so a mistake in the adapters cannot cancel itself out. A misunderstanding
// of that documentation stays invisible here: only their own test systems show it.
package standin

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/npbtruong/gotreon/internal/platform/payment"
)

// These keys are published on purpose. They open nothing but this server.
const (
	vnpayCode, vnpaySecret               = "TESTSHOP", "vnpay-test-secret"
	momoPartner, momoAccess, momoSecret  = "MOMOTEST", "momo-access", "momo-secret"
	vnpaySuccess, momoSuccess, momoWaits = "00", "0", "1000"
)

type Server struct {
	URL string // where the shop and the buyer reach this server

	log    *slog.Logger
	mu     sync.Mutex
	orders map[string]*Order
	trans  int64 // the last transaction number
	file   string
	down   bool
	refuse bool
}

// Order is a payment as the provider sees it.
type Order struct {
	Gateway   string
	Ref       string
	Amount    int64
	Code      string // result code; "" while the buyer has not decided
	Trans     string
	Refunded  int64
	ReturnURL string
	NotifyURL string
	Info      string
	Date      string // VNPay: when the order was made
	Request   string // MoMo: the request that made it
}

// Paid reports whether the buyer paid.
func (o Order) Paid() bool {
	return o.Gateway == "vnpay" && o.Code == vnpaySuccess || o.Gateway == "momo" && o.Code == momoSuccess
}

func New(url string, log *slog.Logger) *Server {
	return &Server{URL: url, log: log, orders: map[string]*Order{}, trans: time.Now().Unix()}
}

// Handler serves the interfaces for the shop and the pages for the buyer.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /vnpay/api", s.vnpayAPI)
	mux.HandleFunc("POST /v2/gateway/api/{action}", s.momoAPI)
	mux.HandleFunc("GET /vnpay/pay", s.vnpayPage)
	mux.HandleFunc("GET /momo/pay/{ref}", s.momoPage)
	mux.HandleFunc("POST /orders/{ref}", s.decide)
	return http.NewCrossOriginProtection().Handler(mux)
}

// Configs are the settings that point the adapters to this server.
func (s *Server) Configs() (payment.VNPayConfig, payment.MoMoConfig) {
	return payment.VNPayConfig{TmnCode: vnpayCode, HashSecret: vnpaySecret, PayURL: s.URL + "/vnpay/pay", APIURL: s.URL + "/vnpay/api"},
		payment.MoMoConfig{PartnerCode: momoPartner, AccessKey: momoAccess, SecretKey: momoSecret, Endpoint: s.URL}
}

// Keep remembers the orders in a file, so an order can still be paid or refunded
// after a restart.
func (s *Server) Keep(file string) error {
	raw, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(raw, &s.orders)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %w", file, err)
	}
	s.file = file
	return nil
}

// save writes the orders down. The caller holds the lock.
func (s *Server) save() {
	if s.file == "" {
		return
	}
	raw, err := json.MarshalIndent(s.orders, "", " ")
	if err == nil {
		err = os.WriteFile(s.file, raw, 0o600)
	}
	if err != nil {
		s.log.Error("fakepay cannot save its orders", "err", err)
	}
}

// add takes a new order in. The caller holds the lock.
func (s *Server) add(o *Order) {
	s.trans++
	o.Trans = strconv.FormatInt(s.trans, 10)
	s.orders[o.Ref] = o
	s.save()
}

// Down makes the servers answer with an error page; Refuse makes them refuse refunds.
func (s *Server) Down(v bool)   { s.mu.Lock(); s.down = v; s.mu.Unlock() }
func (s *Server) Refuse(v bool) { s.mu.Lock(); s.refuse = v; s.mu.Unlock() }

// Order returns a copy of what the provider knows about an order.
func (s *Server) Order(ref string) (Order, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o := s.orders[ref]; o != nil {
		return *o, true
	}
	return Order{}, false
}

// Decide sets the outcome of an order: a result code of its provider.
func (s *Server) Decide(ref, code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o := s.orders[ref]; o != nil {
		o.Code = code
		s.save()
	}
}

// Pay lets the buyer pay in full.
func (s *Server) Pay(ref string) {
	if o, _ := s.Order(ref); o.Gateway == "vnpay" {
		s.Decide(ref, vnpaySuccess)
	} else {
		s.Decide(ref, momoSuccess)
	}
}

func mac(h func() hash.Hash, secret, data string) string {
	m := hmac.New(h, []byte(secret))
	m.Write([]byte(data))
	return hex.EncodeToString(m.Sum(nil))
}

// Open is the buyer's browser reaching the payment page. It returns the order, or the
// reason why the provider would show an error instead.
func (s *Server) Open(u *url.URL) (string, error) {
	if ref, ok := strings.CutPrefix(u.Path, "/momo/pay/"); ok {
		return ref, nil
	}
	// The signature covers the query exactly as it was sent, without the signature.
	data, signature, found := strings.Cut(u.RawQuery, "&vnp_SecureHash=")
	if !found || mac(sha512.New, vnpaySecret, data) != signature {
		return "", errors.New("VNPay would refuse the signature")
	}
	q := u.Query()
	var names []string
	for pair := range strings.SplitSeq(data, "&") {
		name, _, _ := strings.Cut(pair, "=")
		names = append(names, name)
	}
	if !slices.IsSorted(names) {
		return "", fmt.Errorf("VNPay needs sorted fields, got %v", names)
	}
	for _, k := range []string{"vnp_Version", "vnp_Command", "vnp_TmnCode", "vnp_Amount", "vnp_CreateDate", "vnp_ExpireDate", "vnp_CurrCode", "vnp_IpAddr", "vnp_Locale", "vnp_OrderInfo", "vnp_OrderType", "vnp_ReturnUrl", "vnp_TxnRef"} {
		if q.Get(k) == "" {
			return "", fmt.Errorf("VNPay needs %s", k)
		}
	}
	n, err := strconv.ParseInt(q.Get("vnp_Amount"), 10, 64)
	if err != nil {
		return "", fmt.Errorf("vnp_Amount: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ref, back := q.Get("vnp_TxnRef"), q.Get("vnp_ReturnUrl")
	if s.orders[ref] == nil {
		// A shop tells VNPay its IPN address in their dashboard; here it follows from
		// the return address.
		s.add(&Order{Gateway: "vnpay", Ref: ref, Amount: n / 100, ReturnURL: back, NotifyURL: strings.TrimSuffix(back, "/return") + "/ipn", Info: q.Get("vnp_OrderInfo"), Date: q.Get("vnp_CreateDate")})
	}
	return ref, nil
}

// Signed is the signed message about an order, as a query string.
func (s *Server) Signed(o Order) url.Values {
	if o.Gateway == "vnpay" {
		q := url.Values{"vnp_Amount": {strconv.FormatInt(o.Amount*100, 10)}, "vnp_BankCode": {"NCB"}, "vnp_CardType": {"ATM"}, "vnp_OrderInfo": {o.Info}, "vnp_PayDate": {o.Date},
			"vnp_ResponseCode": {o.Code}, "vnp_TmnCode": {vnpayCode}, "vnp_TransactionNo": {o.Trans}, "vnp_TransactionStatus": {vnpayStatus(o.Code)}, "vnp_TxnRef": {o.Ref}}
		q.Set("vnp_SecureHash", mac(sha512.New, vnpaySecret, q.Encode()))
		return q
	}
	q := url.Values{"partnerCode": {momoPartner}, "orderId": {o.Ref}, "requestId": {o.Request}, "amount": {strconv.FormatInt(o.Amount, 10)}, "orderInfo": {o.Info}, "orderType": {"momo_wallet"},
		"transId": {o.Trans}, "resultCode": {o.Code}, "message": {"Thành công."}, "payType": {"qr"}, "responseTime": {"1721720620078"}, "extraData": {""}}
	q.Set("signature", mac(sha256.New, momoSecret, fmt.Sprintf("accessKey=%s&amount=%s&extraData=%s&message=%s&orderId=%s&orderInfo=%s&orderType=%s&partnerCode=%s&payType=%s&requestId=%s&responseTime=%s&resultCode=%s&transId=%s",
		momoAccess, q.Get("amount"), "", q.Get("message"), o.Ref, q.Get("orderInfo"), "momo_wallet", momoPartner, "qr", q.Get("requestId"), q.Get("responseTime"), o.Code, o.Trans)))
	return q
}

func vnpayStatus(code string) string {
	if code == vnpaySuccess {
		return "00"
	}
	return "02"
}

// Notification is the server-to-server request that carries a result to the shop.
func (s *Server) Notification(ctx context.Context, address string, o Order) (*http.Request, error) {
	q := s.Signed(o)
	if o.Gateway == "vnpay" {
		return http.NewRequestWithContext(ctx, http.MethodGet, address+"?"+q.Encode(), nil)
	}
	body := map[string]any{}
	for k := range q {
		body[k] = q.Get(k)
	}
	for _, k := range []string{"amount", "transId", "resultCode", "responseTime"} {
		body[k] = json.Number(q.Get(k))
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, address, strings.NewReader(string(raw)))
	if err == nil {
		r.Header.Set("Content-Type", "application/json")
	}
	return r, err
}

// --- The interfaces for the shop --------------------------------------------------------

func (s *Server) read(w http.ResponseWriter, r *http.Request) map[string]any {
	if s.down {
		http.Error(w, "<h1>Bad Gateway</h1>", http.StatusBadGateway)
		return nil
	}
	d := json.NewDecoder(r.Body)
	d.UseNumber()
	body := map[string]any{}
	if err := d.Decode(&body); err != nil {
		s.log.Error("fakepay got a request that is not JSON", "path", r.URL.Path, "err", err)
		http.Error(w, "not JSON", http.StatusBadRequest)
		return nil
	}
	return body
}

func join(body map[string]any, sep string, keys ...string) string {
	out := make([]string, len(keys))
	for i, k := range keys {
		if v, ok := body[k]; ok {
			out[i] = fmt.Sprint(v)
		}
	}
	return strings.Join(out, sep)
}

func (s *Server) vnpayAPI(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body := s.read(w, r)
	if body == nil {
		return
	}
	command := fmt.Sprint(body["vnp_Command"])
	keys := []string{"vnp_RequestId", "vnp_Version", "vnp_Command", "vnp_TmnCode", "vnp_TxnRef", "vnp_TransactionDate", "vnp_CreateDate", "vnp_IpAddr", "vnp_OrderInfo"}
	if command == "refund" {
		keys = []string{"vnp_RequestId", "vnp_Version", "vnp_Command", "vnp_TmnCode", "vnp_TransactionType", "vnp_TxnRef", "vnp_Amount", "vnp_TransactionNo", "vnp_TransactionDate", "vnp_CreateBy", "vnp_CreateDate", "vnp_IpAddr", "vnp_OrderInfo"}
	}
	if mac(sha512.New, vnpaySecret, join(body, "|", keys...)) != body["vnp_SecureHash"] {
		_ = json.NewEncoder(w).Encode(map[string]string{"vnp_ResponseCode": "97", "vnp_Message": "Invalid Checksum"})
		return
	}
	o := s.orders[fmt.Sprint(body["vnp_TxnRef"])]
	out := map[string]any{"vnp_ResponseId": "r1", "vnp_Command": command, "vnp_ResponseCode": "00", "vnp_Message": "Success", "vnp_TmnCode": vnpayCode, "vnp_TxnRef": body["vnp_TxnRef"]}
	if o == nil || o.Gateway != "vnpay" || o.Date != body["vnp_TransactionDate"] {
		out["vnp_ResponseCode"], out["vnp_Message"] = "91", "Transaction not found"
	} else {
		out["vnp_Amount"], out["vnp_BankCode"], out["vnp_PayDate"], out["vnp_TransactionNo"], out["vnp_TransactionType"], out["vnp_OrderInfo"] = strconv.FormatInt(o.Amount*100, 10), "NCB", o.Date, o.Trans, "01", o.Info
		out["vnp_TransactionStatus"] = "01"
		if o.Code != "" {
			out["vnp_TransactionStatus"] = vnpayStatus(o.Code)
		}
		if command == "refund" {
			n, _ := strconv.ParseInt(fmt.Sprint(body["vnp_Amount"]), 10, 64)
			kind := map[bool]string{true: "02", false: "03"}[n/100 == o.Amount]
			switch {
			case s.refuse, n%100 != 0, o.Code != vnpaySuccess, o.Refunded+n/100 > o.Amount, body["vnp_TransactionType"] != kind, body["vnp_TransactionNo"] != o.Trans:
				out["vnp_ResponseCode"], out["vnp_Message"] = "99", "Refund refused"
			default:
				o.Refunded += n / 100
				s.save()
				out["vnp_TransactionNo"] = o.Trans + "9"
			}
		}
	}
	keys = []string{"vnp_ResponseId", "vnp_Command", "vnp_ResponseCode", "vnp_Message", "vnp_TmnCode", "vnp_TxnRef", "vnp_Amount", "vnp_BankCode", "vnp_PayDate", "vnp_TransactionNo", "vnp_TransactionType", "vnp_TransactionStatus", "vnp_OrderInfo"}
	if command == "querydr" {
		keys = append(keys, "vnp_PromotionCode", "vnp_PromotionAmount")
	}
	out["vnp_SecureHash"] = mac(sha512.New, vnpaySecret, join(out, "|", keys...))
	_ = json.NewEncoder(w).Encode(out)
}

func (s *Server) momoAPI(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	body := s.read(w, r)
	if body == nil {
		return
	}
	get := func(k string) string { return fmt.Sprint(body[k]) }
	action, raw := r.PathValue("action"), ""
	switch action {
	case "create":
		raw = fmt.Sprintf("accessKey=%s&amount=%s&extraData=%s&ipnUrl=%s&orderId=%s&orderInfo=%s&partnerCode=%s&redirectUrl=%s&requestId=%s&requestType=%s", momoAccess, get("amount"), get("extraData"), get("ipnUrl"), get("orderId"), get("orderInfo"), get("partnerCode"), get("redirectUrl"), get("requestId"), get("requestType"))
	case "query":
		raw = fmt.Sprintf("accessKey=%s&orderId=%s&partnerCode=%s&requestId=%s", momoAccess, get("orderId"), get("partnerCode"), get("requestId"))
	case "refund":
		raw = fmt.Sprintf("accessKey=%s&amount=%s&description=%s&orderId=%s&partnerCode=%s&requestId=%s&transId=%s", momoAccess, get("amount"), get("description"), get("orderId"), get("partnerCode"), get("requestId"), get("transId"))
	}
	out := map[string]any{"partnerCode": momoPartner, "orderId": get("orderId"), "requestId": get("requestId"), "resultCode": 0, "message": "Thành công.", "responseTime": 1721720620078}
	defer func() { _ = json.NewEncoder(w).Encode(out) }()
	if mac(sha256.New, momoSecret, raw) != body["signature"] {
		out["resultCode"], out["message"] = 11, "Access denied"
		return
	}
	n, _ := strconv.ParseInt(get("amount"), 10, 64)
	switch action {
	case "create":
		if s.orders[get("orderId")] != nil {
			out["resultCode"], out["message"] = 41, "Duplicated orderId"
			return
		}
		s.add(&Order{Gateway: "momo", Ref: get("orderId"), Amount: n, ReturnURL: get("redirectUrl"), NotifyURL: get("ipnUrl"), Info: get("orderInfo"), Request: get("requestId")})
		out["amount"], out["payUrl"] = n, s.URL+"/momo/pay/"+get("orderId")
	case "query":
		o := s.orders[get("orderId")]
		if o == nil {
			out["resultCode"], out["message"] = 42, "Invalid orderId"
			return
		}
		code := momoWaits
		if o.Code != "" {
			code = o.Code
		}
		out["amount"], out["transId"], out["payType"], out["resultCode"] = o.Amount, json.Number(o.Trans), "qr", json.Number(code)
	case "refund":
		for _, o := range s.orders {
			if o.Trans == get("transId") && o.Gateway == "momo" {
				if s.refuse || o.Code != momoSuccess || o.Refunded+n > o.Amount {
					out["resultCode"], out["message"] = 1080, "Refund rejected"
					return
				}
				o.Refunded += n
				s.save()
				out["amount"], out["transId"] = n, json.Number(o.Trans+"9")
				return
			}
		}
		out["resultCode"], out["message"] = 42, "Not found"
	}
}
