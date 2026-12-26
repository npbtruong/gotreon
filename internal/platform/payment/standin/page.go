package standin

import (
	"context"
	_ "embed"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// outcome is something that can happen on the payment page.
type outcome struct {
	Name, Label, Hint string
	vnpay, momo       string // result codes
	silent            bool   // the message to the shop gets lost
	stays             bool   // the buyer does not come back to the shop
}

var outcomes = []outcome{
	{Name: "paid", Label: "Trả tiền", Hint: "Cổng báo cho Gotreon rồi đưa bạn quay lại.", vnpay: vnpaySuccess, momo: momoSuccess},
	{Name: "cancelled", Label: "Huỷ thanh toán", Hint: "Bạn quay lại mà chưa trả tiền.", vnpay: "24", momo: "1006"},
	{Name: "poor", Label: "Không đủ số dư", Hint: "Ngân hàng hoặc ví từ chối.", vnpay: "51", momo: "1001"},
	{Name: "closed", Label: "Trả tiền rồi đóng trang", Hint: "Cổng vẫn báo cho Gotreon, nhưng bạn không quay lại.", vnpay: vnpaySuccess, momo: momoSuccess, stays: true},
	{Name: "lost", Label: "Trả tiền, thông báo thất lạc", Hint: "Gotreon phải tự hỏi lại cổng, mất 2 đến 3 phút.", vnpay: vnpaySuccess, momo: momoSuccess, stays: true, silent: true},
}

//go:embed page.html
var pageHTML string

var page = template.Must(template.New("page").Parse(pageHTML))

type view struct {
	Order    Order
	Provider string
	Amount   string
	Refunded string
	Outcomes []outcome
	Back     string // the way back to the shop, once the order is decided
	Error    string
}

func (s *Server) vnpayPage(w http.ResponseWriter, r *http.Request) {
	ref, err := s.Open(r.URL)
	if err != nil {
		s.render(w, http.StatusBadRequest, view{Error: err.Error()})
		return
	}
	s.show(w, ref)
}

func (s *Server) momoPage(w http.ResponseWriter, r *http.Request) { s.show(w, r.PathValue("ref")) }

func (s *Server) show(w http.ResponseWriter, ref string) {
	o, ok := s.Order(ref)
	if !ok {
		s.render(w, http.StatusNotFound, view{Error: "Không có đơn này: " + ref})
		return
	}
	v := view{Order: o, Provider: map[string]string{"vnpay": "VNPay", "momo": "MoMo"}[o.Gateway], Amount: dong(o.Amount), Outcomes: outcomes}
	if o.Code != "" {
		v.Back = s.back(o)
	}
	if o.Refunded > 0 {
		v.Refunded = dong(o.Refunded)
	}
	s.render(w, http.StatusOK, v)
}

func (s *Server) render(w http.ResponseWriter, status int, v view) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := page.Execute(w, v); err != nil {
		s.log.Error("fakepay page", "err", err)
	}
}

// decide is the buyer pressing one of the buttons.
func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	ref := r.PathValue("ref")
	o, ok := s.Order(ref)
	var choice outcome
	for _, c := range outcomes {
		if c.Name == r.FormValue("outcome") {
			choice = c
		}
	}
	if !ok || o.Code != "" || choice.Name == "" { // unknown, or decided in another tab
		s.show(w, ref)
		return
	}
	s.Decide(ref, map[string]string{"vnpay": choice.vnpay, "momo": choice.momo}[o.Gateway])
	o, _ = s.Order(ref)
	if choice.silent {
		s.log.Info("fakepay keeps quiet: Gotreon has to ask by itself", "order", ref)
	} else {
		s.notify(r.Context(), o)
	}
	if choice.stays {
		s.show(w, ref)
		return
	}
	http.Redirect(w, r, s.back(o), http.StatusSeeOther)
}

// back is the address that brings the buyer to the shop, with the signed result.
func (s *Server) back(o Order) string { return o.ReturnURL + "?" + s.Signed(o).Encode() }

// notify tells the shop about the outcome (IPN) and logs its answer.
func (s *Server) notify(ctx context.Context, o Order) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r, err := s.Notification(ctx, o.NotifyURL, o)
	if err != nil {
		s.log.Error("fakepay notification", "order", o.Ref, "err", err)
		return
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		s.log.Error("fakepay cannot reach the shop", "order", o.Ref, "err", err.(*url.Error).Err)
		return
	}
	defer res.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 300))
	s.log.Info("fakepay notified Gotreon", "order", o.Ref, "status", res.StatusCode, "answer", strings.TrimSpace(string(answer)))
}

// dong writes an amount the Vietnamese way: 300.000 ₫.
func dong(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s + " ₫"
}
