package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/payment"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
)

// BillingService moves money: charges, refunds, disputes and the ledger. Every
// charge of the platform goes through Charge.
type BillingService struct {
	Deps
	notify   *NotifyService
	platform *PlatformService
	members  *MembershipService // set after construction: refunds may end a membership
}

// --- Payment methods -----------------------------------------------------------------

func (s *BillingService) Methods(ctx context.Context, userID int64) ([]domain.PaymentMethod, error) {
	return s.Store.PaymentMethods.List(ctx, repository.Where("user_id = ?", userID), repository.Order("is_default DESC, id DESC"))
}

type CardInput struct {
	Number, CVC string
	Month, Year int
}

// AddCard tokenises a card with the gateway and saves only the token.
func (s *BillingService) AddCard(ctx context.Context, userID int64, in CardInput) (*domain.PaymentMethod, error) {
	if in.Year > 0 && in.Year < 100 {
		in.Year += 2000
	}
	card, err := s.Gateway.Tokenize(ctx, in.Number, in.Month, in.Year, strings.TrimSpace(in.CVC))
	if d, ok := payment.IsDeclined(err); ok {
		return nil, domain.InvalidField("card", d.Reason)
	}
	if err != nil {
		return nil, err
	}
	n, err := s.Store.PaymentMethods.Count(ctx, repository.Where("user_id = ?", userID))
	if err != nil {
		return nil, err
	}
	m := &domain.PaymentMethod{UserID: userID, Gateway: s.Gateway.Name(), Token: card.Token, Brand: card.Brand, Last4: card.Last4, ExpMonth: card.ExpMonth, ExpYear: card.ExpYear, IsDefault: n == 0}
	return m, s.Store.PaymentMethods.Create(ctx, m)
}

func (s *BillingService) SetDefaultMethod(ctx context.Context, userID, id int64) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if ok, err := s.Store.PaymentMethods.Exists(ctx, repository.Where("id = ? AND user_id = ?", id, userID)); err != nil || !ok {
			return domain.ErrNotFound
		}
		_, err := s.Store.PaymentMethods.Update(ctx, map[string]any{"is_default": repository.Expr("id = ?", id)}, repository.Where("user_id = ?", userID))
		return err
	})
}

func (s *BillingService) RemoveMethod(ctx context.Context, userID, id int64) error {
	inUse, err := s.Store.Memberships.Exists(ctx, repository.Where("user_id = ? AND payment_method_id = ? AND kind = ? AND cancel_at_end = ? AND status <> ?", userID, id, domain.KindPaid, false, domain.MemberEnded))
	if err != nil {
		return err
	}
	if inUse {
		return domain.Invalid("Thẻ đang dùng để gia hạn gói thành viên. Hãy đổi sang thẻ khác trước.")
	}
	if err := s.Store.ChangeMembership(ctx, map[string]any{"payment_method_id": nil}, repository.Where("user_id = ? AND payment_method_id = ?", userID, id)); err != nil {
		return err
	}
	_, err = s.Store.PaymentMethods.Delete(ctx, repository.Where("id = ? AND user_id = ?", id, userID))
	return err
}

// DropMethod forgets a card that was typed for a payment that failed, so that a card
// the bank refused is not offered again, let alone as the default one.
func (s *BillingService) DropMethod(ctx context.Context, userID, id int64) {
	if err := s.RemoveMethod(context.WithoutCancel(ctx), userID, id); err != nil {
		s.Log.Warn("the card of a failed payment stays saved", "card", id, "err", err)
	}
}

// method loads the chosen card, or the default one when id is 0.
func (s *BillingService) method(ctx context.Context, userID, id int64) (*domain.PaymentMethod, error) {
	m, err := s.Store.PaymentMethods.Maybe(ctx, repository.Where("user_id = ?", userID), repository.If(id != 0, repository.ByID(id)), repository.Order("is_default DESC, id DESC"))
	if err == nil && m == nil {
		err = domain.InvalidField("card", "Hãy thêm phương thức thanh toán")
	}
	return m, err
}

// --- Charging ----------------------------------------------------------------------------

