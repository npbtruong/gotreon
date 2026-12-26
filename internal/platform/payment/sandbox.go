package payment

import (
	"context"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/platform/security"
)

// Sandbox simulates a provider without moving money. It refuses every number
// that is not a well-known test card, so a real card can never be entered.
type Sandbox struct{}

func NewSandbox() *Sandbox { return &Sandbox{} }

type testCard struct{ Number, Brand, Behaviour, Label string }

// TestCards lists the accepted numbers and what each one simulates.
var TestCards = []testCard{
	{"4242424242424242", "Visa", "ok", "Thanh toán thành công"},
	{"5555555555554444", "Mastercard", "ok", "Thanh toán thành công"},
	{"4000000000000002", "Visa", "declined", "Ngân hàng từ chối"},
	{"4000000000009995", "Visa", "funds", "Không đủ số dư"},
	{"4000000000000341", "Visa", "renewal", "Lần đầu thành công, gia hạn thất bại"},
}

func (*Sandbox) Name() string { return "sandbox" }

func (*Sandbox) Tokenize(_ context.Context, number string, month, year int, cvc string) (Card, error) {
	number = strings.NewReplacer(" ", "", "-", "").Replace(number)
	for _, c := range TestCards {
		if c.Number != number {
			continue
		}
		now := time.Now()
		if month < 1 || month > 12 || year < now.Year() || (year == now.Year() && month < int(now.Month())) {
			return Card{}, &DeclinedError{Reason: "Thẻ đã hết hạn"}
		}
		if len(cvc) < 3 || len(cvc) > 4 {
			return Card{}, &DeclinedError{Reason: "Mã CVC không hợp lệ"}
		}
		return Card{Token: "tok_" + c.Behaviour + "_" + security.Token(12), Brand: c.Brand, Last4: number[len(number)-4:], ExpMonth: month, ExpYear: year}, nil
	}
	return Card{}, &DeclinedError{Reason: "Môi trường thử nghiệm chỉ nhận thẻ test, ví dụ 4242 4242 4242 4242"}
}

func (*Sandbox) Charge(_ context.Context, c Charge) (string, error) {
	switch {
	case strings.HasPrefix(c.Token, "tok_declined_"):
		return "", &DeclinedError{Reason: "Ngân hàng từ chối giao dịch"}
	case strings.HasPrefix(c.Token, "tok_funds_"):
		return "", &DeclinedError{Reason: "Tài khoản không đủ số dư"}
	case strings.HasPrefix(c.Token, "tok_renewal_") && strings.HasPrefix(c.IdempotencyKey, "renew-"):
		return "", &DeclinedError{Reason: "Thẻ bị từ chối khi gia hạn"}
	case c.Token == "" || c.Amount <= 0:
		return "", &DeclinedError{Reason: "Phương thức thanh toán không hợp lệ"}
	}
	return "ch_" + security.Token(12), nil
}

func (*Sandbox) Refund(_ context.Context, _ string, _ int64, _ string) (string, error) {
	return "re_" + security.Token(12), nil
}
