package domain

import (
	"time"
)

type TierStatus string

const (
	TierDraft     TierStatus = "draft"
	TierPublished TierStatus = "published"
	TierArchived  TierStatus = "archived"
)

// Tier is a paid membership level. Free membership has no tier row.
type Tier struct {
	Model
	CreatorID      int64      `gorm:"index;not null" json:"creator_id"`
	Name           string     `gorm:"not null" json:"name"`
	Description    string     `json:"description"`
	PriceMinor     int64      `gorm:"not null" json:"price_minor"`
	AnnualEnabled  bool       `gorm:"not null;default:false" json:"annual_enabled"`
	AnnualDiscount int        `gorm:"not null;default:0" json:"annual_discount_percent"`
	TrialDays      int        `gorm:"not null;default:0" json:"trial_days"`
	SeatLimit      int64      `gorm:"not null;default:0" json:"seat_limit"` // 0 = unlimited
	ImageURL       string     `json:"image_url"`
	Position       int        `gorm:"not null;default:0" json:"position"`
	Status         TierStatus `gorm:"index;not null;default:draft" json:"status"`
	NeedsShipping  bool       `gorm:"not null;default:false" json:"needs_shipping"`
	Recommended    bool       `gorm:"not null;default:false" json:"recommended"`
	WelcomeMessage string     `json:"-"`
	Benefits       []Benefit  `gorm:"many2many:tier_benefits" json:"benefits,omitempty"`
	MemberCount    int64      `gorm:"-" json:"member_count"`
}

// Price returns the amount charged for one period of the cadence.
func (t *Tier) Price(cadence Cadence) int64 {
	return PeriodPrice(t.PriceMinor, cadence, t.AnnualDiscount)
}

func (t *Tier) SoldOut() bool { return t.SeatLimit > 0 && t.MemberCount >= t.SeatLimit }
func (t *Tier) SeatsLeft() int64 {
	return max(0, t.SeatLimit-t.MemberCount)
}

// PeriodPrice computes a period price from a monthly price.
func PeriodPrice(monthly int64, cadence Cadence, annualDiscount int) int64 {
	if cadence == Annual {
		return monthly*12 - Percent(monthly*12, annualDiscount)
	}
	return monthly
}

type Benefit struct {
	Model
	CreatorID   int64  `gorm:"index;not null" json:"creator_id"`
	Title       string `gorm:"not null" json:"title"`
	Description string `json:"description"`
	Kind        string `gorm:"not null;default:digital" json:"kind"` // digital | physical | community | event | credit
	Deliverable bool   `gorm:"not null;default:false" json:"-"`      // needs manual monthly delivery
}

// BenefitDelivery marks one benefit as delivered to one member for one month.
type BenefitDelivery struct {
	Model
	BenefitID    int64  `gorm:"uniqueIndex:idx_delivery;not null"`
	MembershipID int64  `gorm:"uniqueIndex:idx_delivery;not null"`
	Period       string `gorm:"uniqueIndex:idx_delivery;size:7;not null"` // YYYY-MM
	Tracking     string
	DeliveredBy  int64
}

type Cadence string

const (
	Monthly Cadence = "monthly"
	Annual  Cadence = "annual"
)

func (c Cadence) Valid() bool { return c == Monthly || c == Annual }

// Advance returns the end of the period starting at t.
func (c Cadence) Advance(t time.Time) time.Time {
	if c == Annual {
		return AddMonths(t, 12)
	}
	return AddMonths(t, 1)
}

// AddMonths adds n months and clamps to the last day of the month (Jan 31 -> Feb 28).
func AddMonths(t time.Time, n int) time.Time {
	first := time.Date(t.Year(), t.Month()+time.Month(n), 1, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(t.Day(), last)-1)
}

type MembershipStatus string

const (
	MemberActive   MembershipStatus = "active"
	MemberTrialing MembershipStatus = "trialing"
	MemberPastDue  MembershipStatus = "past_due" // payment retry
	MemberPaused   MembershipStatus = "paused"
	MemberEnded    MembershipStatus = "ended"
)

type MembershipKind string

const (
	KindFree MembershipKind = "free"
	KindPaid MembershipKind = "paid"
	KindGift MembershipKind = "gift"
)