// Tax returns the tax added on top of a price for the buyer's country.
func (s *BillingService) Tax(ctx context.Context, country string, amount int64) (int64, string, error) {
	r, err := s.Store.TaxRates.Maybe(ctx, repository.Where("country = ? AND active = ?", country, true))
	if err != nil || r == nil {
		return 0, "", err
	}
	return domain.Bps(amount, r.RateBps), r.Name, nil
}

// ChargeInput describes a purchase. Amount is before tax and after discount.
type ChargeInput struct {
	User        *domain.User
	Creator     *domain.Creator
	Kind        string
	Subtotal    int64
	Discount    int64
	MethodID    int64
	TierID      *int64
	Cadence     domain.Cadence
	ItemID      int64
	Description string
	Key         string // idempotency key

	// Paid is set when a redirect provider already collected the money. The card is
	// not used and a failure is settled by CheckoutService.
	Paid *domain.Checkout
}

// booking runs inside the transaction that records a payment.
type booking func(ctx context.Context, p *domain.Payment) error

// Charge collects a payment. The gateway is called outside any transaction; when
// the bookkeeping (payment, ledger and onSuccess) fails, the money is returned.
func (s *BillingService) Charge(ctx context.Context, in ChargeInput, onSuccess booking) (*domain.Payment, error) {
	p, err := s.draft(ctx, in)
	if err != nil {
		return nil, err
	}
	if in.Paid != nil {
		return s.bookPaid(ctx, in, p, onSuccess)
	}
	method, err := s.method(ctx, in.User.ID, in.MethodID)
	if err != nil {
		return nil, err
	}
	p.Gateway, p.MethodLabel = s.Gateway.Name(), method.Label()
	ref, err := s.Gateway.Charge(ctx, payment.Charge{Token: method.Token, Amount: p.Total, Currency: p.Currency, Description: in.Description, IdempotencyKey: in.Key})
	if d, ok := payment.IsDeclined(err); ok {
		p.Status, p.FailureReason, p.PlatformFee, p.ProcessingFee, p.CreatorNet = domain.PaymentFailed, d.Reason, 0, 0, 0
		if err := s.Store.Payments.Create(ctx, p); err != nil {
			return nil, err
		}
		return p, domain.InvalidField("card", d.Reason)
	}
	if err != nil {
		return nil, err
	}
	p.GatewayRef = ref
	if err := s.Store.Tx(ctx, func(ctx context.Context) error { return s.book(ctx, in, p, onSuccess) }); err != nil {
		if _, rerr := s.Gateway.Refund(ctx, ref, p.Total, p.Currency); rerr != nil {
			s.Log.Error("CHARGE WITHOUT RECORD: automatic refund failed", "ref", ref, "amount", p.Total, "currency", p.Currency, "err", rerr)
		}
		return nil, err
	}
	return p, nil
}

// errSettled tells that another worker already completed or refunded an order.
var errSettled = errors.New("checkout is already settled")

// bookPaid records money that a redirect provider collected. The order changes
// state in the same transaction, so it can never be booked twice.
func (s *BillingService) bookPaid(ctx context.Context, in ChargeInput, p *domain.Payment, onSuccess booking) (*domain.Payment, error) {
	co := in.Paid
	if p.Total != co.Total || p.Currency != co.Currency {
		return nil, domain.Invalid("Giá đã thay đổi trong lúc bạn thanh toán")
	}
	p.Gateway, p.GatewayRef, p.MethodLabel = co.Gateway, co.GatewayRef, s.redirectLabel(co)
	return p, s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.book(ctx, in, p, onSuccess); err != nil {
			return err
		}
		n, err := s.Store.Checkouts.Update(ctx, map[string]any{"status": domain.CheckoutCompleted, "payment_id": p.ID, "next_check_at": nil, "reason": ""}, repository.Where("id = ? AND status = ?", co.ID, domain.CheckoutPaid))
		if err == nil && n == 0 {
			err = errSettled
		}
		return err
	})
}

func (s *BillingService) redirectLabel(co *domain.Checkout) string {
	label := co.Gateway
	if g := s.Redirects.Get(co.Gateway); g != nil {
		label = g.Label()
	}
	if co.Method != "" {
		label += " · " + co.Method
	}
	return label
}

