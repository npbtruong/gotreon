package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/payment"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
)

// CheckoutService sells through providers where the buyer pays on another site.
//
// Start stores the purchase and opens the payment page. The result arrives up to
// three times: with the buyer's browser, with the provider's notification and when
// Sweep asks for it. Whichever comes first books the purchase, exactly once. When
// the purchase is no longer possible, the money goes back.
type CheckoutService struct {
	Deps
	billing  *BillingService
	members  *MembershipService
	shop     *ShopService
	notify   *NotifyService
	platform *PlatformService
}

// Purchase is what the buyer wants. Exactly one field is set.
type Purchase struct {
	Subscribe *SubscribeInput `json:"subscribe,omitempty"`
	Gift      *GiftInput      `json:"gift,omitempty"`
	Item      *ItemInput      `json:"item,omitempty"`
	Renew     int64           `json:"renew,omitempty"` // membership id
}

type StartInput struct {
	Gateway  string
	Purchase Purchase
	IP       string
	Locale   string
	RetryURL string // where the buyer can choose another way to pay
}

// offer is a purchase priced for this moment.
type offer struct {
	Creator     *domain.Creator
	Kind        string
	Description string
	Total       int64
}

const (
	checkoutGrace    = 10 * time.Minute // late notifications after the page closed
	checkoutAttempts = 8                // tries to book or refund before a person is asked
	checkoutOpen     = 10               // unpaid orders one buyer may have at a time
)

// price checks that the purchase is possible and computes the total.
func (s *CheckoutService) price(ctx context.Context, u *domain.User, p *Purchase, at time.Time) (*offer, error) {
	tierPage := func(id int64) (*domain.Creator, error) {
		t, err := s.Store.Tiers.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		return s.Store.Creators.Get(ctx, t.CreatorID, repository.With("User"))
	}
	switch {
	case p.Subscribe != nil:
		c, err := tierPage(p.Subscribe.TierID)
		if err != nil {
			return nil, err
		}
		p.Subscribe.At = at
		q, _, err := s.members.Quote(ctx, u, c, *p.Subscribe)
		if err != nil {
			return nil, err
		}
		if err := s.members.checkAddress(ctx, u, q.Tier, p.Subscribe.AddressID); err != nil {
			return nil, err
		}
		kind := domain.PayMembership
		if q.Upgrade {
			kind = domain.PayUpgrade
		}
		return &offer{c, kind, c.Name + " – " + q.Tier.Name, q.Total}, nil
	case p.Gift != nil:
		c, err := tierPage(p.Gift.TierID)
		if err != nil {
			return nil, err
		}
		if !c.IsPublished() || !c.AllowGifts {
			return nil, domain.Invalid("Trang này không nhận quà tặng thành viên")
		}
		q, err := s.members.GiftQuote(ctx, u, c, p.Gift.TierID, p.Gift.Months)
		if err != nil {
			return nil, err
		}
		if _, err := s.members.newGift(u, c, q.Tier, *p.Gift); err != nil { // checks the address of the recipient
			return nil, err
		}
		return &offer{c, domain.PayGift, c.Name + " – " + q.Tier.Name, q.Total}, nil
	case p.Item != nil:
		it, err := s.shop.Quote(ctx, u, p.Item.Type, p.Item.ID, p.Item.Code)
		if err != nil {
			return nil, err
		}
		if it.Owned {
			return nil, domain.Invalid("Bạn đã sở hữu nội dung này")
		}
		kind := domain.PayProduct
		if p.Item.Type == domain.ItemPost {
			kind = domain.PayPost
		}
		return &offer{it.Creator, kind, it.Title, it.Total}, nil
	case p.Renew != 0:
		r, err := s.members.Renewal(ctx, u, p.Renew)
		if err != nil {
			return nil, err
		}
		return &offer{r.Membership.Creator, domain.PayRenewal, r.Membership.Creator.Name + " – " + tierName(r.Membership), r.Total}, nil
	}
	return nil, domain.ErrNotFound
}

