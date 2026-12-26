package domain

import (
	"slices"
	"strings"
	"time"
)

type CreatorStatus string

const (
	CreatorDraft     CreatorStatus = "draft"
	CreatorPublished CreatorStatus = "published"
	CreatorSuspended CreatorStatus = "suspended"
)

// Audience values shared by posts, chats and comment policies.
const (
	AccessPublic  = "public"
	AccessMembers = "members" // any member, free included
	AccessPaid    = "paid"
	AccessTiers   = "tiers"
	AccessNone    = "none" // only one-time buyers (posts) / nobody (comments)
)

// Creator is a creator page (a "campaign").
type Creator struct {
	Model
	UserID      int64  `gorm:"uniqueIndex;not null" json:"-"`
	User        *User  `json:"-"`
	Slug        string `gorm:"uniqueIndex;not null" json:"slug"`
	Name        string `gorm:"not null" json:"name"`
	Tagline     string `json:"tagline"`
	AboutHTML   string `json:"about_html"`
	AvatarURL   string `json:"avatar_url"`
	CoverURL    string `json:"cover_url"`
	IntroVideo  string `json:"intro_video"`
	AccentColor string `gorm:"not null;default:#176B55" json:"accent_color"`
	Layout      string `gorm:"not null;default:grid" json:"-"` // grid | list
	Currency    string `gorm:"size:3;not null;default:USD" json:"currency"`
	Country     string `gorm:"size:2;default:VN" json:"-"`

	CategoryID *int64    `gorm:"index" json:"-"`
	Category   *Category `json:"-"`
	Tags       []string  `gorm:"serializer:json" json:"tags"`

	Status       CreatorStatus `gorm:"index;not null;default:draft" json:"status"`
	StatusReason string        `json:"-"`
	PublishedAt  *time.Time    `json:"published_at"`
	IsVerified   bool          `gorm:"not null;default:false" json:"is_verified"`
	IsFeatured   bool          `gorm:"index;not null;default:false" json:"-"`
	IsAdult      bool          `gorm:"index;not null;default:false" json:"is_adult"`

	ShowMemberCount bool     `gorm:"not null" json:"-"`
	ShowEarnings    bool     `gorm:"not null;default:false" json:"-"`
	CommentPolicy   string   `gorm:"not null;default:members" json:"-"` // public|members|paid|none
	MessagePolicy   string   `gorm:"not null;default:members" json:"-"` // public|members|paid|none
	BlockedWords    []string `gorm:"serializer:json" json:"-"`
	HoldLinks       bool     `gorm:"not null" json:"-"`
	AllowGifts      bool     `gorm:"not null" json:"-"`
	AllowDiscovery  bool     `gorm:"not null" json:"-"`
	WelcomeMessage  string   `json:"-"`

	PlanID          *int64     `json:"-"`
	Plan            *Plan      `json:"-"`
	BillingPausedTo *time.Time `json:"-"`
	AutoPayout      bool       `gorm:"not null;default:false" json:"-"`

	MemberCount int64 `gorm:"not null;default:0" json:"member_count"`
	PaidCount   int64 `gorm:"not null;default:0" json:"paid_member_count"`
	PostCount   int64 `gorm:"not null;default:0" json:"post_count"`

	Tiers []Tier        `json:"-"`
	Links []CreatorLink `json:"-"`
}

func (c *Creator) URL() string       { return "/" + c.Slug }
func (c *Creator) Initials() string  { return Initials(c.Name) }
func (c *Creator) IsPublished() bool { return c != nil && c.Status == CreatorPublished }

// BillingPaused reports whether the creator has paused charging every member.
func (c *Creator) BillingPaused(now time.Time) bool {
	return c.BillingPausedTo != nil && c.BillingPausedTo.After(now)
}

// reservedSlugs can never be used as page addresses because creators live at /:slug.
var reservedSlugs = []string{"admin", "studio", "api", "static", "media", "login", "logout", "register", "explore",
	"search", "home", "library", "messages", "chats", "notifications", "settings", "checkout", "help", "about", "pricing", "terms",
	"privacy", "p", "u", "c", "rss", "niches", "gift", "gifts", "auth", "oauth", "widget", "healthz", "robots.txt", "sitemap.xml",
	"create", "start", "support", "developers", "favicon.ico", "manifest.webmanifest", "shop", "collections", "live", "invite", "news", "guidelines", "locale", "r", "report", "quips",
	"events", "forgot-password", "reset-password", "comments", "message", "uploads", "chat-messages", "impersonation", "pay", "orders"}

