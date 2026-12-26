// Package payment abstracts the payment providers. There are two kinds: a Gateway
// charges a saved card on request, a Redirector sends the buyer to its own page
// and reports back. Business code only knows these interfaces; add a provider by
// implementing one of them and registering it in New or NewRedirects.
package payment

import (
	"context"
	"errors"
	"fmt"
)

// Card is the tokenised result of a card setup. Card numbers never reach the
// services or the database.
type Card struct {
	Token, Brand, Last4 string
	ExpMonth, ExpYear   int
}

type Charge struct {
	Token       string
	Amount      int64
	Currency    string
	Description string
	// IdempotencyKey guarantees that a retried request is charged only once.
	IdempotencyKey string
}

// DeclinedError is a normal business outcome: the bank refused the charge.
type DeclinedError struct {
	Reason string // shown to people
	// Code and Detail are the provider's own words, kept for staff and logs.
	Code, Detail string
}

func (e *DeclinedError) Error() string { return e.Reason }

func IsDeclined(err error) (*DeclinedError, bool) {
	var d *DeclinedError
	ok := errors.As(err, &d)
	return d, ok
}

type Gateway interface {
	Name() string
	// Tokenize exchanges provider input for a reusable token.
	Tokenize(ctx context.Context, number string, expMonth, expYear int, cvc string) (Card, error)
	Charge(ctx context.Context, c Charge) (reference string, err error)
	Refund(ctx context.Context, reference string, amount int64, currency string) (string, error)
}

func New(name string) (Gateway, error) {
	switch name {
	case "sandbox":
		return NewSandbox(), nil
	case "none":
		return Disabled{}, nil
	}
	return nil, fmt.Errorf("unknown payment gateway %q", name)
}

// Disabled refuses cards, for sites that only use redirect providers.
type Disabled struct{}

func (Disabled) Name() string { return "none" }

func (Disabled) Tokenize(context.Context, string, int, int, string) (Card, error) {
	return Card{}, errNoCards
}
func (Disabled) Charge(context.Context, Charge) (string, error) { return "", errNoCards }
func (Disabled) Refund(context.Context, string, int64, string) (string, error) {
	return "", errNoCards
}

var errNoCards = &DeclinedError{Reason: "Trang này hiện không nhận thẻ. Hãy chọn cách thanh toán khác."}