// draft prices a payment: tax for the buyer, fees and the creator's share.
func (s *BillingService) draft(ctx context.Context, in ChargeInput) (*domain.Payment, error) {
	net := in.Subtotal - in.Discount
	if net <= 0 {
		return nil, domain.Invalid("Số tiền thanh toán không hợp lệ")
	}
	tax, taxName, err := s.Tax(ctx, in.User.Country, net)
	if err != nil {
		return nil, err
	}
	plan, err := s.plan(ctx, in.Creator)
	if err != nil {
		return nil, err
	}
	fixed, err := s.platform.Convert(ctx, plan.ProcessingFixed, "USD", in.Creator.Currency)
	if err != nil {
		return nil, err
	}
	p := &domain.Payment{UserID: in.User.ID, CreatorID: in.Creator.ID, Kind: in.Kind, Cadence: in.Cadence, TierID: in.TierID, ItemID: in.ItemID, Description: in.Description,
		Currency: in.Creator.Currency, Subtotal: in.Subtotal, Discount: in.Discount, Tax: tax, TaxName: taxName, Total: net + tax,
		Invoice: "GT-" + domain.Now().In(domain.HomeZone).Format("060102") + "-" + security.Code(1, 8)}
	p.PlatformFee = domain.Bps(net, plan.FeeBps)
	p.ProcessingFee = domain.Bps(p.Total, plan.ProcessingBps) + fixed
	p.CreatorNet = max(0, net-p.PlatformFee-p.ProcessingFee)
	return p, nil
}

// book writes a successful payment, the creator's earning and what was bought.
func (s *BillingService) book(ctx context.Context, in ChargeInput, p *domain.Payment, onSuccess booking) error {
	p.Status = domain.PaymentSucceeded
	hold := time.Duration(s.platform.Int(ctx, "payout_hold_days")) * 24 * time.Hour
	if err := s.Store.Payments.Create(ctx, p); err != nil {
		return err
	}
	if err := s.Store.Ledger.Create(ctx, &domain.LedgerEntry{CreatorID: p.CreatorID, Kind: "earning", Amount: p.CreatorNet, Currency: p.Currency, PaymentID: &p.ID, Description: in.Description, AvailableAt: domain.Now().Add(hold)}); err != nil {
		return err
	}
	if err := onSuccess(ctx, p); err != nil {
		return err
	}
	return s.notify.Send(ctx, Note{UserID: p.UserID, Kind: "payment_receipt", Params: map[string]string{"amount": domain.FormatMoney(p.Total, p.Currency), "creator": in.Creator.Name}, URL: "/settings/billing/" + p.Invoice})
}

func (s *BillingService) plan(ctx context.Context, c *domain.Creator) (*domain.Plan, error) {
	if c.PlanID != nil {
		return s.Store.Plans.Get(ctx, *c.PlanID)
	}
	return s.Store.Plans.First(ctx, repository.Where("is_default = ?", true))
}

// errBusy means the same purchase is being processed right now; trying again later
// is safe.
var errBusy = domain.Invalid("Giao dịch đang được xử lý, vui lòng chờ trong giây lát")

// Lock prevents a double click from starting the same purchase twice.
func (s *BillingService) Lock(ctx context.Context, userID int64, what string) (release func(), err error) {
	key := "purchase:" + strconv.FormatInt(userID, 10) + ":" + what
	ok, err := s.Cache.SetNX(ctx, key, time.Minute)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errBusy
	}
	return func() { _ = s.Cache.Delete(context.WithoutCancel(ctx), key) }, nil
}

// --- Refunds and disputes ---------------------------------------------------------------------

