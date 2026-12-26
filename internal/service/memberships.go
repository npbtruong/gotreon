package service

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
)

// MembershipService runs the membership life cycle:
//
//	free ──subscribe──▶ trialing ─▶ active ──fail──▶ past_due ──▶ free (ended)
//	                       ▲          │ ▲               │
//	                       └──────────┘ └───recovered───┘
type MembershipService struct {
	Deps
	billing  *BillingService
	promos   *PromotionService
	notify   *NotifyService
	dev      *DeveloperService
	platform *PlatformService
}

// Find returns the membership of a user on a page, or nil.
func (s *MembershipService) Find(ctx context.Context, userID, creatorID int64) (*domain.Membership, error) {
	if userID == 0 {
		return nil, nil
	}
	return s.Store.Memberships.Maybe(ctx, repository.Where("user_id = ? AND creator_id = ?", userID, creatorID), repository.With("Tier", "Creator"))
}

// Mine lists the live memberships of a user.
func (s *MembershipService) Mine(ctx context.Context, userID int64) ([]domain.Membership, error) {
	return s.Store.Memberships.List(ctx, repository.Where("user_id = ? AND status <> ?", userID, domain.MemberEnded), repository.With("Creator", "Tier"), repository.Order("kind = 'free', joined_at DESC"))
}

func (s *MembershipService) event(ctx context.Context, m *domain.Membership, kind string, from *int64, amount int64, note string) error {
	if err := s.Store.MemberEvents.Create(ctx, &domain.MembershipEvent{MembershipID: m.ID, CreatorID: m.CreatorID, UserID: m.UserID, Kind: kind, TierID: m.TierID, FromTierID: from, AmountMinor: amount, Note: note}); err != nil {
		return err
	}
	if err := s.Store.RefreshMemberCounts(ctx, m.CreatorID); err != nil {
		return err
	}
	hook := domain.HookMemberUpdate
	switch kind {
	case domain.EventJoinedFree, domain.EventJoinedPaid, domain.EventTrial:
		hook = domain.HookMemberCreate
	case domain.EventEnded:
		hook = domain.HookMemberDelete
	}
	u, err := s.Store.Users.Get(ctx, m.UserID)
	if err != nil {
		return err
	}
	data := map[string]any{"membership_id": m.ID, "user_id": m.UserID, "member": u.DisplayName, "change": kind, "kind": m.Kind, "status": m.Status, "price_minor": m.PriceMinor, "currency": m.Currency, "cadence": m.Cadence}
	if m.Tier != nil {
		data["tier"] = m.Tier.Name
	}
	return s.dev.Dispatch(ctx, m.CreatorID, hook, data)
}

// guard checks that a user may join a page at all.
func (s *MembershipService) guard(ctx context.Context, u *domain.User, c *domain.Creator) (*domain.Membership, error) {
	if !c.IsPublished() {
		return nil, domain.Invalid("Trang này hiện không nhận thành viên")
	}
	if c.UserID == u.ID {
		return nil, domain.Invalid("Bạn không thể tham gia trang của chính mình")
	}
	m, err := s.Find(ctx, u.ID, c.ID)
	if err != nil {
		return nil, err
	}
	if m != nil && m.IsBlocked {
		return nil, domain.ErrForbidden
	}
	blocked, err := s.Store.UserBlocks.Exists(ctx, repository.Where("blocker_id = ? AND blocked_id = ?", c.UserID, u.ID))
	if err != nil {
		return nil, err
	}
	if blocked {
		return nil, domain.ErrForbidden
	}
	return m, nil
}

// JoinFree follows a page as a free member.
func (s *MembershipService) JoinFree(ctx context.Context, u *domain.User, c *domain.Creator) (*domain.Membership, error) {
	m, err := s.guard(ctx, u, c)
	if err != nil || m.Live() {
		return m, err
	}
	return m, s.Store.Tx(ctx, func(ctx context.Context) error {
		if m == nil {
			m = domain.NewMembership(u.ID, c.ID)
			if err := s.Store.Memberships.Create(ctx, m); err != nil {
				return err
			}
		} else {
			m.Reset()
			m.JoinedAt, m.EndedAt = domain.Now(), nil
			if err := s.Store.SaveMembership(ctx, m); err != nil {
				return err
			}
		}
		if err := s.event(ctx, m, domain.EventJoinedFree, nil, 0, ""); err != nil {
			return err
		}
		return s.notify.Send(ctx, Note{UserID: c.UserID, ActorID: u.ID, Kind: "new_member", Params: map[string]string{"actor": u.DisplayName, "title": c.Name}, URL: "/studio/audience", NoEmail: true})
	})
}

// Leave ends a free membership.
func (s *MembershipService) Leave(ctx context.Context, userID, creatorID int64) error {
	m, err := s.Find(ctx, userID, creatorID)
	if err != nil || m == nil {
		return err
	}
	if m.Kind != domain.KindFree {
		return domain.Invalid("Hãy huỷ gói trả phí trước khi rời trang")
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		m.Status, m.EndedAt = domain.MemberEnded, domain.Ptr(domain.Now())
		if err := s.Store.SaveMembership(ctx, m); err != nil {
			return err
		}
		return s.event(ctx, m, domain.EventEnded, nil, 0, "left")
	})
}

// SubscribeInput is what the checkout form collects.
type SubscribeInput struct {
	TierID    int64
	Cadence   domain.Cadence
	Amount    int64 // custom monthly pledge, 0 = tier price
	Code      string
	MethodID  int64
	AddressID int64

	// Via names the redirect provider when the member pays by hand instead of with
	// a saved card. Paid is the order whose money arrived; At is the moment whose
	// price applies, so that waiting for the bank does not change it.
	Via  string
	Paid *domain.Checkout `json:"-"`
	At   time.Time        `json:"-"`
}

// Quote is the price breakdown shown before paying. Subscribe computes the same
// quote again, so what is displayed is what is charged.
type Quote struct {
	Tier         *domain.Tier
	Cadence      domain.Cadence
	Monthly      int64
	Price        int64 // full price of one period
	Credit       int64 // unused value of the current period
	Discount     int64
	Tax          int64
	TaxName      string
	Total        int64 // due today
	TrialDays    int
	Promotion    *domain.Promotion
	DiscountLeft int // discounted periods, the first one included
	RenewsAt     time.Time
	RenewsFor    int64
	Upgrade      bool
	Downgrade    bool // takes effect at the next renewal
	Currency     string
}

// DiscountNext is how many renewals are discounted. Today's payment uses up one
// period, a trial does not.
func (q *Quote) DiscountNext() int {
	if q.TrialDays > 0 {
		return q.DiscountLeft
	}
	return max(0, q.DiscountLeft-1)
}