// Membership is the relation between one user and one creator page.
type Membership struct {
	Model
	UserID    int64    `gorm:"uniqueIndex:idx_member;not null" json:"user_id"`
	User      *User    `json:"user,omitempty"`
	CreatorID int64    `gorm:"uniqueIndex:idx_member;index;not null" json:"creator_id"`
	Creator   *Creator `json:"creator,omitempty"`
	TierID    *int64   `gorm:"index" json:"tier_id"`
	Tier      *Tier    `json:"tier,omitempty"`

	Kind       MembershipKind   `gorm:"index;not null" json:"kind"`
	Status     MembershipStatus `gorm:"index;not null" json:"status"`
	Cadence    Cadence          `gorm:"not null;default:monthly" json:"cadence"`
	PriceMinor int64            `gorm:"not null;default:0" json:"price_minor"` // per period, before discounts
	Currency   string           `gorm:"size:3" json:"currency"`

	JoinedAt    time.Time  `json:"joined_at"`
	PeriodStart *time.Time `json:"period_start"`
	PeriodEnd   *time.Time `gorm:"index" json:"period_end"`
	EndedAt     *time.Time `json:"ended_at"`
	PausedUntil *time.Time `json:"paused_until"`

	CancelAtEnd    bool    `gorm:"not null;default:false" json:"cancel_at_period_end"`
	PendingTierID  *int64  `json:"-"`
	PendingPrice   int64   `gorm:"not null;default:0" json:"-"`
	PendingCadence Cadence `gorm:"not null;default:''" json:"-"`
	TrialUsed      bool    `gorm:"not null;default:false" json:"-"`

	// PeriodValue is what was really paid for the time between PeriodStart and
	// PeriodEnd. Upgrades credit the unused part, so it is 0 for free time.
	PeriodValue int64 `gorm:"not null;default:0" json:"-"`
	// While a gift of a better tier runs, TierID is the gifted tier and OwnTierID
	// the one that comes back at GiftUntil. The own period waits meanwhile.
	OwnTierID *int64     `json:"-"`
	GiftUntil *time.Time `gorm:"index" json:"-"`
	Version   int64      `gorm:"not null;default:0" json:"-"` // see Store.SaveMembership

	PaymentMethodID *int64     `json:"-"`
	PayVia          string     `gorm:"not null;default:''" json:"-"` // redirect provider of a member who pays every period by hand
	RetryCount      int        `gorm:"not null;default:0" json:"-"`
	NextRetryAt     *time.Time `gorm:"index" json:"-"`

	PromotionID   *int64   `gorm:"index" json:"-"`
	DiscountPct   int      `gorm:"not null;default:0" json:"-"`
	DiscountLeft  int      `gorm:"not null;default:0" json:"-"` // discounted periods remaining
	LifetimeMinor int64    `gorm:"not null;default:0" json:"-"` // membership payments only
	Supported     int64    `gorm:"->" json:"lifetime_minor"`    // everything paid to the page, see repository.WithSupported
	AddressID     *int64   `json:"-"`
	Address       *Address `json:"-"`
	CreatorNote   string   `json:"-"`
	EmailPosts    bool     `gorm:"not null" json:"-"`
	NotifyPosts   bool     `gorm:"not null" json:"-"`
	IsBlocked     bool     `gorm:"not null;default:false" json:"-"`
}

// Live reports whether the member currently has any relation with the page.
func (m *Membership) Live() bool { return m != nil && m.Status != MemberEnded && !m.IsBlocked }

// HasPaidAccess reports whether paid content is unlocked. A member in payment
// retry keeps access until the last retry fails; a paused member does not.
func (m *Membership) HasPaidAccess() bool {
	if !m.Live() || m.Kind == KindFree || m.TierID == nil {
		return false
	}
	return m.Status == MemberActive || m.Status == MemberTrialing || m.Status == MemberPastDue
}

// OwnTier is the tier the member pays for, which differs from TierID while a gift
// of a better tier runs.
func (m *Membership) OwnTier() *int64 {
	if m.OwnTierID != nil {
		return m.OwnTierID
	}
	return m.TierID
}

// Shift moves the current period, and a running gift, by the same time. The length
// of the period stays the same, because the unused value depends on it.
func (m *Membership) Shift(d time.Duration) {
	for _, t := range []**time.Time{&m.PeriodStart, &m.PeriodEnd, &m.GiftUntil} {
		if *t != nil {
			*t = Ptr((*t).Add(d))
		}
	}
}