// Dong converts a price into what the redirect providers collect for it.
func (s *CheckoutService) Dong(ctx context.Context, total int64, currency string) (int64, error) {
	return s.platform.Convert(ctx, total, currency, domain.ChargeCurrency)
}

// Start opens a payment. The result is either pending with a PayURL, or already
// completed with a ResultURL when nothing is due today.
func (s *CheckoutService) Start(ctx context.Context, u *domain.User, in StartInput) (*domain.Checkout, error) {
	g := s.Redirects.Get(in.Gateway)
	if g == nil {
		return nil, domain.InvalidField("method", "Cách thanh toán này hiện không khả dụng")
	}
	if in.Purchase.Subscribe != nil {
		in.Purchase.Subscribe.Via, in.Purchase.Subscribe.MethodID = g.Name(), 0
	}
	at := domain.Now().Truncate(time.Second) // the providers' clocks have no fractions
	o, err := s.price(ctx, u, &in.Purchase, at)
	if err != nil {
		return nil, err
	}
	co := &domain.Checkout{Ref: "GT" + at.Format("060102") + security.Code(1, 12), Gateway: g.Name(), UserID: u.ID, CreatorID: o.Creator.ID, Kind: o.Kind, Description: o.Description, Total: o.Total, Currency: o.Creator.Currency,
		Status: domain.CheckoutPending, RetryURL: in.RetryURL, Live: g.Live(), ExpiresAt: at.Add(g.Window()), NextCheckAt: domain.Ptr(at.Add(2 * time.Minute))}
	co.CreatedAt = at
	if o.Total == 0 && in.Purchase.Subscribe == nil {
		return nil, domain.Invalid("Số tiền thanh toán không hợp lệ")
	}
	if o.Total == 0 { // a trial, a downgrade or an upgrade covered by the current period
		co.Status = domain.CheckoutCompleted
		co.ResultURL, err = s.fulfil(ctx, u, o.Creator, in.Purchase, nil)
		return co, err
	}
	if co.Amount, err = s.Dong(ctx, o.Total, co.Currency); err != nil {
		return nil, err
	}
	if least, most := g.Limits(); co.Amount < least || co.Amount > most {
		return nil, domain.InvalidField("method", "Số tiền nằm ngoài giới hạn của cổng này. Hãy chọn cách thanh toán khác.")
	}
	// Every open order is asked about again and again, so one buyer cannot have many.
	if n, err := s.Store.Checkouts.Count(ctx, repository.Where("user_id = ? AND status = ? AND expires_at > ?", u.ID, domain.CheckoutPending, at)); err != nil {
		return nil, err
	} else if n >= checkoutOpen {
		return nil, domain.InvalidField("method", "Bạn có quá nhiều đơn đang chờ thanh toán. Hãy hoàn tất hoặc huỷ bớt rồi thử lại.")
	}
	raw, err := json.Marshal(in.Purchase)
	if err != nil {
		return nil, err
	}
	co.Purchase = string(raw)
	if err := s.Store.Checkouts.Create(ctx, co); err != nil {
		return nil, err
	}
	order := providerOrder(s.Config.BaseURL, co)
	order.IP, order.Locale = in.IP, in.Locale
	page, err := g.Create(ctx, order)
	if err != nil {
		s.Log.Error("open payment page", "gateway", g.Name(), "ref", co.Ref, "err", err)
		if _, uerr := s.Store.Checkouts.Update(ctx, map[string]any{"status": domain.CheckoutFailed, "reason": gatewayDown, "next_check_at": nil}, repository.ByID(co.ID)); uerr != nil {
			return nil, uerr
		}
		return nil, domain.InvalidField("method", gatewayDown)
	}
	co.PayURL = page
	_, err = s.Store.Checkouts.Update(ctx, map[string]any{"pay_url": page}, repository.ByID(co.ID))
	return co, err
}