// Quote prices a new subscription or a tier change.
func (s *MembershipService) Quote(ctx context.Context, u *domain.User, c *domain.Creator, in SubscribeInput) (*Quote, *domain.Membership, error) {
	m, err := s.guard(ctx, u, c)
	if err != nil {
		return nil, nil, err
	}
	t, err := s.Store.Tiers.First(ctx, repository.Where("id = ? AND creator_id = ? AND status = ?", in.TierID, c.ID, domain.TierPublished), repository.With("Benefits"))
	if err != nil {
		return nil, nil, domain.Invalid("Hạng thành viên không còn được cung cấp")
	}
	if !in.Cadence.Valid() || in.Cadence == domain.Annual && !t.AnnualEnabled {
		in.Cadence = domain.Monthly
	}
	monthly := max(t.PriceMinor, in.Amount)
	if monthly > t.PriceMinor*100 {
		return nil, nil, domain.InvalidField("amount", "Số tiền ủng hộ quá lớn")
	}
	now := in.At
	if now.IsZero() {
		now = domain.Now()
	}
	q := &Quote{Tier: t, Cadence: in.Cadence, Monthly: monthly, Price: domain.PeriodPrice(monthly, in.Cadence, t.AnnualDiscount), Currency: c.Currency}
	paying := m.HasPaidAccess()
	sameTier := paying && *m.OwnTier() == t.ID
	if sameTier && m.Cadence == q.Cadence && m.PriceMinor == q.Price && m.PendingTierID == nil && !m.CancelAtEnd && m.Kind == domain.KindPaid {
		return nil, nil, domain.Invalid("Bạn đang ở hạng này rồi")
	}
	if !sameTier && t.SeatLimit > 0 {
		n, err := s.Store.TierSeats(ctx, t.ID)
		if err != nil {
			return nil, nil, err
		}
		if n >= t.SeatLimit {
			return nil, nil, domain.Invalid("Hạng này đã hết chỗ")
		}
	}

	if paying && m.Kind == domain.KindPaid && m.Status != domain.MemberTrialing {
		current := m.PriceMinor
		if m.Cadence == domain.Annual {
			current /= 12
		}
		if monthly < current || m.Cadence == domain.Annual && q.Cadence == domain.Monthly {
			q.Downgrade, q.RenewsAt, q.RenewsFor = true, *m.PeriodEnd, q.Price
			return q, m, nil
		}
		if err := boosted(m); err != nil {
			return nil, nil, err
		}
		q.Upgrade = true
		if m.Status == domain.MemberActive {
			q.Credit = min(m.Unused(now), q.Price)
		}
	} else {
		// New members (and trials that change tier) can use an offer.
		if err := boosted(m); err != nil {
			return nil, nil, err
		}
		promo, err := s.promos.Find(ctx, c.ID, u.ID, &t.ID, "membership", in.Code)
		if err != nil {
			return nil, nil, err
		}
		trial := t.TrialDays
		if promo != nil {
			q.Promotion = promo
			trial = max(trial, promo.TrialDays)
			if promo.Kind == "discount" {
				q.Discount = domain.Percent(q.Price, promo.PercentOff)
				q.DiscountLeft = promo.Periods
				if q.Cadence == domain.Annual {
					q.DiscountLeft = 1
				}
			}
		}
		if m == nil || !m.TrialUsed && m.LifetimeMinor == 0 {
			q.TrialDays = trial
		}
	}
	q.RenewsAt, q.RenewsFor = q.Cadence.Advance(now), q.Price
	if q.DiscountLeft > 1 {
		q.RenewsFor -= q.Discount
	}
	if q.TrialDays > 0 {
		q.RenewsAt, q.RenewsFor = now.AddDate(0, 0, q.TrialDays), q.Price-q.Discount
		return q, m, nil // nothing is due today
	}
	due := q.Price - q.Credit - q.Discount
	if q.Tax, q.TaxName, err = s.billing.Tax(ctx, u.Country, due); err != nil {
		return nil, nil, err
	}
	q.Total = due + q.Tax
	return q, m, nil
}

// boosted refuses a new period while a gift of a better tier runs: it would throw
// the rest of the gift away.
func boosted(m *domain.Membership) error {
	if m.HasPaidAccess() && m.GiftUntil != nil {
		return domain.Invalid("Bạn đang dùng một quà tặng. Hãy đổi hạng sau khi quà hết hạn.")
	}
	return nil
}