// Unused is the part of PeriodValue that belongs to the time still left.
func (m *Membership) Unused(now time.Time) int64 {
	if m.PeriodStart == nil || m.PeriodEnd == nil {
		return 0
	}
	if m.GiftUntil != nil && m.GiftUntil.After(now) {
		now = *m.GiftUntil
	}
	whole, left := m.PeriodEnd.Sub(*m.PeriodStart), m.PeriodEnd.Sub(now)
	if whole <= 0 || left <= 0 {
		return 0
	}
	return int64(float64(m.PeriodValue) * float64(min(left, whole)) / float64(whole))
}

// Reset turns a membership into a free one and forgets everything about payments.
func (m *Membership) Reset() {
	m.Kind, m.Status, m.TierID, m.Tier, m.PriceMinor, m.PeriodValue = KindFree, MemberActive, nil, nil, 0, 0
	m.PeriodStart, m.PeriodEnd, m.PausedUntil, m.NextRetryAt, m.OwnTierID, m.GiftUntil = nil, nil, nil, nil, nil, nil
	m.CancelAtEnd, m.RetryCount, m.DiscountLeft, m.DiscountPct, m.PromotionID, m.PayVia = false, 0, 0, 0, nil, ""
	m.Unschedule()
}

// Unschedule forgets a tier change that waits for the next renewal.
func (m *Membership) Unschedule() { m.PendingTierID, m.PendingPrice, m.PendingCadence = nil, 0, "" }

// NextCharge is the amount due at the next renewal, discounts included.
func (m *Membership) NextCharge() int64 {
	price := m.PriceMinor
	if m.PendingTierID != nil {
		price = m.PendingPrice
	}
	if m.DiscountLeft > 0 {
		price -= Percent(price, m.DiscountPct)
	}
	return price
}

// PaysByHand reports a membership without a saved card: Gotreon cannot charge it,
// so the member gets a reminder and pays every period.
func (m *Membership) PaysByHand() bool { return m.Kind == KindPaid && m.PayVia != "" }

// earlyRenewal is how long before the end of a period the next one can be paid.
const earlyRenewal = 14 * 24 * time.Hour

// CanPayNow reports whether the next period can be paid by hand today.
func (m *Membership) CanPayNow(now time.Time) bool {
	if m.Kind != KindPaid || m.PeriodEnd == nil || m.CancelAtEnd {
		return false
	}
	switch m.Status {
	case MemberPastDue:
		return true
	case MemberActive, MemberTrialing:
		return m.PaysByHand() && m.PendingTierID == nil && m.GiftUntil == nil && m.PeriodEnd.Sub(now) <= earlyRenewal
	}
	return false
}

// MonthlyValue normalises the price to one month for revenue metrics.
func (m *Membership) MonthlyValue() int64 {
	if m.Kind != KindPaid || !m.HasPaidAccess() || m.Status == MemberTrialing {
		return 0
	}
	if m.Cadence == Annual {
		return m.PriceMinor / 12
	}
	return m.PriceMinor
}

// Membership event kinds, used for history and insights.
const (
	EventJoinedFree = "joined_free"
	EventJoinedPaid = "joined_paid"
	EventTrial      = "trial_started"
	EventUpgraded   = "upgraded"
	EventDowngraded = "downgraded"
	EventRenewed    = "renewed"
	EventDeclined   = "declined"
	EventDue        = "payment_due"
	EventRecovered  = "recovered"
	EventCancelled  = "cancelled"
	EventEnded      = "ended"
	EventPaused     = "paused"
	EventResumed    = "resumed"
	EventGift       = "gift_redeemed"
	EventGiftOver   = "gift_over"
	EventRefunded   = "refunded"
)

type MembershipEvent struct {
	Model
	MembershipID int64 `gorm:"index;not null"`
	CreatorID    int64 `gorm:"index;not null"`
	UserID       int64 `gorm:"index;not null"`
	User         *User
	Kind         string `gorm:"index;not null"`
	TierID       *int64
	Tier         *Tier
	FromTierID   *int64
	AmountMinor  int64 `gorm:"not null;default:0"`
	Note         string
}

// ExitSurvey stores why a member cancelled.
type ExitSurvey struct {
	Model
	CreatorID    int64 `gorm:"index;not null"`
	MembershipID int64 `gorm:"index;not null"`
	UserID       int64 `gorm:"not null"`
	User         *User
	Reason       string `gorm:"not null"`
	Comment      string
}