// Refund returns money to a member. creatorID limits the scope for page owners; staff
// pass 0. A full refund also revokes what was bought.
//
// The amount leaves the page's balance before the provider is asked. A page whose
// money was already paid out therefore cannot refund from the platform's pocket.
func (s *BillingService) Refund(ctx context.Context, paymentID, creatorID, amount, by int64, reason string) error {
	ctx = context.WithoutCancel(ctx) // once the provider has the request, the books must follow
	p, err := s.Store.Payments.First(ctx, repository.ByID(paymentID), repository.If(creatorID != 0, repository.Where("creator_id = ?", creatorID)), repository.With("Creator"))
	if err != nil {
		return err
	}
	if amount <= 0 || amount > p.Refundable() {
		return domain.InvalidField("amount", "Số tiền hoàn tối đa là "+domain.FormatMoney(p.Refundable(), p.Currency))
	}
	r := &domain.Refund{PaymentID: p.ID, Amount: amount, Reason: reason, IssuedBy: by, Unconfirmed: true}
	err = s.Store.Tx(ctx, func(ctx context.Context) error {
		// The condition makes it impossible for concurrent refunds to overlap.
		n, err := s.Store.Payments.Update(ctx, refundedBy(amount), repository.Where("id = ? AND refunded = ? AND status IN ?", p.ID, p.Refunded, []domain.PaymentStatus{domain.PaymentSucceeded, domain.PaymentPartial}))
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrConflict
		}
		share := p.Share(p.Refunded+amount) - p.Share(p.Refunded)
		if creatorID != 0 {
			available, pending, err := s.Store.Balance(ctx, creatorID, domain.Now())
			if err != nil {
				return err
			}
			if available+pending < share {
				return domain.InvalidField("amount", "Số dư của trang không đủ để hoàn khoản này. Hãy liên hệ bộ phận hỗ trợ.")
			}
		}
		if err := s.Store.Refunds.Create(ctx, r); err != nil {
			return err
		}
		return s.debit(ctx, p, share, "refund", "Hoàn tiền "+p.Invoice)
	})
	if err != nil {
		return err
	}
	p.Refunded += amount
	return s.sendRefund(ctx, p, r)
}

// refundedBy adds an amount (negative to undo) to the refunded total of a payment.
func refundedBy(amount int64) map[string]any {
	return map[string]any{"refunded": repository.Expr("refunded + ?", amount),
		"status": repository.Expr("CASE WHEN refunded + ? >= total THEN ? WHEN refunded + ? > 0 THEN ? ELSE ? END", amount, domain.PaymentRefunded, amount, domain.PaymentPartial, domain.PaymentSucceeded)}
}

// sendRefund asks the provider to return a reserved amount. A refusal undoes the
// reservation; without an answer it stays, and staff settle it with SettleRefund.
func (s *BillingService) sendRefund(ctx context.Context, p *domain.Payment, r *domain.Refund) error {
	ref, err := s.giveBack(ctx, p, r)
	if err == nil {
		return s.refundSent(ctx, p, r, ref)
	}
	s.Log.Warn("refund refused", "payment", p.ID, "gateway", p.Gateway, "err", err)
	if errors.Is(err, payment.ErrNoAnswer) {
		return domain.Invalid("Cổng thanh toán chưa xác nhận khoản hoàn này. Số tiền đang được giữ lại và nhân viên sẽ đối soát với cổng.")
	}
	uerr := s.Store.Tx(ctx, func(ctx context.Context) error {
		if n, err := s.Store.Refunds.Delete(ctx, repository.Where("id = ? AND unconfirmed = ?", r.ID, true)); err != nil || n == 0 {
			return err // settled by somebody else meanwhile
		}
		if _, err := s.Store.Payments.Update(ctx, refundedBy(-r.Amount), repository.ByID(p.ID)); err != nil {
			return err
		}
		return s.debit(ctx, p, p.Share(p.Refunded-r.Amount)-p.Share(p.Refunded), "refund", "Huỷ hoàn tiền "+p.Invoice)
	})
	if uerr != nil {
		s.Log.Error("refund reservation was not released", "payment", p.ID, "err", uerr)
	}
	if d, ok := payment.IsDeclined(err); ok {
		return domain.InvalidField("amount", d.Reason)
	}
	return fmt.Errorf("gateway refund: %w", err)
}