// Subscribe starts, upgrades or schedules a downgrade of a paid membership.
func (s *MembershipService) Subscribe(ctx context.Context, u *domain.User, c *domain.Creator, in SubscribeInput) (*domain.Membership, *Quote, error) {
	release, err := s.billing.Lock(ctx, u.ID, "member:"+strconv.FormatInt(c.ID, 10))
	if err != nil {
		return nil, nil, err
	}
	defer release()
	q, m, err := s.Quote(ctx, u, c, in)
	if err != nil {
		return nil, nil, err
	}
	if err := s.checkAddress(ctx, u, q.Tier, in.AddressID); err != nil {
		return nil, nil, err
	}
	if in.Paid != nil && (q.Downgrade || q.Total == 0) { // the membership changed while the bank was working
		return nil, nil, domain.Invalid("Giá đã thay đổi trong lúc bạn thanh toán")
	}
	if q.Downgrade {
		m.PendingTierID, m.PendingPrice, m.PendingCadence, m.CancelAtEnd = &q.Tier.ID, q.Price, q.Cadence, false
		return m, q, s.Store.Tx(ctx, func(ctx context.Context) error {
			if err := s.Store.SaveMembership(ctx, m); err != nil {
				return err
			}
			return s.event(ctx, m, domain.EventDowngraded, nil, q.Price, q.Tier.Name)
		})
	}
	var card *int64
	if in.Via == "" {
		method, err := s.billing.method(ctx, u.ID, in.MethodID)
		if err != nil {
			return nil, nil, err
		}
		card, in.MethodID = &method.ID, method.ID
	}
	fresh := m == nil
	if fresh {
		m = domain.NewMembership(u.ID, c.ID)
	}
	from := m.TierID
	apply := func(ctx context.Context, p *domain.Payment) error {
		now := domain.Now()
		if q.Tier.SeatLimit > 0 && (from == nil || *from != q.Tier.ID) { // re-check inside the transaction
			n, err := s.Store.TierSeats(ctx, q.Tier.ID)
			if err != nil {
				return err
			}
			if n >= q.Tier.SeatLimit {
				if in.Paid != nil {
					return domain.Invalid("Hạng này vừa hết chỗ")
				}
				return domain.Invalid("Hạng này vừa hết chỗ, bạn chưa bị trừ tiền")
			}
		}
		if in.Paid != nil {
			q.RenewsAt = q.Cadence.Advance(now) // the period starts when the money arrives
		}
		if !m.Live() || fresh {
			m.JoinedAt = now
		}
		m.Kind, m.Status, m.TierID, m.Tier, m.Cadence, m.PriceMinor, m.Currency = domain.KindPaid, domain.MemberActive, &q.Tier.ID, q.Tier, q.Cadence, q.Price, c.Currency
		m.PeriodStart, m.PeriodEnd, m.EndedAt, m.PausedUntil = &now, &q.RenewsAt, nil, nil
		m.CancelAtEnd, m.RetryCount, m.NextRetryAt, m.OwnTierID, m.GiftUntil = false, 0, nil, nil, nil
		m.Unschedule()
		m.PaymentMethodID, m.PayVia = card, in.Via
		if in.AddressID != 0 {
			m.AddressID = &in.AddressID
		}
		m.PromotionID, m.DiscountPct, m.DiscountLeft = nil, 0, 0
		if q.Promotion != nil {
			m.PromotionID, m.DiscountPct, m.DiscountLeft = &q.Promotion.ID, q.Promotion.PercentOff, q.DiscountNext()
		}
		kind, amount := domain.EventJoinedPaid, int64(0)
		if q.Upgrade {
			kind = domain.EventUpgraded
		}
		if q.TrialDays > 0 {
			kind, m.Status, m.TrialUsed = domain.EventTrial, domain.MemberTrialing, true
		}
		if p != nil {
			amount = p.Total - p.Tax
			m.LifetimeMinor += amount
		}
		m.PeriodValue = q.Credit + amount
		if fresh {
			if err := s.Store.Memberships.Create(ctx, m); err != nil {
				return err
			}
		} else if err := s.Store.SaveMembership(ctx, m); err != nil {
			return err
		}
		if q.Promotion != nil {
			if err := s.promos.Redeem(ctx, q.Promotion, u.ID, q.Discount); err != nil {
				return err
			}
		}
		if err := s.event(ctx, m, kind, from, amount, ""); err != nil {
			return err
		}
		note := Note{UserID: c.UserID, ActorID: u.ID, Kind: "new_member", Params: map[string]string{"actor": u.DisplayName, "title": q.Tier.Name}, URL: "/studio/audience/" + strconv.FormatInt(m.ID, 10)}
		if q.Upgrade {
			note.Kind = "member_upgrade"
		}
		return s.notify.Send(ctx, note)
	}
	if q.Total == 0 { // trial, or the credit covers the whole upgrade
		return m, q, s.Store.Tx(ctx, func(ctx context.Context) error { return apply(ctx, nil) })
	}
	kind := domain.PayMembership
	if q.Upgrade {
		kind = domain.PayUpgrade
	}
	_, err = s.billing.Charge(ctx, ChargeInput{User: u, Creator: c, Kind: kind, Subtotal: q.Price - q.Credit, Discount: q.Discount, MethodID: in.MethodID, TierID: &q.Tier.ID, Cadence: q.Cadence, Paid: in.Paid,
		Description: fmt.Sprintf("%s – %s", c.Name, q.Tier.Name), Key: "join-" + security.Token(12)}, apply)
	return m, q, err
}

func (s *MembershipService) checkAddress(ctx context.Context, u *domain.User, t *domain.Tier, id int64) error {
	if !t.NeedsShipping {
		return nil
	}
	ok, err := s.Store.Addresses.Exists(ctx, repository.Where("id = ? AND user_id = ?", id, u.ID))
	if err == nil && !ok {
		err = domain.InvalidField("address", "Hạng này cần địa chỉ giao hàng")
	}
	return err
}

// --- Managing a membership ------------------------------------------------------------------------

func (s *MembershipService) owned(ctx context.Context, userID, id int64) (*domain.Membership, error) {
	return s.Store.Memberships.First(ctx, repository.Where("id = ? AND user_id = ?", id, userID), repository.With("Tier", "Creator"))
}

func (s *MembershipService) Get(ctx context.Context, userID, id int64) (*domain.Membership, error) {
	return s.Store.Memberships.First(ctx, repository.Where("id = ? AND user_id = ?", id, userID), repository.With("Tier", "Creator"), repository.WithSupported())
}

// Cancel stops the renewal and records the exit survey. Access lasts until the
// end of the period that was already paid.
func (s *MembershipService) Cancel(ctx context.Context, u *domain.User, id int64, reason, comment string) error {
	m, err := s.owned(ctx, u.ID, id)
	if err != nil {
		return err
	}
	if m.Kind == domain.KindFree || m.CancelAtEnd {
		return domain.Invalid("Gói này không có gia hạn để huỷ")
	}
	if !slices.ContainsFunc(domain.ExitReasons, func(r domain.PermissionInfo) bool { return r.Key == reason }) {
		reason = "other"
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.Store.ExitSurveys.Create(ctx, &domain.ExitSurvey{CreatorID: m.CreatorID, MembershipID: m.ID, UserID: u.ID, Reason: reason, Comment: domain.Truncate(strings.TrimSpace(comment), 1000)}); err != nil {
			return err
		}
		m.CancelAtEnd = true
		m.Unschedule()
		if m.Status == domain.MemberPastDue { // nothing is paid for: end right away
			if err := s.Store.SaveMembership(ctx, m); err != nil {
				return err
			}
			return s.toFree(ctx, m, domain.EventEnded, "cancelled while past due")
		}
		if err := s.Store.SaveMembership(ctx, m); err != nil {
			return err
		}
		if err := s.event(ctx, m, domain.EventCancelled, nil, 0, reason); err != nil {
			return err
		}
		return s.notify.Send(ctx, Note{UserID: m.Creator.UserID, ActorID: u.ID, Kind: "member_cancel", Params: map[string]string{"actor": u.DisplayName, "title": tierName(m)}, URL: "/studio/audience/" + strconv.FormatInt(m.ID, 10)})
	})
}

func tierName(m *domain.Membership) string {
	if m.Tier != nil {
		return m.Tier.Name
	}
	return "Thành viên miễn phí"
}

// Resume undoes a scheduled cancellation or downgrade, or ends a pause early.
func (s *MembershipService) Resume(ctx context.Context, userID, id int64) error {
	m, err := s.owned(ctx, userID, id)
	if err != nil {
		return err
	}
	if m.Kind == domain.KindFree {
		return domain.ErrNotFound
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		m.CancelAtEnd = false
		m.Unschedule()
		if m.Status == domain.MemberPaused {
			m.Shift(domain.Now().Sub(*m.PausedUntil))
			m.Status, m.PausedUntil = domain.MemberActive, nil
		}
		if err := s.Store.SaveMembership(ctx, m); err != nil {
			return err
		}
		return s.event(ctx, m, domain.EventResumed, nil, 0, "")
	})
}