// ValidSlug validates page addresses and usernames.
func ValidSlug(s string) bool {
	if len(s) < 3 || len(s) > 40 || slices.Contains(reservedSlugs, s) {
		return false
	}
	for i, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || (r == '-' || r == '_') && i > 0 && i < len(s)-1) {
			return false
		}
	}
	return true
}

// Slugify turns any (Vietnamese) text into an ASCII slug.
func Slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(StripDiacritics(s)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

type CreatorLink struct {
	Model
	CreatorID int64  `gorm:"index;not null"`
	Label     string `gorm:"not null"`
	URL       string `gorm:"not null"`
	Position  int    `gorm:"not null;default:0"`
}

// Team roles, from most to least privileged.
const (
	TeamAdmin     = "admin"
	TeamEditor    = "editor"
	TeamModerator = "moderator"
	TeamAnalyst   = "analyst"
)

// Studio capabilities checked by the studio middleware.
const (
	CapContent   = "content"
	CapCommunity = "community"
	CapAudience  = "audience"
	CapInsights  = "insights"
	CapMoney     = "money"
	CapSettings  = "settings"
)

var teamCaps = map[string][]string{
	TeamAdmin:     {CapContent, CapCommunity, CapAudience, CapInsights, CapMoney, CapSettings},
	TeamEditor:    {CapContent, CapCommunity, CapInsights},
	TeamModerator: {CapCommunity},
	TeamAnalyst:   {CapInsights, CapAudience},
}

// TeamCan reports whether a team role includes a capability.
func TeamCan(role, capability string) bool { return slices.Contains(teamCaps[role], capability) }

type CreatorTeamMember struct {
	Model
	CreatorID  int64    `gorm:"index;not null"`
	Creator    *Creator `gorm:"foreignKey:CreatorID"`
	UserID     *int64   `gorm:"index"`
	User       *User
	Email      string `gorm:"not null"`
	Role       string `gorm:"not null"`
	TokenHash  string `gorm:"index"`
	AcceptedAt *time.Time
}

type Category struct {
	Model
	Slug        string `gorm:"uniqueIndex;not null"`
	Name        string `gorm:"not null"`
	Icon        string `gorm:"not null;default:sparkles"`
	Description string
	Position    int  `gorm:"not null;default:0"`
	Active      bool `gorm:"not null"`
}

type CreatorRecommendation struct {
	Model
	CreatorID     int64    `gorm:"uniqueIndex:idx_reco;not null"`
	RecommendedID int64    `gorm:"uniqueIndex:idx_reco;not null"`
	Recommended   *Creator `gorm:"foreignKey:RecommendedID"`
	Note          string
}

type Goal struct {
	Model
	CreatorID   int64  `gorm:"index;not null"`
	Kind        string `gorm:"not null"` // members | paid_members | monthly_earnings | posts
	Title       string `gorm:"not null"`
	Description string
	Target      int64 `gorm:"not null"`
	ReachedAt   *time.Time
	Current     int64 `gorm:"-"`
}

func (g Goal) Progress() int {
	if g.Target <= 0 {
		return 0
	}
	return int(min(100, g.Current*100/g.Target))
}

// Milestone is a one-off celebration of community growth.
type Milestone struct {
	Model
	CreatorID int64  `gorm:"uniqueIndex:idx_milestone;not null"`
	Kind      string `gorm:"uniqueIndex:idx_milestone;not null"` // members | paid_members | posts
	Value     int64  `gorm:"uniqueIndex:idx_milestone;not null"`
}

// Verification is an identity (KYC) or tax form submission.
type Verification struct {
	Model
	CreatorID  int64    `gorm:"index;not null"`
	Creator    *Creator `gorm:"foreignKey:CreatorID"`
	Kind       string   `gorm:"index;not null"` // identity | tax
	LegalName  string   `gorm:"not null"`
	EntityType string   // individual | business
	Country    string   `gorm:"size:2"`
	TaxForm    string   // w9 | w8ben | vn_mst
	SecretEnc  string   // encrypted document / tax number
	Last4      string
	DocumentID string // media uuid
	Status     string `gorm:"index;not null;default:pending"` // pending | approved | rejected
	Note       string
	ReviewedBy *int64
	ReviewedAt *time.Time
}

// Referral tracks creators invited by existing users.
type Referral struct {
	Model
	ReferrerID int64  `gorm:"index;not null"`
	UserID     int64  `gorm:"uniqueIndex;not null"`
	User       *User  `gorm:"foreignKey:UserID"`
	Status     string `gorm:"not null;default:joined"` // joined | qualified | rewarded
	RewardedAt *time.Time
}
