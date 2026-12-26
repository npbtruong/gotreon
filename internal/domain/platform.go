package domain

import "time"

// Setting is a platform-wide key/value editable by staff.
type Setting struct {
	Key       string `gorm:"primaryKey"`
	Value     string
	UpdatedAt time.Time
}

type FeatureFlag struct {
	Key         string `gorm:"primaryKey"`
	Description string
	Enabled     bool `gorm:"not null"`
	Rollout     int  `gorm:"not null"` // percentage of users
	UpdatedAt   time.Time
}

// Feature flag keys.
const (
	FlagChats      = "chats"
	FlagShop       = "shop"
	FlagLive       = "livestreams"
	FlagNiches     = "niches"
	FlagGifts      = "gifts"
	FlagQuips      = "quips"
	FlagAPI        = "public_api"
	FlagAutomation = "automations"
)

// Article is a CMS entry: help centre, static page or news.
type Article struct {
	Model
	Kind      string `gorm:"index;not null"` // help | page | news
	Slug      string `gorm:"uniqueIndex;not null"`
	Title     string `gorm:"not null"`
	Section   string `gorm:"index"`
	Excerpt   string
	BodyHTML  string
	Published bool `gorm:"index;not null;default:false"`
	Position  int  `gorm:"not null;default:0"`
	AuthorID  int64
	Helpful   int64 `gorm:"not null;default:0"`
	Unhelpful int64 `gorm:"not null;default:0"`
}

type Announcement struct {
	Model
	Title    string `gorm:"not null"`
	Body     string
	TitleEN  string // empty: readers of English see the original
	BodyEN   string
	LinkURL  string
	Audience string `gorm:"not null;default:all"`  // all | creators | fans
	Level    string `gorm:"not null;default:info"` // info | warning | success
	StartsAt time.Time
	EndsAt   *time.Time
	Active   bool `gorm:"not null"`
}

// In returns the notice in the language of the reader.
func (a Announcement) In(locale string) Announcement {
	if locale == "en" && a.TitleEN != "" {
		a.Title, a.Body = a.TitleEN, a.BodyEN
	}
	return a
}

type EmailTemplate struct {
	Key       string `gorm:"primaryKey"`
	Name      string `gorm:"not null"`
	Subject   string `gorm:"not null"`
	Body      string `gorm:"not null"` // plain text with {placeholders}
	UpdatedAt time.Time
}

// Email is a row of the transactional outbox.
type Email struct {
	Model
	To       string    `gorm:"column:recipient;not null"`
	Subject  string    `gorm:"not null"`
	HTML     string    `gorm:"not null"`
	Kind     string    `gorm:"index"`
	Status   string    `gorm:"index:idx_email_queue,priority:1;not null;default:queued"` // queued | sent | failed
	Attempts int       `gorm:"not null;default:0"`
	NextAt   time.Time `gorm:"index:idx_email_queue,priority:2"`
	SentAt   *time.Time
	Error    string
}

type JobRun struct {
	Model
	Name     string `gorm:"index;not null"`
	Status   string `gorm:"not null"` // ok | failed
	Affected int
	Millis   int64
	Error    string
}

// --- Developer platform -----------------------------------------------------

type OAuthClient struct {
	Model
	UserID       int64 `gorm:"index;not null"`
	User         *User
	Name         string `gorm:"not null"`
	Description  string
	ClientID     string   `gorm:"uniqueIndex;not null"`
	SecretHash   string   `gorm:"not null" json:"-"`
	RedirectURIs []string `gorm:"serializer:json"`
	Active       bool     `gorm:"not null"`
}

type OAuthCode struct {
	Model
	CodeHash      string   `gorm:"uniqueIndex;not null"`
	ClientID      int64    `gorm:"index;not null"`
	UserID        int64    `gorm:"not null"`
	Scopes        []string `gorm:"serializer:json"`
	RedirectURI   string
	CodeChallenge string
	ExpiresAt     time.Time
	UsedAt        *time.Time
}

// APIToken is a personal access token or an OAuth access/refresh pair.
type APIToken struct {
	Model
	UserID      int64 `gorm:"index;not null"`
	User        *User
	ClientID    *int64 `gorm:"index"`
	Client      *OAuthClient
	Name        string
	Prefix      string
	TokenHash   string   `gorm:"uniqueIndex;not null" json:"-"`
	RefreshHash string   `gorm:"index" json:"-"`
	Scopes      []string `gorm:"serializer:json"`
	ExpiresAt   *time.Time
	LastUsedAt  *time.Time
	RevokedAt   *time.Time
}