// Pause suspends billing and access for 1–3 months; the unused days are kept.
func (s *MembershipService) Pause(ctx context.Context, userID, id int64, months int) error {
	m, err := s.owned(ctx, userID, id)
	if err != nil {
		return err
	}
	if m.Status != domain.MemberActive || m.Kind != domain.KindPaid || months < 1 || months > 3 {
		return domain.Invalid("Chỉ có thể tạm dừng gói đang hoạt động, tối đa 3 tháng")
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		now := domain.Now()
		until := domain.AddMonths(now, months)
		m.Shift(until.Sub(now))
		m.Status, m.PausedUntil = domain.MemberPaused, &until
		if err := s.Store.SaveMembership(ctx, m); err != nil {
			return err
		}
		return s.event(ctx, m, domain.EventPaused, nil, 0, "")
	})
}

// AcceptRetention applies the "stay with us" discount from the cancel flow.
func (s *MembershipService) AcceptRetention(ctx context.Context, u *domain.User, id int64) error {
	m, err := s.owned(ctx, u.ID, id)
	if err != nil {
		return err
	}
	p, err := s.promos.Retention(ctx, m.CreatorID, u.ID)
	if err != nil {
		return err
	}
	if p == nil || m.Kind != domain.KindPaid {
		return domain.Invalid("Ưu đãi không còn hiệu lực")
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.promos.Redeem(ctx, p, u.ID, domain.Percent(m.PriceMinor, p.PercentOff)); err != nil {
			return err
		}
		m.PromotionID, m.DiscountPct, m.DiscountLeft, m.CancelAtEnd = &p.ID, p.PercentOff, p.Periods, false
		if m.Cadence == domain.Annual {
			m.DiscountLeft = 1
		}
		return s.Store.SaveMembership(ctx, m)
	})
}

type MembershipPrefs struct {
	EmailPosts, NotifyPosts bool
	MethodID, AddressID     int64
}

// UpdatePrefs changes notifications, card and shipping address of a membership.
func (s *MembershipService) UpdatePrefs(ctx context.Context, u *domain.User, id int64, in MembershipPrefs) error {
	m, err := s.owned(ctx, u.ID, id)
	if err != nil {
		return err
	}
	set := map[string]any{"email_posts": in.EmailPosts, "notify_posts": in.NotifyPosts}
	if in.AddressID != 0 {
		if ok, err := s.Store.Addresses.Exists(ctx, repository.Where("id = ? AND user_id = ?", in.AddressID, u.ID)); err != nil || !ok {
			return domain.ErrNotFound
		}
	}
	if _, err := s.Store.Memberships.Update(ctx, set, repository.ByID(m.ID)); err != nil {
		return err
	}
	if in.AddressID != 0 && (m.AddressID == nil || *m.AddressID != in.AddressID) {
		if err := s.Store.ChangeMembership(ctx, map[string]any{"address_id": in.AddressID}, repository.ByID(m.ID)); err != nil {
			return err
		}
	}
	if in.MethodID == 0 {
		return err
	}
	return s.UseCard(ctx, u, id, in.MethodID, false)
}

// UseCard makes a membership renew with a saved card. Choosing a card turns
// automatic renewal on, and pays at once when a payment is due. A card that was typed
// for this payment is only kept when the bank accepts it.
func (s *MembershipService) UseCard(ctx context.Context, u *domain.User, id, methodID int64, typed bool) error {
	m, err := s.owned(ctx, u.ID, id)
	if err != nil {
		return err
	}
	card, err := s.billing.method(ctx, u.ID, methodID)
	if err != nil {
		return err
	}
	if err := s.Store.ChangeMembership(ctx, map[string]any{"payment_method_id": card.ID, "pay_via": ""}, repository.ByID(m.ID)); err != nil {
		return err
	}
	if m.Status != domain.MemberPastDue {
		return nil
	}
	err = s.Renew(ctx, m.ID)
	if v, ok := err.(*domain.ValidationError); ok && typed && v.Field == "card" { // back to the way it was paid before
		before := map[string]any{"payment_method_id": m.PaymentMethodID, "pay_via": m.PayVia}
		if uerr := s.Store.ChangeMembership(ctx, before, repository.Where("id = ? AND payment_method_id = ? AND status = ?", m.ID, card.ID, domain.MemberPastDue)); uerr != nil {
			return uerr
		}
	}
	return err
}

// History returns the timeline of a membership.
func (s *MembershipService) History(ctx context.Context, id int64) ([]domain.MembershipEvent, error) {
	return s.Store.MemberEvents.List(ctx, repository.Where("membership_id = ?", id), repository.With("Tier"), repository.Order("id DESC"), repository.Limit(50))
}

// --- Renewals ---------------------------------------------------------------------------------------

var retryDays = []int{1, 3, 5}

// RenewDue processes every membership whose period ended.
func (s *MembershipService) RenewDue(ctx context.Context) (int, error) {
	ids, err := s.Store.DueMemberships(ctx, domain.Now(), 200)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := s.Renew(ctx, id); err != nil {
			if _, declined := err.(*domain.ValidationError); !declined {
				s.Log.Error("renew membership", "id", id, "err", err)
			}
		}
	}
	return len(ids), nil
}

// Renew settles one due membership: end, resume, skip or charge it.
func (s *MembershipService) Renew(ctx context.Context, id int64) error {
	release, err := s.billing.Lock(ctx, id, "renew")
	if err != nil {
		return err
	}
	defer release()
	m, err := s.Store.Memberships.Get(ctx, id, repository.With("Tier", "Creator", "User"))
	if err != nil {
		return err
	}
	now := domain.Now()
	if m.Status == domain.MemberPaused {
		if m.PausedUntil == nil || m.PausedUntil.After(now) {
			return nil
		}
		return s.Resume(ctx, m.UserID, m.ID)
	}
	if m.GiftUntil != nil && !m.GiftUntil.After(now) {
		if err := s.Store.Tx(ctx, func(ctx context.Context) error { return s.endBoost(ctx, m) }); err != nil {
			return err
		}
	}
	if m.Kind == domain.KindFree || m.PeriodEnd == nil || m.PeriodEnd.After(now) {
		return nil
	}
	gift := m.Kind == domain.KindGift
	if m.CancelAtEnd || gift && m.PendingTierID == nil {
		return s.Store.Tx(ctx, func(ctx context.Context) error { return s.toFree(ctx, m, domain.EventEnded, "") })
	}
	if m.Creator.BillingPaused(now) || m.Creator.Status != domain.CreatorPublished {
		next := now.AddDate(0, 0, 1)
		if m.Creator.BillingPaused(now) {
			next = *m.Creator.BillingPausedTo
		}
		m.PeriodEnd, m.PeriodValue = &next, 0 // the extra days are free, so they are no credit
		return s.Store.SaveMembership(ctx, m)
	}
	if m.PaysByHand() {
		return s.awaitPayment(ctx, m)
	}
	err = s.payPeriod(ctx, m, now, nil)
	if v, declined := err.(*domain.ValidationError); declined {
		if ferr := s.declined(ctx, m.ID, v.Message); ferr != nil {
			return ferr
		}
	}
	return err
}