// refundSent records that the provider returned the money.
func (s *BillingService) refundSent(ctx context.Context, p *domain.Payment, r *domain.Refund, ref string) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		n, err := s.Store.Refunds.Update(ctx, map[string]any{"unconfirmed": false, "gateway_ref": ref}, repository.Where("id = ? AND unconfirmed = ?", r.ID, true))
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.ErrConflict
		}
		if p.Refunded >= p.Total {
			err = s.revoke(ctx, p)
		} else if current, cerr := s.currentPeriod(ctx, p); cerr != nil {
			return cerr
		} else if current { // money that went back is no credit for an upgrade
			err = s.Store.ChangeMembership(ctx, map[string]any{"period_value": repository.Expr("max(0, period_value - ?)", r.Amount)}, repository.Where("user_id = ? AND creator_id = ?", p.UserID, p.CreatorID))
		}
		if err != nil {
			return err
		}
		return s.notify.Send(ctx, Note{UserID: p.UserID, Kind: "refund", Params: map[string]string{"amount": domain.FormatMoney(r.Amount, p.Currency), "creator": p.Creator.Name}, URL: "/settings/billing/" + p.Invoice})
	})
}

// SettleRefund finishes a refund that the provider never confirmed. Staff look it up
// at the provider first: sent records it, otherwise the request goes out again.
func (s *BillingService) SettleRefund(ctx context.Context, id int64, sent bool) error {
	ctx = context.WithoutCancel(ctx)
	release, err := s.Lock(ctx, id, "refund")
	if err != nil {
		return err
	}
	defer release()
	r, err := s.Store.Refunds.First(ctx, repository.Where("id = ? AND unconfirmed = ?", id, true))
	if err != nil {
		return err
	}
	p, err := s.Store.Payments.Get(ctx, r.PaymentID, repository.With("Creator"))
	if err != nil {
		return err
	}
	if sent {
		return s.refundSent(ctx, p, r, "")
	}
	return s.sendRefund(ctx, p, r)
}

// giveBack returns money through the provider that collected it.
func (s *BillingService) giveBack(ctx context.Context, p *domain.Payment, r *domain.Refund) (string, error) {
	if p.Gateway == s.Gateway.Name() {
		return s.Gateway.Refund(ctx, p.GatewayRef, r.Amount, p.Currency)
	}
	g := s.Redirects.Get(p.Gateway)
	if g == nil {
		return "", &payment.DeclinedError{Reason: "Cổng thanh toán của giao dịch này đang tắt nên không thể hoàn tiền tự động."}
	}
	co, err := s.Store.Checkouts.First(ctx, repository.Where("payment_id = ?", p.ID))
	if err != nil {
		return "", err
	}
	earlier, err := s.Store.Refunds.List(ctx, repository.Where("payment_id = ? AND id < ?", p.ID, r.ID))
	if err != nil {
		return "", err
	}
	before := int64(0)
	for _, e := range earlier {
		before += e.Amount
	}
	// The dong amount follows the running total, so partial refunds never add up to
	// more or less than what was collected.
	dong := co.Collected(before+r.Amount) - co.Collected(before)
	return g.Refund(ctx, payment.Refund{Order: providerOrder(s.Config.BaseURL, co), Reference: co.GatewayRef, Amount: dong, Reason: "Hoan tien " + co.Ref})
}

// providerOrder is how an order is presented to the provider.
func providerOrder(base string, co *domain.Checkout) payment.Order {
	return payment.Order{Ref: co.Ref, Amount: co.Amount, Description: "Gotreon " + co.Ref, CreatedAt: co.CreatedAt, ExpireAt: co.ExpiresAt,
		ReturnURL: base + "/pay/" + co.Gateway + "/return", NotifyURL: base + "/pay/" + co.Gateway + "/ipn"}
}

// debit takes a share of a payment out of the balance of the page.
func (s *BillingService) debit(ctx context.Context, p *domain.Payment, share int64, kind, desc string) error {
	return s.Store.Ledger.Create(ctx, &domain.LedgerEntry{CreatorID: p.CreatorID, Kind: kind, Amount: -share, Currency: p.Currency, PaymentID: &p.ID, Description: desc, AvailableAt: domain.Now()})
}