const gatewayDown = "Cổng thanh toán không phản hồi. Bạn chưa bị trừ tiền, hãy thử lại hoặc chọn cách khác."

// fulfil runs the purchase and returns the page that shows it. paid is nil when
// nothing had to be paid.
func (s *CheckoutService) fulfil(ctx context.Context, u *domain.User, c *domain.Creator, p Purchase, paid *domain.Checkout) (string, error) {
	switch {
	case p.Subscribe != nil:
		in := *p.Subscribe
		in.Paid = paid
		if paid != nil {
			in.At = paid.CreatedAt
		}
		m, _, err := s.members.Subscribe(ctx, u, c, in)
		if err != nil {
			return "", err
		}
		return "/checkout/done/" + strconv.FormatInt(m.ID, 10), nil
	case p.Gift != nil:
		in := *p.Gift
		in.Paid = paid
		g, err := s.members.BuyGift(ctx, u, c, in)
		if err != nil {
			return "", err
		}
		return "/gifts/sent/" + g.Code, nil
	case p.Item != nil:
		in := *p.Item
		in.Paid = paid
		it, err := s.shop.Buy(ctx, u, in)
		if err != nil {
			return "", err
		}
		return it.URL, nil
	case p.Renew != 0:
		return "/settings/memberships/" + strconv.FormatInt(p.Renew, 10), s.members.RenewPaid(ctx, u, p.Renew, paid)
	}
	return "", domain.ErrNotFound
}

// --- Results -------------------------------------------------------------------------

// Notified handles the server-to-server message of a provider and returns the
// reply. Everything in the message is worthless until its signature is checked.
func (s *CheckoutService) Notified(ctx context.Context, gateway string, r *http.Request) (status int, body any) {
	g := s.Redirects.Get(gateway)
	if g == nil {
		return http.StatusNotFound, nil
	}
	ctx = context.WithoutCancel(ctx) // finish even when the caller hangs up
	res, err := g.Notify(r)
	if err == nil {
		_, err = s.settle(ctx, g, res)
	}
	if err != nil && !errors.Is(err, payment.ErrSettled) {
		s.Log.Warn("payment notification refused", "gateway", gateway, "ref", res.Ref, "code", res.Code, "err", err)
	}
	return g.Answer(err)
}

// Returned handles the buyer coming back from the payment page.
func (s *CheckoutService) Returned(ctx context.Context, gateway string, q url.Values) (*domain.Checkout, error) {
	g := s.Redirects.Get(gateway)
	if g == nil {
		return nil, domain.ErrNotFound
	}
	ctx = context.WithoutCancel(ctx)
	res, err := g.Return(q)
	if err != nil {
		s.Log.Warn("payment return refused", "gateway", gateway, "err", err)
		return nil, domain.Invalid("Không xác minh được kết quả thanh toán. Nếu bạn đã trả tiền, đơn sẽ tự cập nhật trong vài phút.")
	}
	co, err := s.byRef(ctx, g, res.Ref)
	if err != nil {
		return nil, domain.ErrNotFound
	}
	if co.PaidAt != nil {
		return co, nil // the address was opened again; the result is known
	}
	if res.State == payment.Paid {
		// A browser can be closed or replayed, so success is confirmed with the provider.
		answer, qerr := g.Query(ctx, providerOrder(s.Config.BaseURL, co))
		switch {
		case qerr == nil:
			res = answer
		case g.Live():
			s.Log.Warn("payment return not confirmed yet", "ref", co.Ref, "err", qerr)
			return co, nil // the notification or Sweep will bring the result
		default: // test accounts may lack the query API; the return is signed as well
			s.Log.Warn("test payment taken from the signed return", "ref", co.Ref, "err", qerr)
		}
	}
	co, err = s.settle(ctx, g, res)
	if errors.Is(err, payment.ErrSettled) || errors.Is(err, payment.ErrAmount) {
		err = nil // the page of the order explains the state
	}
	return co, err
}