// openPeriod prepares the next period of a membership in memory: it applies a
// scheduled tier change and returns the start and the discount.
func (s *MembershipService) openPeriod(ctx context.Context, m *domain.Membership, now time.Time) (start time.Time, discount int64, err error) {
	if m.PendingTierID != nil {
		t, err := s.Store.Tiers.Get(ctx, *m.PendingTierID)
		if err != nil {
			return start, 0, err
		}
		m.TierID, m.Tier, m.PriceMinor, m.Kind = &t.ID, t, m.PendingPrice, domain.KindPaid
		if m.PendingCadence.Valid() {
			m.Cadence = m.PendingCadence
		}
		m.Unschedule()
	}
	// Keep the billing anchor, unless the server was offline for long: members must
	// never be charged several periods in a row.
	start = *m.PeriodEnd
	if now.Sub(start) > 15*24*time.Hour {
		start = now
	}
	if m.DiscountLeft > 0 {
		discount = domain.Percent(m.PriceMinor, m.DiscountPct)
	}
	return start, discount, nil
}

// payPeriod collects the next period, from the saved card or from an order that
// was already paid.
func (s *MembershipService) payPeriod(ctx context.Context, m *domain.Membership, now time.Time, paid *domain.Checkout) error {
	from, wasTrial := m.TierID, m.Status == domain.MemberTrialing
	recovered := m.Status == domain.MemberPastDue && !m.PaysByHand() // a card that failed before
	unused := m.Unused(now)                                          // of the current period, when the next one is paid early
	start, discount, err := s.openPeriod(ctx, m, now)
	if err != nil {
		return err
	}
	methodID := int64(0)
	if m.PaymentMethodID != nil {
		methodID = *m.PaymentMethodID
	}
	_, err = s.billing.Charge(ctx, ChargeInput{User: m.User, Creator: m.Creator, Kind: domain.PayRenewal, Subtotal: m.PriceMinor, Discount: discount, MethodID: methodID, TierID: m.TierID, Cadence: m.Cadence, Paid: paid,
		Description: fmt.Sprintf("%s – %s", m.Creator.Name, tierName(m)), Key: fmt.Sprintf("renew-%d-%d-%d-%d", m.ID, start.Unix(), m.RetryCount, m.Version)},
		func(ctx context.Context, p *domain.Payment) error {
			end := m.Cadence.Advance(start)
			if paid != nil {
				m.PaymentMethodID, m.PayVia = nil, paid.Gateway
			}
			begin := start
			if begin.After(now) { // the days that were left join the new period
				begin = now
			}
			m.Status, m.PeriodStart, m.PeriodEnd, m.RetryCount, m.NextRetryAt = domain.MemberActive, &begin, &end, 0, nil
			m.PeriodValue = unused + p.Total - p.Tax
			m.LifetimeMinor += p.Total - p.Tax
			m.DiscountLeft = max(0, m.DiscountLeft-1)
			if err := s.Store.SaveMembership(ctx, m); err != nil {
				return err
			}
			kind := domain.EventRenewed
			if recovered {
				kind = domain.EventRecovered
			} else if wasTrial {
				kind = domain.EventJoinedPaid
			}
			return s.event(ctx, m, kind, from, p.Total-p.Tax, "")
		})
	return err
}

// Renewal is the next period of a membership, priced for paying by hand.
type Renewal struct {
	Membership *domain.Membership
	Price      int64
	Discount   int64
	Tax        int64
	TaxName    string
	Total      int64
	Start, End time.Time
}

// Renewal prices the next period when the member may pay it now.
func (s *MembershipService) Renewal(ctx context.Context, u *domain.User, id int64) (*Renewal, error) {
	m, err := s.owned(ctx, u.ID, id)
	if err != nil {
		return nil, err
	}
	now := domain.Now()
	if !m.CanPayNow(now) {
		return nil, domain.Invalid("Gói này chưa đến hạn thanh toán")
	}
	if m.Creator.Status != domain.CreatorPublished || m.Creator.BillingPaused(now) {
		return nil, domain.Invalid("Trang này đang tạm ngừng thu phí")
	}
	r := &Renewal{Membership: m}
	if r.Start, r.Discount, err = s.openPeriod(ctx, m, now); err != nil {
		return nil, err
	}
	r.Price, r.End = m.PriceMinor, m.Cadence.Advance(r.Start)
	if r.Tax, r.TaxName, err = s.billing.Tax(ctx, u.Country, r.Price-r.Discount); err != nil {
		return nil, err
	}
	r.Total = r.Price - r.Discount + r.Tax
	return r, nil
}

// RenewPaid extends a membership with an order that was paid by hand.
func (s *MembershipService) RenewPaid(ctx context.Context, u *domain.User, id int64, paid *domain.Checkout) error {
	release, err := s.billing.Lock(ctx, id, "renew")
	if err != nil {
		return err
	}
	defer release()
	r, err := s.Renewal(ctx, u, id)
	if err != nil {
		return err
	}
	// Renewal changed its copy to show the next period: start from the stored one.
	m, err := s.Store.Memberships.Get(ctx, r.Membership.ID, repository.With("Tier", "Creator", "User"))
	if err != nil {
		return err
	}
	return s.payPeriod(ctx, m, domain.Now(), paid)
}

// awaitPayment handles the end of a period that the member pays by hand: remind,
// keep the access for the same days a failing card gets, then end the membership.
func (s *MembershipService) awaitPayment(ctx context.Context, m *domain.Membership) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if m.Status == domain.MemberTrialing { // was reminded; a free trial has no extra days
			return s.toFree(ctx, m, domain.EventEnded, "trial not paid")
		}
		if m.RetryCount >= len(retryDays) {
			return s.toFree(ctx, m, domain.EventEnded, "period not paid")
		}
		left := 0
		for _, d := range retryDays[m.RetryCount:] {
			left += d
		}
		now, first := domain.Now(), m.RetryCount == 0
		m.Status, m.NextRetryAt = domain.MemberPastDue, domain.Ptr(now.AddDate(0, 0, retryDays[m.RetryCount]))
		m.RetryCount++
		if err := s.Store.SaveMembership(ctx, m); err != nil {
			return err
		}
		if first {
			if err := s.event(ctx, m, domain.EventDue, nil, 0, ""); err != nil {
				return err
			}
		}
		return s.askPayment(ctx, m, now.AddDate(0, 0, left))
	})
}