var ExitReasons = []PermissionInfo{
	{"budget", "Tôi cần cắt giảm chi tiêu"}, {"content", "Nội dung không như mong đợi"}, {"frequency", "Đăng bài quá ít"},
	{"benefits", "Chưa nhận được quyền lợi"}, {"temporary", "Tôi chỉ định ủng hộ ngắn hạn"}, {"technical", "Gặp lỗi kỹ thuật"}, {"other", "Lý do khác"},
}

// Segment is a saved audience filter.
type Segment struct {
	Model
	CreatorID int64  `gorm:"index;not null"`
	Name      string `gorm:"not null"`
	Query     string `gorm:"not null"` // url-encoded filter
}

// Promotion is a public offer, a discount code or an extended trial.
type Promotion struct {
	Model
	CreatorID      int64  `gorm:"index;not null"`
	Title          string `gorm:"not null"`
	Kind           string `gorm:"not null"`                    // discount | trial
	Scope          string `gorm:"not null;default:membership"` // membership | shop
	Code           string `gorm:"index"`                       // empty = applied automatically
	TierID         *int64
	Tier           *Tier
	PercentOff     int `gorm:"not null;default:0"`
	Periods        int `gorm:"not null"` // discounted billing periods
	TrialDays      int `gorm:"not null;default:0"`
	MaxRedemptions int `gorm:"not null;default:0"`
	Redeemed       int `gorm:"not null;default:0"`
	StartsAt       time.Time
	EndsAt         *time.Time
	Active         bool `gorm:"not null"`
	Retention      bool `gorm:"not null;default:false"` // only offered in the cancel flow
}

// Usable reports whether the promotion can be applied right now.
func (p *Promotion) Usable(now time.Time) bool {
	return p.Active && !p.StartsAt.After(now) && (p.EndsAt == nil || p.EndsAt.After(now)) &&
		(p.MaxRedemptions == 0 || p.Redeemed < p.MaxRedemptions)
}

type PromotionRedemption struct {
	Model
	PromotionID int64 `gorm:"uniqueIndex:idx_redemption;not null"`
	UserID      int64 `gorm:"uniqueIndex:idx_redemption;not null"`
	SavedMinor  int64 `gorm:"not null;default:0"`
}

// Gift is a prepaid membership redeemed with a code.
type Gift struct {
	Model
	CreatorID      int64    `gorm:"index;not null"`
	Creator        *Creator `gorm:"foreignKey:CreatorID"`
	TierID         int64    `gorm:"not null"`
	Tier           *Tier
	BuyerID        int64  `gorm:"index;not null"`
	Buyer          *User  `gorm:"foreignKey:BuyerID"`
	Months         int    `gorm:"not null"`
	Code           string `gorm:"uniqueIndex;not null"`
	RecipientEmail string
	Message        string
	FromCreator    bool   `gorm:"not null;default:false"`
	Status         string `gorm:"index;not null;default:active"` // active | redeemed | refunded | expired
	PaymentID      *int64
	RedeemedBy     *int64
	RedeemedAt     *time.Time
	Granted        int64 `gorm:"not null;default:0"` // seconds added to the membership of the receiver
	ExpiresAt      time.Time
}

// Automation sends a message when a membership event happens ("hands-free growth").
type Automation struct {
	Model
	CreatorID   int64  `gorm:"index;not null"`
	Trigger     string `gorm:"index;not null"`
	DelayDays   int    `gorm:"not null;default:0"`
	Subject     string `gorm:"not null"`
	Body        string `gorm:"not null"`
	PromotionID *int64
	Promotion   *Promotion
	Enabled     bool  `gorm:"not null"`
	SentCount   int64 `gorm:"not null;default:0"`
}

var AutomationTriggers = []PermissionInfo{
	{EventJoinedFree, "Thành viên miễn phí mới"}, {EventJoinedPaid, "Thành viên trả phí mới"}, {EventTrial, "Bắt đầu dùng thử"},
	{EventCancelled, "Vừa huỷ gia hạn"}, {EventEnded, "Đã rời đi"}, {EventDeclined, "Thanh toán thất bại"}, {EventUpgraded, "Vừa nâng hạng"},
}

// AutomationRun guarantees that a message is sent at most once per event.
type AutomationRun struct {
	Model
	AutomationID int64 `gorm:"uniqueIndex:idx_autorun;not null"`
	EventID      int64 `gorm:"uniqueIndex:idx_autorun;not null"`
}