func (s *CheckoutService) byRef(ctx context.Context, g payment.Redirector, ref string) (*domain.Checkout, error) {
	co, err := s.Store.Checkouts.Maybe(ctx, repository.Where("ref = ? AND gateway = ?", ref, g.Name()))
	if err == nil && co == nil {
		err = payment.ErrUnknownOrder
	}
	return co, err
}

// settle applies a verified result to its order.
func (s *CheckoutService) settle(ctx context.Context, g payment.Redirector, r payment.Result) (*domain.Checkout, error) {
	co, err := s.byRef(ctx, g, r.Ref)
	if err != nil {
		return nil, err
	}
	// A late payment may follow a failed attempt, an expired order or a review that
	// was opened before any money was seen.
	open := repository.Where("id = ? AND paid_at IS NULL AND status IN ?", co.ID, []domain.CheckoutStatus{domain.CheckoutPending, domain.CheckoutFailed, domain.CheckoutExpired, domain.CheckoutReview})
	set := map[string]any{"code": r.Code, "reason": r.Reason}
	if r.Method != "" {
		set["method"] = domain.Truncate(r.Method, 40)
	}
	var n int64
	switch {
	case r.State == payment.Paid && r.Amount != co.Amount:
		s.Log.Error("PAYMENT AMOUNT MISMATCH", "ref", co.Ref, "expected", co.Amount, "received", r.Amount)
		set["status"], set["gateway_ref"], set["next_check_at"], set["reason"] = domain.CheckoutReview, r.Reference, nil, "Số tiền nhận được khác với số tiền của đơn"
		if _, err := s.Store.Checkouts.Update(ctx, set, open); err != nil {
			return nil, err
		}
		co, err := s.byRef(ctx, g, r.Ref)
		if err != nil {
			return nil, err
		}
		return co, payment.ErrAmount
	case r.State == payment.Paid:
		now := domain.Now()
		set["status"], set["gateway_ref"], set["paid_at"], set["next_check_at"], set["attempts"] = domain.CheckoutPaid, r.Reference, now, now.Add(time.Minute), 0
		n, err = s.Store.Checkouts.Update(ctx, set, open)
	case r.State == payment.Failed:
		set["status"], set["next_check_at"] = domain.CheckoutFailed, nil
		n, err = s.Store.Checkouts.Update(ctx, set, repository.Where("id = ? AND status = ?", co.ID, domain.CheckoutPending))
	default:
		n, err = s.Store.Checkouts.Update(ctx, set, repository.Where("id = ? AND status = ?", co.ID, domain.CheckoutPending))
	}
	if err != nil {
		return nil, err
	}
	if n == 1 && r.State == payment.Paid {
		// The money is recorded: from here on the provider gets a success answer and
		// Sweep repeats whatever fails.
		if err := s.complete(ctx, co.ID); err != nil {
			s.Log.Error("complete order", "ref", co.Ref, "err", err)
		}
	}
	if co, err = s.byRef(ctx, g, r.Ref); err == nil && n == 0 {
		err = payment.ErrSettled
	}
	return co, err
}