// askPayment sends the link to pay the next period by hand.
func (s *MembershipService) askPayment(ctx context.Context, m *domain.Membership, before time.Time) error {
	return s.notify.Send(ctx, Note{UserID: m.UserID, Kind: "renewal_due", Params: map[string]string{"creator": m.Creator.Name, "amount": domain.FormatMoney(m.NextCharge(), m.Currency), "date": before.In(m.User.Zone()).Format("02/01/2006")},
		URL: "/settings/memberships/" + strconv.FormatInt(m.ID, 10) + "/renew"})
}

// declined schedules the next retry, or ends the membership after the last one.
func (s *MembershipService) declined(ctx context.Context, id int64, reason string) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		m, err := s.Store.Memberships.Get(ctx, id, repository.With("Tier", "Creator"))
		if err != nil {
			return err
		}
		if m.RetryCount >= len(retryDays) {
			return s.toFree(ctx, m, domain.EventEnded, "payment failed")
		}
		m.NextRetryAt = domain.Ptr(domain.Now().AddDate(0, 0, retryDays[m.RetryCount]))
		m.Status = domain.MemberPastDue
		m.RetryCount++
		if err := s.Store.SaveMembership(ctx, m); err != nil {
			return err
		}
		if err := s.event(ctx, m, domain.EventDeclined, nil, 0, reason); err != nil {
			return err
		}
		return s.notify.Send(ctx, Note{UserID: m.UserID, Kind: "payment_failed", Params: map[string]string{"creator": m.Creator.Name}, URL: "/settings/memberships/" + strconv.FormatInt(m.ID, 10)})
	})
}

// toFree turns a paid membership into a free one: the fan keeps following.
func (s *MembershipService) toFree(ctx context.Context, m *domain.Membership, kind, note string) error {
	from := m.TierID
	m.Reset()
	m.EndedAt = domain.Ptr(domain.Now())
	if err := s.Store.SaveMembership(ctx, m); err != nil {
		return err
	}
	return s.event(ctx, m, kind, from, 0, note)
}

func (s *MembershipService) endPaid(ctx context.Context, userID, creatorID int64, kind string) error {
	m, err := s.Find(ctx, userID, creatorID)
	if err != nil || m == nil || m.Kind == domain.KindFree {
		return err
	}
	return s.toFree(ctx, m, kind, "")
}

// RemindRenewals warns annual and trial members three days before a charge, and
// everybody who pays by hand three days before the end of the period.
func (s *MembershipService) RemindRenewals(ctx context.Context) (int, error) {
	now := domain.Now()
	rows, err := s.Store.Memberships.List(ctx, repository.Where("kind = ? AND cancel_at_end = ? AND period_end BETWEEN ? AND ? AND (cadence = ? OR status = ? OR pay_via <> '')", domain.KindPaid, false, now, now.AddDate(0, 0, 3), domain.Annual, domain.MemberTrialing), repository.With("Creator", "User"))
	if err != nil {
		return 0, err
	}
	n := 0
	for _, m := range rows {
		if m.PaysByHand() && !m.CanPayNow(now) { // a scheduled tier change is paid on the day itself
			continue
		}
		first, err := s.Cache.SetNX(ctx, fmt.Sprintf("remind:%d:%d", m.ID, m.PeriodEnd.Unix()), 5*24*time.Hour)
		if err != nil || !first {
			continue
		}
		n++
		if m.PaysByHand() {
			if err := s.askPayment(ctx, &m, *m.PeriodEnd); err != nil {
				return n, err
			}
			continue
		}
		title := s.I18n.T(m.User.Locale, "gia hạn") + " (" + domain.FormatMoney(m.NextCharge(), m.Currency) + ")"
		if err := s.notify.Send(ctx, Note{UserID: m.UserID, Kind: "membership_ending", Params: map[string]string{"creator": m.Creator.Name, "title": title, "date": m.PeriodEnd.In(m.User.Zone()).Format("02/01/2006")}, URL: "/settings/memberships/" + strconv.FormatInt(m.ID, 10)}); err != nil {
			return n, err
		}
	}
	return n, nil
}

// --- Gifts --------------------------------------------------------------------------------------------

type GiftInput struct {
	TierID, MethodID int64
	Months           int
	Email, Message   string
	Paid             *domain.Checkout `json:"-"` // set when a redirect provider collected the money
}

// GiftQuote is what the buyer of a gift pays today.
type GiftQuote struct {
	Tier              *domain.Tier
	Months            int
	Price, Tax, Total int64
	TaxName           string
}

func (s *MembershipService) GiftQuote(ctx context.Context, u *domain.User, c *domain.Creator, tierID int64, months int) (*GiftQuote, error) {
	t, err := s.giftTier(ctx, c, tierID)
	if err != nil {
		return nil, err
	}
	if months < 1 || months > 12 {
		return nil, domain.InvalidField("months", "Chọn thời hạn từ 1 đến 12 tháng")
	}
	q := &GiftQuote{Tier: t, Months: months, Price: GiftPrice(t, months)}
	if q.Tax, q.TaxName, err = s.billing.Tax(ctx, u.Country, q.Price); err != nil {
		return nil, err
	}
	q.Total = q.Price + q.Tax
	return q, nil
}

func (s *MembershipService) giftTier(ctx context.Context, c *domain.Creator, id int64) (*domain.Tier, error) {
	t, err := s.Store.Tiers.First(ctx, repository.Where("id = ? AND creator_id = ? AND status = ?", id, c.ID, domain.TierPublished))
	if err != nil {
		return nil, domain.Invalid("Hạng thành viên không còn được cung cấp")
	}
	return t, nil
}

// BuyGift sells 1–12 months of a tier as a redeemable code.
func (s *MembershipService) BuyGift(ctx context.Context, u *domain.User, c *domain.Creator, in GiftInput) (*domain.Gift, error) {
	if !c.IsPublished() || !c.AllowGifts {
		return nil, domain.Invalid("Trang này không nhận quà tặng thành viên")
	}
	t, err := s.giftTier(ctx, c, in.TierID)
	if err != nil {
		return nil, err
	}
	g, err := s.newGift(u, c, t, in)
	if err != nil {
		return nil, err
	}
	release, err := s.billing.Lock(ctx, u.ID, "gift")
	if err != nil {
		return nil, err
	}
	defer release()
	_, err = s.billing.Charge(ctx, ChargeInput{User: u, Creator: c, Kind: domain.PayGift, Subtotal: GiftPrice(t, in.Months), MethodID: in.MethodID, TierID: &t.ID, Paid: in.Paid,
		Description: fmt.Sprintf("Quà tặng %d tháng – %s – %s", in.Months, c.Name, t.Name), Key: "gift-" + g.Code}, func(ctx context.Context, p *domain.Payment) error {
		g.PaymentID = &p.ID
		return s.issueGift(ctx, u, c, t, g)
	})
	return g, err
}