var APIScopes = []PermissionInfo{
	{"identity", "Xem hồ sơ của bạn"}, {"identity.email", "Xem email của bạn"}, {"identity.memberships", "Xem các gói bạn đang tham gia"},
	{"campaigns", "Xem trang sáng tạo và hạng thành viên"}, {"campaigns.members", "Xem danh sách thành viên"},
	{"campaigns.posts", "Xem bài viết"}, {"w:campaigns.webhook", "Quản lý webhook"},
}

const (
	HookMemberCreate = "members:create"
	HookMemberUpdate = "members:update"
	HookMemberDelete = "members:delete"
	HookPostPublish  = "posts:publish"
	HookPostUpdate   = "posts:update"
	HookPostDelete   = "posts:delete"
	HookSale         = "purchases:create"
)

var WebhookEvents = []PermissionInfo{
	{HookMemberCreate, "Thành viên mới"}, {HookMemberUpdate, "Thành viên thay đổi"}, {HookMemberDelete, "Thành viên rời đi"},
	{HookPostPublish, "Đăng bài"}, {HookPostUpdate, "Sửa bài"}, {HookPostDelete, "Xoá bài"}, {HookSale, "Bán lẻ thành công"},
}

// Webhook sends signed JSON to an address of the page owner.
type Webhook struct {
	Model
	CreatorID int64    `gorm:"index;not null"`
	URL       string   `gorm:"not null"`
	Events    []string `gorm:"serializer:json"`
	SecretEnc string   `json:"-"`
	Active    bool     `gorm:"not null"`
	Failures  int      `gorm:"not null;default:0"`
}

type WebhookDelivery struct {
	Model
	WebhookID int64 `gorm:"index;not null"`
	Webhook   *Webhook
	Event     string `gorm:"not null"`
	Payload   string `gorm:"not null"`
	Status    string `gorm:"index:idx_hook_queue,priority:1;not null;default:queued"` // queued | ok | failed
	Code      int
	Attempts  int       `gorm:"not null;default:0"`
	NextAt    time.Time `gorm:"index:idx_hook_queue,priority:2"`
	Error     string
}

// FeedToken authorises a private podcast RSS feed.
type FeedToken struct {
	Model
	UserID    int64  `gorm:"uniqueIndex:idx_feed;not null"`
	CreatorID int64  `gorm:"uniqueIndex:idx_feed;not null"`
	Token     string `gorm:"uniqueIndex;not null"`
}

// AllModels lists every table. The schema generator and drift test rely on it.
func AllModels() []any {
	return []any{
		&StaffRole{}, &User{}, &UserIdentity{}, &Session{}, &AuthToken{}, &UserBlock{}, &Address{}, &PrivacyRequest{},
		&Category{}, &Plan{}, &Creator{}, &CreatorLink{}, &CreatorTeamMember{}, &CreatorRecommendation{}, &Goal{}, &Milestone{}, &Verification{}, &Referral{},
		&Benefit{}, &Tier{}, &PaymentMethod{}, &Promotion{}, &PromotionRedemption{}, &Membership{}, &MembershipEvent{}, &ExitSurvey{}, &Segment{}, &BenefitDelivery{},
		&Automation{}, &AutomationRun{},
		&Media{}, &Tag{}, &Niche{}, &NicheMember{}, &Post{}, &PostMedia{}, &PostCollaborator{}, &Collection{}, &CollectionPost{}, &Poll{}, &PollOption{}, &PollVote{},
		&Livestream{}, &LiveQuestion{}, &LiveQuestionVote{}, &Comment{}, &Like{}, &Bookmark{}, &Boost{}, &PageView{}, &Progress{},
		&Conversation{}, &Broadcast{}, &Message{}, &Chat{}, &ChatMessage{}, &ChatReaction{}, &ChatRead{}, &ChatBan{}, &Notification{},
		&Payment{}, &Refund{}, &Dispute{}, &LedgerEntry{}, &PayoutMethod{}, &Payout{}, &Product{}, &Purchase{}, &Gift{}, &Currency{}, &TaxRate{},
		&AuditLog{}, &Report{}, &Strike{}, &BlockedTerm{}, &SupportTicket{}, &TicketMessage{},
		&Setting{}, &FeatureFlag{}, &Article{}, &Announcement{}, &EmailTemplate{}, &Email{}, &JobRun{},
		&OAuthClient{}, &OAuthCode{}, &APIToken{}, &Webhook{}, &WebhookDelivery{}, &FeedToken{},
	}
}
