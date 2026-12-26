package domain

import (
	"math/big"
	"time"
)

type Product struct {
	Model
	CreatorID     int64    `gorm:"index;not null"`
	Creator       *Creator `gorm:"foreignKey:CreatorID"`
	Title         string   `gorm:"not null"`
	Description   string
	Kind          string `gorm:"not null;default:download"` // download | video | audio | collection
	PriceMinor    int64  `gorm:"not null"`
	CoverURL      string
	CollectionID  *int64
	Collection    *Collection
	MemberPercent int     `gorm:"not null;default:0"`           // discount for paid members
	Status        string  `gorm:"index;not null;default:draft"` // draft | published | removed
	IsAdult       bool    `gorm:"not null;default:false"`
	SalesCount    int64   `gorm:"not null;default:0"`
	Media         []Media `gorm:"many2many:product_media"`
}

// Item types that can be bought once.
const (
	ItemProduct = "product"
	ItemPost    = "post"
)

// Purchase grants permanent access to a product or a post.
type Purchase struct {
	Model
	UserID    int64 `gorm:"uniqueIndex:idx_purchase;not null"`
	User      *User
	CreatorID int64  `gorm:"index;not null"`
	ItemType  string `gorm:"uniqueIndex:idx_purchase;size:16;not null"`
	ItemID    int64  `gorm:"uniqueIndex:idx_purchase;not null"`
	PaymentID int64  `gorm:"index;not null"`
	Active    bool   `gorm:"not null"`
}

// PaymentMethod only stores the gateway token, never a card number.
type PaymentMethod struct {
	Model
	UserID    int64  `gorm:"index;not null"`
	Gateway   string `gorm:"not null"`
	Token     string `gorm:"not null" json:"-"`
	Brand     string
	Last4     string
	ExpMonth  int
	ExpYear   int
	IsDefault bool `gorm:"not null;default:false"`
}

func (p PaymentMethod) Label() string { return p.Brand + " •••• " + p.Last4 }

const (
	PayMembership = "membership"
	PayRenewal    = "renewal"
	PayUpgrade    = "upgrade"
	PayGift       = "gift"
	PayProduct    = "product"
	PayPost       = "post"
)

type PaymentStatus string

const (
	PaymentSucceeded PaymentStatus = "succeeded"
	PaymentFailed    PaymentStatus = "failed"
	PaymentRefunded  PaymentStatus = "refunded"
	PaymentPartial   PaymentStatus = "partially_refunded"
	PaymentDisputed  PaymentStatus = "disputed"
)

// Payment is one charge attempt. Total = Subtotal - Discount + Tax.
type Payment struct {
	Model
	Invoice     string `gorm:"uniqueIndex;not null"`
	UserID      int64  `gorm:"index;not null"`
	User        *User
	CreatorID   int64    `gorm:"index;not null"`
	Creator     *Creator `gorm:"foreignKey:CreatorID"`
	Kind        string   `gorm:"index;not null"`
	Cadence     Cadence
	TierID      *int64 `gorm:"index"`
	Tier        *Tier
	ItemID      int64
	Description string

	Currency      string `gorm:"size:3;not null"`
	Subtotal      int64  `gorm:"not null"`
	Discount      int64  `gorm:"not null;default:0"`
	Tax           int64  `gorm:"not null;default:0"`
	TaxName       string
	Total         int64 `gorm:"not null"`
	PlatformFee   int64 `gorm:"not null;default:0"`
	ProcessingFee int64 `gorm:"not null;default:0"`
	CreatorNet    int64 `gorm:"not null;default:0"`
	Refunded      int64 `gorm:"not null;default:0"`

	Status        PaymentStatus `gorm:"index;not null"`
	Gateway       string
	GatewayRef    string `gorm:"index"`
	MethodLabel   string
	FailureReason string
}

func (p *Payment) Refundable() int64 {
	if p.Status != PaymentSucceeded && p.Status != PaymentPartial {
		return 0
	}
	return p.Total - p.Refunded
}

// Share is the part of the page's earning that belongs to a refunded total. Working
// with running totals keeps many small refunds from rounding down to nothing.
func (p *Payment) Share(refunded int64) int64 {
	n := new(big.Int).Mul(big.NewInt(p.CreatorNet), big.NewInt(refunded))
	return n.Div(n, big.NewInt(p.Total)).Int64()
}

// CheckoutStatus follows an order paid on the page of a provider:
//
//	pending ──▶ paid ──▶ completed
//	   │          └────▶ refund_due ──▶ refunded
//	   ├──▶ failed, expired (a late payment still leads to paid)
//	   └──▶ review: a person has to look at it
type CheckoutStatus string

const (
	CheckoutPending   CheckoutStatus = "pending"
	CheckoutPaid      CheckoutStatus = "paid" // money received, purchase not booked yet
	CheckoutCompleted CheckoutStatus = "completed"
	CheckoutFailed    CheckoutStatus = "failed"
	CheckoutExpired   CheckoutStatus = "expired"
	CheckoutRefundDue CheckoutStatus = "refund_due"
	CheckoutRefunded  CheckoutStatus = "refunded"
	CheckoutReview    CheckoutStatus = "review"
)