// GiftPrice applies the annual discount to 12-month gifts.
func GiftPrice(t *domain.Tier, months int) int64 {
	if months == 12 && t.AnnualEnabled {
		return t.Price(domain.Annual)
	}
	return t.PriceMinor * int64(months)
}

func (s *MembershipService) newGift(u *domain.User, c *domain.Creator, t *domain.Tier, in GiftInput) (*domain.Gift, error) {
	if in.Months < 1 || in.Months > 12 {
		return nil, domain.InvalidField("months", "Quà tặng từ 1 đến 12 tháng")
	}
	email := ""
	if strings.TrimSpace(in.Email) != "" {
		var err error
		if email, err = NormalizeEmail(in.Email); err != nil {
			return nil, err
		}
	}
	return &domain.Gift{CreatorID: c.ID, TierID: t.ID, BuyerID: u.ID, Months: in.Months, Code: security.Code(3, 4), RecipientEmail: email, Message: domain.Truncate(strings.TrimSpace(in.Message), 500),
		Status: "active", ExpiresAt: domain.Now().AddDate(1, 0, 0)}, nil
}

func (s *MembershipService) issueGift(ctx context.Context, u *domain.User, c *domain.Creator, t *domain.Tier, g *domain.Gift) error {
	if err := s.Store.Gifts.Create(ctx, g); err != nil {
		return err
	}
	if g.RecipientEmail == "" {
		return nil
	}
	params := map[string]string{"actor": u.DisplayName, "creator": c.Name, "tier": t.Name, "months": strconv.Itoa(g.Months), "message": g.Message, "code": g.Code}
	if err := s.notify.Template(ctx, g.RecipientEmail, u.Locale, "gift", params, "/gift/"+g.Code, "Nhận quà"); err != nil {
		return err
	}
	if to, err := s.Store.Users.Maybe(ctx, repository.Where("email = ?", g.RecipientEmail)); err != nil || to == nil {
		return err
	} else {
		return s.notify.Send(ctx, Note{UserID: to.ID, ActorID: u.ID, Kind: "gift_received", Params: params, URL: "/gift/" + g.Code, NoEmail: true})
	}
}

// CreatorGift lets a creator give free memberships.
func (s *MembershipService) CreatorGift(ctx context.Context, u *domain.User, c *domain.Creator, in GiftInput) (*domain.Gift, error) {
	t, err := s.Store.Tiers.First(ctx, repository.Where("id = ? AND creator_id = ? AND status <> ?", in.TierID, c.ID, domain.TierArchived))
	if err != nil {
		return nil, domain.InvalidField("tier_id", "Hạng không hợp lệ")
	}
	g, err := s.newGift(u, c, t, in)
	if err != nil {
		return nil, err
	}
	g.FromCreator = true
	return g, s.Store.Tx(ctx, func(ctx context.Context) error { return s.issueGift(ctx, u, c, t, g) })
}

func (s *MembershipService) Gift(ctx context.Context, code string) (*domain.Gift, error) {
	return s.Store.Gifts.First(ctx, repository.Where("code = ?", strings.ToUpper(strings.TrimSpace(code))), repository.With("Creator", "Tier", "Buyer"))
}

// Redeem applies a gift. A paying member keeps the subscription and the next charge
// moves forward: a gift of the same tier adds its months, a cheaper one adds the
// time it is worth, and a better one runs first while the own period waits.
func (s *MembershipService) Redeem(ctx context.Context, u *domain.User, code string) (*domain.Gift, error) {
	g, err := s.Gift(ctx, code)
	if err != nil {
		return nil, domain.Invalid("Mã quà tặng không đúng")
	}
	return g, s.Store.Tx(ctx, func(ctx context.Context) error {
		m, err := s.guard(ctx, u, g.Creator)
		if err != nil {
			return err
		}
		now := domain.Now()
		n, err := s.Store.Gifts.Update(ctx, map[string]any{"status": "redeemed", "redeemed_by": u.ID, "redeemed_at": now}, repository.Where("id = ? AND status = ? AND expires_at > ?", g.ID, "active", now))
		if err != nil {
			return err
		}
		if n == 0 {
			return domain.Invalid("Quà tặng đã được sử dụng hoặc hết hạn")
		}
		fresh := m == nil
		if fresh {
			m = domain.NewMembership(u.ID, g.CreatorID)
		}
		from := m.TierID
		var granted time.Duration
		if m.HasPaidAccess() && m.PeriodEnd != nil {
			if granted, err = s.extend(ctx, m, g, now); err != nil {
				return err
			}
		} else {
			if m.Kind == domain.KindPaid && m.Status == domain.MemberPaused {
				return domain.Invalid("Gói của bạn đang tạm dừng. Hãy tiếp tục gói trước khi nhận quà.")
			}
			if !m.Live() || fresh {
				m.JoinedAt = now
			}
			m.Reset()
			end := domain.AddMonths(now, g.Months)
			granted = end.Sub(now)
			m.Kind, m.TierID, m.Tier, m.Currency, m.Cadence = domain.KindGift, &g.TierID, g.Tier, g.Creator.Currency, domain.Monthly
			m.PeriodStart, m.PeriodEnd, m.EndedAt = &now, &end, nil
		}
		if _, err := s.Store.Gifts.Update(ctx, map[string]any{"granted": int64(granted / time.Second)}, repository.ByID(g.ID)); err != nil {
			return err
		}
		if fresh {
			err = s.Store.Memberships.Create(ctx, m)
		} else {
			err = s.Store.SaveMembership(ctx, m)
		}
		if err != nil {
			return err
		}
		return s.event(ctx, m, domain.EventGift, from, 0, g.Code)
	})
}