// complete books a paid order, or decides to return the money.
func (s *CheckoutService) complete(ctx context.Context, id int64) error {
	co, err := s.Store.Checkouts.Get(ctx, id)
	if err != nil || co.Status != domain.CheckoutPaid {
		return err
	}
	result, err := s.bookOrder(ctx, co)
	if err == nil {
		_, err = s.Store.Checkouts.Update(ctx, map[string]any{"result_url": result}, repository.ByID(co.ID))
		return err
	}
	if errors.Is(err, errSettled) {
		return nil // another worker was faster
	}
	paid := repository.Where("id = ? AND status = ?", co.ID, domain.CheckoutPaid)
	var refusal *domain.ValidationError
	refused := errors.As(err, &refusal) && !errors.Is(err, errBusy)
	if !refused && !errors.Is(err, domain.ErrNotFound) && !errors.Is(err, domain.ErrForbidden) && co.Attempts+1 < checkoutAttempts {
		// A technical problem: keep the money and try again soon.
		_, uerr := s.Store.Checkouts.Update(ctx, map[string]any{"attempts": co.Attempts + 1, "next_check_at": domain.Now().Add(time.Duration(co.Attempts+1) * time.Minute)}, paid)
		if errors.Is(err, errBusy) {
			err = nil
		}
		return errors.Join(err, uerr)
	}
	reason := "Không thể hoàn tất đơn hàng"
	if refused {
		reason = refusal.Message
	}
	s.Log.Warn("paid order cannot be completed, refunding", "ref", co.Ref, "err", err)
	n, err := s.Store.Checkouts.Update(ctx, map[string]any{"status": domain.CheckoutRefundDue, "reason": reason, "attempts": 0, "next_check_at": domain.Now()}, paid)
	if err != nil || n == 0 {
		return err
	}
	return s.refund(ctx, co.ID)
}

func (s *CheckoutService) bookOrder(ctx context.Context, co *domain.Checkout) (string, error) {
	u, err := s.Store.Users.Get(ctx, co.UserID)
	if err != nil {
		return "", err
	}
	c, err := s.Store.Creators.Get(ctx, co.CreatorID, repository.With("User"))
	if err != nil {
		return "", err
	}
	var p Purchase
	if err := json.Unmarshal([]byte(co.Purchase), &p); err != nil {
		return "", fmt.Errorf("purchase of %s: %w", co.Ref, err)
	}
	return s.fulfil(ctx, u, c, p, co)
}

// refund returns the whole amount of an order that could not be completed.
func (s *CheckoutService) refund(ctx context.Context, id int64) error {
	release, err := s.billing.Lock(ctx, id, "checkout-refund")
	if err != nil {
		return nil // being refunded right now
	}
	defer release()
	co, err := s.Store.Checkouts.Get(ctx, id, repository.With("Creator"))
	if err != nil || co.Status != domain.CheckoutRefundDue {
		return err
	}
	g := s.Redirects.Get(co.Gateway)
	if g == nil {
		return s.review(ctx, co, "Cổng thanh toán của giao dịch này đang tắt nên không thể hoàn tiền tự động.", "")
	}
	ref, err := g.Refund(ctx, payment.Refund{Order: providerOrder(s.Config.BaseURL, co), Reference: co.GatewayRef, Amount: co.Amount, Reason: "Hoan tien " + co.Ref})
	if d, ok := payment.IsDeclined(err); ok {
		s.Log.Error("REFUND REFUSED", "ref", co.Ref, "amount", co.Amount, "code", d.Code, "detail", d.Detail)
		return s.review(ctx, co, d.Reason, d.Code)
	}
	if err != nil {
		// Asking again is safe: the provider never returns more than the full amount.
		s.Log.Error("refund order", "ref", co.Ref, "attempt", co.Attempts+1, "err", err)
		if co.Attempts+1 >= checkoutAttempts {
			return s.review(ctx, co, "Cổng thanh toán không trả lời yêu cầu hoàn tiền", "")
		}
		_, err := s.Store.Checkouts.Update(ctx, map[string]any{"attempts": co.Attempts + 1, "next_check_at": domain.Now().Add(time.Duration(co.Attempts+1) * 2 * time.Minute)}, repository.ByID(co.ID))
		return err
	}
	s.Log.Info("order refunded", "ref", co.Ref, "amount", co.Amount, "reference", ref)
	return s.refunded(ctx, co)
}

func (s *CheckoutService) refunded(ctx context.Context, co *domain.Checkout) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if _, err := s.Store.Checkouts.Update(ctx, map[string]any{"status": domain.CheckoutRefunded, "next_check_at": nil}, repository.ByID(co.ID)); err != nil {
			return err
		}
		return s.notify.Send(ctx, Note{UserID: co.UserID, Kind: "refund", Params: map[string]string{"amount": domain.FormatMoney(co.Amount, domain.ChargeCurrency), "creator": co.Creator.Name}, URL: "/orders/" + co.Ref})
	})
}