// revoke removes the access granted by a fully refunded payment.
func (s *BillingService) revoke(ctx context.Context, p *domain.Payment) error {
	switch p.Kind {
	case domain.PayProduct, domain.PayPost:
		_, err := s.Store.Purchases.Update(ctx, map[string]any{"active": false}, repository.Where("payment_id = ?", p.ID))
		return err
	case domain.PayGift:
		g, err := s.Store.Gifts.Maybe(ctx, repository.Where("payment_id = ? AND status IN ?", p.ID, []string{"active", "redeemed"}))
		if err != nil || g == nil {
			return err
		}
		if _, err := s.Store.Gifts.Update(ctx, map[string]any{"status": "refunded"}, repository.ByID(g.ID)); err != nil {
			return err
		}
		return s.members.takeBack(ctx, g, p.Total-p.Tax)
	}
	if current, err := s.currentPeriod(ctx, p); err != nil || !current {
		return err // refunding an old period does not end the current one
	}
	return s.members.endPaid(ctx, p.UserID, p.CreatorID, domain.EventRefunded)
}

// currentPeriod reports whether a payment is the latest one for a membership.
func (s *BillingService) currentPeriod(ctx context.Context, p *domain.Payment) (bool, error) {
	last, err := s.Store.Payments.Maybe(ctx, repository.Where("user_id = ? AND creator_id = ? AND kind IN ? AND status <> ?", p.UserID, p.CreatorID, []string{domain.PayMembership, domain.PayRenewal, domain.PayUpgrade}, domain.PaymentFailed), repository.Order("id DESC"))
	return last != nil && last.ID == p.ID, err
}

// OpenDispute registers a chargeback reported by the bank.
func (s *BillingService) OpenDispute(ctx context.Context, paymentID int64, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return domain.InvalidField("reason", "Hãy nhập lý do")
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		n, err := s.Store.Payments.Update(ctx, map[string]any{"status": domain.PaymentDisputed}, repository.Where("id = ? AND status = ?", paymentID, domain.PaymentSucceeded))
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.Invalid("Chỉ có thể mở khiếu nại cho giao dịch thành công chưa hoàn tiền")
		}
		return s.Store.Disputes.Create(ctx, &domain.Dispute{PaymentID: paymentID, Reason: reason, Status: "open"})
	})
}

// ResolveDispute closes a chargeback; a lost one is taken from the balance.
func (s *BillingService) ResolveDispute(ctx context.Context, id int64, won bool, evidence string) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		d, err := s.Store.Disputes.Get(ctx, id, repository.With("Payment"))
		if err != nil {
			return err
		}
		if d.Status != "open" {
			return domain.ErrConflict
		}
		status, pay := "won", map[string]any{"status": domain.PaymentSucceeded}
		if !won {
			status, pay = "lost", map[string]any{"status": domain.PaymentRefunded, "refunded": d.Payment.Total}
			if err := s.debit(ctx, d.Payment, d.Payment.CreatorNet, "dispute", "Thua khiếu nại "+d.Payment.Invoice); err != nil {
				return err
			}
			if err := s.revoke(ctx, d.Payment); err != nil {
				return err
			}
		}
		if _, err := s.Store.Payments.Update(ctx, pay, repository.ByID(d.PaymentID)); err != nil {
			return err
		}
		_, err = s.Store.Disputes.Update(ctx, map[string]any{"status": status, "evidence": evidence, "resolved_at": domain.Now()}, repository.ByID(id))
		return err
	})
}

// History lists the payments of a user. The year, 0 for all, is one in the zone.
func (s *BillingService) History(ctx context.Context, userID int64, year int, zone *time.Location, page int) (domain.Page[domain.Payment], error) {
	first := func(year int) time.Time { return time.Date(year, 1, 1, 0, 0, 0, 0, zone).UTC() }
	return s.Store.Payments.Page(ctx, page, 20, []repository.Scope{repository.Where("user_id = ?", userID),
		repository.If(year > 0, repository.Where("created_at >= ? AND created_at < ?", first(year), first(year+1)))}, repository.With("Creator", "Tier"), repository.Order("id DESC"))
}

// Receipt loads one invoice of a user.
func (s *BillingService) Receipt(ctx context.Context, userID int64, invoice string) (*domain.Payment, []domain.Refund, error) {
	p, err := s.Store.Payments.First(ctx, repository.Where("invoice = ?", invoice), repository.If(userID != 0, repository.Where("user_id = ?", userID)), repository.With("Creator", "Tier", "User"))
	if err != nil {
		return nil, nil, err
	}
	refunds, err := s.Store.Refunds.List(ctx, repository.Where("payment_id = ?", p.ID))
	return p, refunds, err
}