// extend adds a gift to a membership with paid access and returns the added time.
func (s *MembershipService) extend(ctx context.Context, m *domain.Membership, g *domain.Gift, now time.Time) (time.Duration, error) {
	if m.Status == domain.MemberPastDue { // the gift replaces the payment that failed
		m.Shift(max(0, now.Sub(*m.PeriodEnd)))
		m.Status, m.RetryCount, m.NextRetryAt = domain.MemberActive, 0, nil
	}
	if m.GiftUntil != nil {
		if m.TierID == nil || *m.TierID != g.TierID {
			return 0, domain.Invalid("Bạn đang dùng một quà tặng khác. Hãy nhận mã này sau khi quà đó hết hạn.")
		}
		add := domain.AddMonths(*m.GiftUntil, g.Months).Sub(*m.GiftUntil)
		m.Shift(add)
		return add, nil
	}
	if m.Tier != nil && *m.TierID != g.TierID && m.Tier.PriceMinor < g.Tier.PriceMinor {
		until := domain.AddMonths(now, g.Months)
		m.Shift(until.Sub(now))
		m.OwnTierID, m.TierID, m.Tier, m.GiftUntil = m.TierID, &g.TierID, g.Tier, &until
		return until.Sub(now), nil
	}
	value, err := s.giftValue(ctx, g)
	if err != nil {
		return 0, err
	}
	end := domain.AddMonths(*m.PeriodEnd, g.Months)
	add := end.Sub(*m.PeriodEnd)
	if *m.TierID != g.TierID && m.Tier != nil && m.Tier.PriceMinor > g.Tier.PriceMinor {
		add = time.Duration(float64(add) * float64(g.Tier.PriceMinor) / float64(m.Tier.PriceMinor))
		end = m.PeriodEnd.Add(add)
	}
	m.PeriodValue = m.Unused(now) + value
	m.PeriodStart, m.PeriodEnd = &now, &end
	return add, nil
}

// giftValue is what the buyer paid for a gift; gifts of the page itself are free.
func (s *MembershipService) giftValue(ctx context.Context, g *domain.Gift) (int64, error) {
	if g.PaymentID == nil {
		return 0, nil
	}
	p, err := s.Store.Payments.Get(ctx, *g.PaymentID)
	if err != nil {
		return 0, err
	}
	return p.Total - p.Tax, nil
}

// endBoost returns a member from a gifted tier to the own one.
func (s *MembershipService) endBoost(ctx context.Context, m *domain.Membership) error {
	t, err := s.Store.Tiers.Get(ctx, *m.OwnTierID)
	if err != nil {
		return err
	}
	from := m.TierID
	m.TierID, m.Tier, m.OwnTierID, m.GiftUntil = &t.ID, t, nil, nil
	if err := s.Store.SaveMembership(ctx, m); err != nil {
		return err
	}
	return s.event(ctx, m, domain.EventGiftOver, from, 0, "")
}

// takeBack removes the time that a refunded gift added and that is still left.
func (s *MembershipService) takeBack(ctx context.Context, g *domain.Gift, value int64) error {
	if g.RedeemedBy == nil || g.RedeemedAt == nil || g.Granted == 0 {
		return nil
	}
	m, err := s.Find(ctx, *g.RedeemedBy, g.CreatorID)
	if err != nil || m == nil || m.Kind == domain.KindFree || m.PeriodEnd == nil {
		return err
	}
	now, granted := domain.Now(), time.Duration(g.Granted)*time.Second
	if m.PeriodStart != nil && m.PeriodStart.After(g.RedeemedAt.Add(granted)) {
		return nil // the gift was used up before the current period
	}
	if m.GiftUntil != nil && *m.TierID == g.TierID {
		m.Shift(-min(granted, max(0, m.GiftUntil.Sub(now))))
		if m.GiftUntil.After(now) { // another gift of the same tier is left
			return s.Store.SaveMembership(ctx, m)
		}
		return s.endBoost(ctx, m)
	}
	from := now
	if m.GiftUntil != nil && m.GiftUntil.After(now) {
		from = *m.GiftUntil // the better gift that runs meanwhile stays
	}
	m.PeriodEnd = domain.Ptr(m.PeriodEnd.Add(-min(granted, max(0, m.PeriodEnd.Sub(from)))))
	m.PeriodValue = max(0, m.PeriodValue-value)
	if m.Kind == domain.KindGift && !m.PeriodEnd.After(now) {
		return s.toFree(ctx, m, domain.EventRefunded, "")
	}
	if err := s.Store.SaveMembership(ctx, m); err != nil {
		return err
	}
	return s.event(ctx, m, domain.EventRefunded, nil, 0, "")
}

// --- Creator-side member management ---------------------------------------------------------------------

func (s *MembershipService) member(ctx context.Context, creatorID, id int64) (*domain.Membership, error) {
	return s.Store.Memberships.First(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID), repository.With("User", "Tier", "Creator", "Address"), repository.WithSupported())
}

// Member loads the full record for the audience screen.
func (s *MembershipService) Member(ctx context.Context, creatorID, id int64) (*domain.Membership, []domain.Payment, []domain.MembershipEvent, error) {
	m, err := s.member(ctx, creatorID, id)
	if err != nil {
		return nil, nil, nil, err
	}
	pays, err := s.Store.Payments.List(ctx, repository.Where("creator_id = ? AND user_id = ?", creatorID, m.UserID), repository.Order("id DESC"), repository.Limit(50))
	if err != nil {
		return nil, nil, nil, err
	}
	events, err := s.History(ctx, m.ID)
	return m, pays, events, err
}

func (s *MembershipService) SetNote(ctx context.Context, creatorID, id int64, note string) error {
	_, err := s.Store.Memberships.Update(ctx, map[string]any{"creator_note": domain.Truncate(note, 2000)}, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	return err
}

// SetBlocked bans a member from the page (paid access stops, billing too) or lifts it.
func (s *MembershipService) SetBlocked(ctx context.Context, creatorID, id int64, blocked bool) error {
	m, err := s.member(ctx, creatorID, id)
	if err != nil {
		return err
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if blocked && m.Kind != domain.KindFree {
			if err := s.toFree(ctx, m, domain.EventEnded, "blocked by creator"); err != nil {
				return err
			}
		}
		if err := s.Store.ChangeMembership(ctx, map[string]any{"is_blocked": blocked}, repository.ByID(m.ID)); err != nil {
			return err
		}
		return s.Store.RefreshMemberCounts(ctx, creatorID)
	})
}

// Audience lists members with the relationship manager filters.
func (s *MembershipService) Audience(ctx context.Context, creatorID int64, f repository.AudienceFilter, page, perPage int) (domain.Page[domain.Membership], error) {
	return s.Store.Audience(ctx, creatorID, f, page, perPage)
}

func (s *MembershipService) SaveSegment(ctx context.Context, creatorID int64, name, query string) error {
	if name = strings.TrimSpace(name); name == "" || query == "" {
		return domain.Invalid("Hãy chọn bộ lọc và đặt tên")
	}
	return s.Store.Segments.Create(ctx, &domain.Segment{CreatorID: creatorID, Name: domain.Truncate(name, 60), Query: query})
}

func (s *MembershipService) DeleteSegment(ctx context.Context, creatorID, id int64) error {
	_, err := s.Store.Segments.Delete(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	return err
}