func (s *CheckoutService) review(ctx context.Context, co *domain.Checkout, reason, code string) error {
	set := map[string]any{"status": domain.CheckoutReview, "reason": reason, "next_check_at": nil}
	if code != "" {
		set["code"] = code
	}
	_, err := s.Store.Checkouts.Update(ctx, set, repository.ByID(co.ID))
	return err
}

// --- Background work and staff ---------------------------------------------------------------

// Sweep asks for missing results and repeats unfinished work. It is the safety net
// for buyers who close the browser and for notifications that never arrive.
func (s *CheckoutService) Sweep(ctx context.Context) (int, error) {
	rows, err := s.Store.Checkouts.List(ctx, repository.Where("status IN ? AND next_check_at <= ?", []domain.CheckoutStatus{domain.CheckoutPending, domain.CheckoutPaid, domain.CheckoutRefundDue}, domain.Now()), repository.Order("status = 'pending', next_check_at"), repository.Limit(50)) // money first, then questions
	if err != nil {
		return 0, err
	}
	for i := range rows {
		co := &rows[i]
		switch co.Status {
		case domain.CheckoutPaid:
			err = s.complete(ctx, co.ID)
		case domain.CheckoutRefundDue:
			err = s.refund(ctx, co.ID)
		default:
			_, err = s.check(ctx, co)
		}
		if err != nil {
			s.Log.Error("sweep order", "ref", co.Ref, "status", co.Status, "err", err)
		}
	}
	return len(rows), nil
}

// check asks the provider what became of an order.
func (s *CheckoutService) check(ctx context.Context, co *domain.Checkout) (*domain.Checkout, error) {
	g := s.Redirects.Get(co.Gateway)
	if g == nil {
		return co, s.review(ctx, co, "Cổng thanh toán của đơn này đang tắt", "")
	}
	res, err := g.Query(ctx, providerOrder(s.Config.BaseURL, co))
	if err == nil && res.State != payment.Waiting {
		next, err := s.settle(ctx, g, res)
		if errors.Is(err, payment.ErrSettled) || errors.Is(err, payment.ErrAmount) {
			err = nil
		}
		return next, err
	}
	now, pending := domain.Now(), repository.Where("id = ? AND status = ?", co.ID, domain.CheckoutPending)
	set := map[string]any{"next_check_at": now.Add(min(15*time.Minute, max(time.Minute, now.Sub(co.CreatedAt)/2)))}
	if late := now.Sub(co.ExpiresAt); late > checkoutGrace {
		switch {
		case err == nil && res.Reason != "": // the provider holds the money: only a person can tell
			set["status"], set["reason"], set["code"], set["next_check_at"] = domain.CheckoutReview, res.Reason, res.Code, nil
		case err == nil, errors.Is(err, payment.ErrUnknownOrder):
			set["status"], set["reason"], set["next_check_at"] = domain.CheckoutExpired, "Đã hết thời gian chờ thanh toán", nil
		case late > 24*time.Hour: // the provider has not answered for a day
			set["status"], set["reason"], set["next_check_at"] = domain.CheckoutReview, "Không hỏi được kết quả từ cổng thanh toán", nil
		}
	}
	if _, uerr := s.Store.Checkouts.Update(ctx, set, pending); uerr != nil {
		return nil, uerr
	}
	if errors.Is(err, payment.ErrUnknownOrder) {
		err = nil // the buyer has not chosen a bank yet
	}
	next, gerr := s.Store.Checkouts.Get(ctx, co.ID)
	return next, errors.Join(err, gerr)
}