// Checkout is a purchase waiting for the money. It keeps what the buyer chose and
// the price that was shown; the payment is booked when the provider confirms.
type Checkout struct {
	Model
	Ref       string `gorm:"uniqueIndex;not null"`
	Gateway   string `gorm:"not null"`
	UserID    int64  `gorm:"index;not null"`
	User      *User
	CreatorID int64    `gorm:"index;not null"`
	Creator   *Creator `gorm:"foreignKey:CreatorID"`

	Kind        string `gorm:"not null"`
	Description string
	Purchase    string `json:"-"` // the buyer's choices as JSON
	Total       int64  `gorm:"not null"`
	Currency    string `gorm:"size:3;not null"`
	Amount      int64  `gorm:"not null"` // what the provider collects, in dong

	Status     CheckoutStatus `gorm:"index;not null"`
	GatewayRef string
	Method     string
	Code       string // raw result code of the provider
	Reason     string

	PayURL    string `json:"-"`
	RetryURL  string `json:"-"`
	ResultURL string `json:"-"`
	PaymentID *int64 `gorm:"index"`

	ExpiresAt   time.Time
	PaidAt      *time.Time
	NextCheckAt *time.Time `gorm:"index"`
	Attempts    int        `gorm:"not null;default:0"`
	Live        bool       `gorm:"not null;default:false"` // real money, not the provider's test mode
}

// ChargeCurrency is the only currency the redirect providers accept.
const ChargeCurrency = "VND"

// Collected converts a part of the price into the dong collected for it. Parts
// that add up to the whole price add up to the whole amount.
func (c *Checkout) Collected(part int64) int64 {
	n := new(big.Int).Mul(big.NewInt(part), big.NewInt(c.Amount))
	return n.Div(n, big.NewInt(c.Total)).Int64()
}

// Open reports an order that still waits for something to happen.
func (c *Checkout) Open() bool {
	return c.Status == CheckoutPending || c.Status == CheckoutPaid || c.Status == CheckoutRefundDue
}

type Refund struct {
	Model
	PaymentID  int64 `gorm:"index;not null"`
	Amount     int64 `gorm:"not null"`
	Reason     string
	IssuedBy   int64
	GatewayRef string
	// Unconfirmed is set until the provider confirms. The amount is already taken
	// from the page, so nobody can spend it while staff find out.
	Unconfirmed bool `gorm:"not null;default:false"`
}

type Dispute struct {
	Model
	PaymentID  int64 `gorm:"uniqueIndex;not null"`
	Payment    *Payment
	Reason     string `gorm:"not null"`
	Evidence   string
	Status     string `gorm:"index;not null;default:open"` // open | won | lost
	ResolvedAt *time.Time
}

// LedgerEntry is the append-only source of truth of creator balances.
type LedgerEntry struct {
	Model
	CreatorID   int64  `gorm:"index:idx_ledger,priority:1;not null"`
	Kind        string `gorm:"index;not null"` // earning | refund | dispute | payout | payout_reversal | adjustment
	Amount      int64  `gorm:"not null"`       // signed
	Currency    string `gorm:"size:3;not null"`
	PaymentID   *int64 `gorm:"index"`
	PayoutID    *int64 `gorm:"index"`
	Description string
	AvailableAt time.Time `gorm:"index:idx_ledger,priority:2"`
}

type PayoutMethod struct {
	Model
	CreatorID  int64  `gorm:"index;not null"`
	Kind       string `gorm:"not null"` // bank | paypal | payoneer | momo
	HolderName string `gorm:"not null"`
	BankName   string
	AccountEnc string `gorm:"not null" json:"-"`
	Last4      string
	IsDefault  bool `gorm:"not null;default:false"`
}

func (p PayoutMethod) Label() string {
	name := p.BankName
	if name == "" {
		name = map[string]string{"paypal": "PayPal", "payoneer": "Payoneer", "momo": "MoMo", "bank": "Ngân hàng"}[p.Kind]
	}
	return name + " •••• " + p.Last4
}

const (
	PayoutRequested  = "requested"
	PayoutProcessing = "processing"
	PayoutPaid       = "paid"
	PayoutFailed     = "failed"
)

type Payout struct {
	Model
	CreatorID   int64    `gorm:"index;not null"`
	Creator     *Creator `gorm:"foreignKey:CreatorID"`
	Amount      int64    `gorm:"not null"`
	Fee         int64    `gorm:"not null;default:0"`
	Currency    string   `gorm:"size:3;not null"`
	MethodID    int64
	MethodLabel string
	Status      string `gorm:"index;not null;default:requested"`
	Reference   string
	Note        string
	ProcessedBy *int64
	ProcessedAt *time.Time
	Automatic   bool `gorm:"not null;default:false"`
}

func (p Payout) Net() int64 { return p.Amount - p.Fee }

// Plan defines what the platform keeps from each payment.
type Plan struct {
	Model
	Code            string `gorm:"uniqueIndex;not null"`
	Name            string `gorm:"not null"`
	Description     string
	FeeBps          int   `gorm:"not null"`
	ProcessingBps   int   `gorm:"not null"`
	ProcessingFixed int64 `gorm:"not null;default:0"` // USD cents, converted per currency
	IsDefault       bool  `gorm:"not null;default:false"`
	Active          bool  `gorm:"not null"`
	Position        int   `gorm:"not null;default:0"`
}

type TaxRate struct {
	Model
	Country string `gorm:"uniqueIndex;size:2;not null"`
	Name    string `gorm:"not null"`
	RateBps int    `gorm:"not null"`
	Active  bool   `gorm:"not null"`
}