// Recheck lets staff ask the provider again, whatever the state of the order.
func (s *CheckoutService) Recheck(ctx context.Context, id int64) (*domain.Checkout, error) {
	co, err := s.Store.Checkouts.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	switch {
	case co.Status == domain.CheckoutPaid:
		err = s.complete(ctx, id)
	case co.Status == domain.CheckoutRefundDue:
		err = s.refund(ctx, id)
	case co.PaidAt != nil:
		return nil, domain.Invalid("Đơn này đã có kết quả cuối cùng")
	default:
		if co, err = s.check(ctx, co); errors.Is(err, payment.ErrNoAnswer) {
			s.Log.Warn("recheck order", "id", id, "err", err)
			return nil, domain.Invalid("Cổng thanh toán không trả lời. Hãy thử lại sau ít phút.")
		}
		return co, err
	}
	if err != nil {
		return nil, err
	}
	return s.Store.Checkouts.Get(ctx, id)
}

// RetryRefund sends the money of an order under review back again.
func (s *CheckoutService) RetryRefund(ctx context.Context, id int64) (*domain.Checkout, error) {
	n, err := s.Store.Checkouts.Update(ctx, map[string]any{"status": domain.CheckoutRefundDue, "attempts": 0, "next_check_at": domain.Now()}, repository.Where("id = ? AND status = ? AND paid_at IS NOT NULL AND payment_id IS NULL", id, domain.CheckoutReview))
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, domain.Invalid("Chỉ hoàn được đơn đã nhận tiền và đang cần đối soát")
	}
	if err := s.refund(ctx, id); err != nil {
		return nil, err
	}
	return s.Store.Checkouts.Get(ctx, id)
}

// Resolve closes an order that staff settled outside Gotreon.
func (s *CheckoutService) Resolve(ctx context.Context, id int64, refunded bool, note string) error {
	if note = domain.Truncate(note, 300); note == "" {
		return domain.InvalidField("note", "Hãy ghi lại cách bạn đã xử lý")
	}
	co, err := s.Store.Checkouts.Get(ctx, id, repository.With("Creator"))
	if err != nil {
		return err
	}
	if co.Status != domain.CheckoutReview {
		return domain.ErrConflict
	}
	if _, err := s.Store.Checkouts.Update(ctx, map[string]any{"reason": note}, repository.ByID(id)); err != nil {
		return err
	}
	if refunded {
		return s.refunded(ctx, co)
	}
	_, err = s.Store.Checkouts.Update(ctx, map[string]any{"status": domain.CheckoutFailed}, repository.ByID(id))
	return err
}

// Guard refuses live keys on a database with test payments: test money would become
// earnings that creators can withdraw.
func (s *CheckoutService) Guard(ctx context.Context) error {
	if !s.Redirects.Live() {
		return nil
	}
	cards, err := s.Store.Payments.Exists(ctx, repository.Where("gateway = ? AND status <> ?", "sandbox", domain.PaymentFailed))
	if err != nil {
		return err
	}
	orders, err := s.Store.Checkouts.Exists(ctx, repository.Where("live = ? AND paid_at IS NOT NULL", false))
	if err == nil && (cards || orders) {
		err = errors.New("the database holds payments made in test mode; start live payments with a new database (DATABASE_PATH)")
	}
	return err
}

// Mine loads an order of a buyer.
func (s *CheckoutService) Mine(ctx context.Context, userID int64, ref string) (*domain.Checkout, error) {
	return s.Store.Checkouts.First(ctx, repository.Where("ref = ? AND user_id = ?", ref, userID), repository.With("Creator"))
}

// Unfinished lists the orders of a buyer that need attention or were returned.
func (s *CheckoutService) Unfinished(ctx context.Context, userID int64) ([]domain.Checkout, error) {
	return s.Store.Checkouts.List(ctx, repository.Where("user_id = ? AND created_at > ? AND status IN ?", userID, domain.Now().AddDate(0, 0, -30),
		[]domain.CheckoutStatus{domain.CheckoutPending, domain.CheckoutPaid, domain.CheckoutRefundDue, domain.CheckoutRefunded, domain.CheckoutReview}), repository.With("Creator"), repository.Order("id DESC"), repository.Limit(10))
}
