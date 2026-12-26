package domain

import "time"

const (
	PostText       = "text"
	PostImage      = "image"
	PostVideo      = "video"
	PostAudio      = "audio"
	PostLink       = "link"
	PostPoll       = "poll"
	PostLivestream = "livestream"
	PostQuip       = "quip" // short public post
)

var PostKinds = []PermissionInfo{
	{PostText, "Bài viết"}, {PostImage, "Hình ảnh"}, {PostVideo, "Video"}, {PostAudio, "Âm thanh / Podcast"},
	{PostLink, "Liên kết"}, {PostPoll, "Bình chọn"}, {PostLivestream, "Phát trực tiếp"},
}

type PostStatus string

const (
	PostDraft     PostStatus = "draft"
	PostScheduled PostStatus = "scheduled"
	PostPublished PostStatus = "published"
	PostRemoved   PostStatus = "removed" // taken down by staff
)

type Post struct {
	Model
	CreatorID int64    `gorm:"index:idx_post_feed,priority:1;not null" json:"creator_id"`
	Creator   *Creator `json:"-"`
	AuthorID  int64    `gorm:"not null" json:"-"`
	Kind      string   `gorm:"index;not null" json:"kind"`
	Title     string   `json:"title"`
	BodyHTML  string   `json:"body_html,omitempty"`
	Teaser    string   `json:"teaser"` // always public
	CoverURL  string   `json:"cover_url"`
	EmbedURL  string   `json:"embed_url,omitempty"`

	Status        PostStatus `gorm:"index:idx_post_feed,priority:2;not null;default:draft" json:"status"`
	Access        string     `gorm:"not null;default:public" json:"access"`
	PriceMinor    int64      `gorm:"not null;default:0" json:"price_minor"` // >0: sold individually
	PublishAt     *time.Time `gorm:"index" json:"publish_at"`
	PublishedAt   *time.Time `gorm:"index:idx_post_feed,priority:3" json:"published_at"`
	PublicAt      *time.Time `json:"public_at"` // early access ends, post becomes public
	IsDrop        bool       `gorm:"not null;default:false" json:"is_drop"`
	IsPinned      bool       `gorm:"not null;default:false" json:"is_pinned"`
	IsAdult       bool       `gorm:"index;not null;default:false" json:"is_adult"`
	AllowComments bool       `gorm:"not null" json:"-"`
	EmailMembers  bool       `gorm:"not null" json:"-"`
	NotifiedAt    *time.Time `json:"-"`

	Season   int    `gorm:"not null;default:0" json:"season"`
	Episode  int    `gorm:"not null;default:0" json:"episode"`
	Duration int    `gorm:"not null;default:0" json:"duration"`
	ImportID string `gorm:"index" json:"-"`

	NicheID      *int64 `gorm:"index" json:"-"`
	Niche        *Niche `json:"-"`
	SourcePostID *int64 `json:"-"` // quip quoting a longer post
	SourcePost   *Post  `json:"-"`

	LikeCount    int64 `gorm:"not null;default:0" json:"like_count"`
	CommentCount int64 `gorm:"not null;default:0" json:"comment_count"`
	ViewCount    int64 `gorm:"not null;default:0" json:"view_count"`

	Tiers         []Tier             `gorm:"many2many:post_tiers" json:"-"`
	Tags          []Tag              `gorm:"many2many:post_tags" json:"-"`
	Media         []PostMedia        `json:"-"`
	Collaborators []PostCollaborator `json:"-"`
	Poll          *Poll              `json:"-"`
	Live          *Livestream        `json:"-"`
}

func (p *Post) ByRole(role string) []PostMedia {
	out := []PostMedia{}
	for _, m := range p.Media {
		if m.Role == role && m.Media != nil {
			out = append(out, m)
		}
	}
	return out
}
func (p *Post) Gallery() []PostMedia     { return p.ByRole("main") }
func (p *Post) Attachments() []PostMedia { return p.ByRole("attachment") }
func (p *Post) Previews() []PostMedia    { return p.ByRole("preview") }

// IsPublicNow reports whether everybody may read the post.
func (p *Post) IsPublicNow(now time.Time) bool {
	return p.Access == AccessPublic || (p.PublicAt != nil && !p.PublicAt.After(now))
}

// Upcoming reports whether the post is a drop that is still counting down.
func (p *Post) Upcoming(now time.Time) bool {
	return p.IsDrop && p.Status == PostScheduled && p.PublishAt != nil && p.PublishAt.After(now)
}

// Viewer is everything the access policy needs to know about a reader.
type Viewer struct {
	User       *User
	Membership *Membership
	Manages    bool // owner or team member of the page
	Moderates  bool // staff with content permission
	Purchased  bool
}

// CanView is the single access rule for post bodies and media.
func (p *Post) CanView(v Viewer, now time.Time) bool {
	if v.Manages || v.Moderates {
		return true
	}
	if p.Status != PostPublished {
		return false
	}
	if v.Membership != nil && v.Membership.IsBlocked {
		return false
	}
	if p.IsPublicNow(now) || v.Purchased {
		return true
	}
	return AudienceAllows(p.Access, p.Tiers, v.Membership)
}

// AudienceAllows applies an audience rule to a membership.
func AudienceAllows(access string, tiers []Tier, m *Membership) bool {
	switch access {
	case AccessPublic:
		return m == nil || !m.IsBlocked
	case AccessMembers:
		return m.Live()
	case AccessPaid:
		return m.HasPaidAccess()
	case AccessTiers:
		if !m.HasPaidAccess() {
			return false
		}
		for _, t := range tiers {
			if t.ID == *m.TierID {
				return true
			}
		}
	}
	return false
}

type PostMedia struct {
	PostID   int64  `gorm:"primaryKey"`
	MediaID  string `gorm:"primaryKey"`
	Media    *Media
	Role     string `gorm:"not null;default:main"` // main | attachment | preview
	Position int    `gorm:"not null;default:0"`
}

type PostCollaborator struct {
	Model
	PostID    int64    `gorm:"uniqueIndex:idx_collab;not null"`
	Post      *Post    `gorm:"foreignKey:PostID"`
	CreatorID int64    `gorm:"uniqueIndex:idx_collab;index;not null"`
	Creator   *Creator `gorm:"foreignKey:CreatorID"`
	Status    string   `gorm:"not null;default:pending"` // pending | accepted | declined
}

type Tag struct {
	Model
	Slug string `gorm:"uniqueIndex;not null"`
	Name string `gorm:"not null"`
}

type Media struct {
	ID           string    `gorm:"primaryKey;size:36" json:"id"`
	CreatedAt    time.Time `gorm:"index" json:"created_at"`
	UserID       int64     `gorm:"index;not null" json:"-"`
	CreatorID    *int64    `gorm:"index" json:"-"`
	Kind         string    `gorm:"index;not null" json:"kind"` // image | video | audio | file
	Name         string    `gorm:"not null" json:"name"`
	Mime         string    `gorm:"not null" json:"mime"`
	Size         int64     `gorm:"not null" json:"size"`
	Path         string    `gorm:"not null" json:"-"`
	PosterPath   string    `json:"-"`
	CaptionsPath string    `json:"-"`
	Width        int       `json:"width"`
	Height       int       `json:"height"`
	Duration     int       `json:"duration"`
	Alt          string    `json:"alt"`
	IsPublic     bool      `gorm:"not null;default:false" json:"-"`
}

type Collection struct {
	Model
	CreatorID   int64    `gorm:"index;not null"`
	Creator     *Creator `gorm:"foreignKey:CreatorID"`
	Title       string   `gorm:"not null"`
	Description string
	CoverURL    string
	Position    int   `gorm:"not null;default:0"`
	IsPublished bool  `gorm:"not null"`
	PostCount   int64 `gorm:"-"`
}

type CollectionPost struct {
	CollectionID int64 `gorm:"primaryKey"`
	PostID       int64 `gorm:"primaryKey;index"`
	Position     int   `gorm:"not null;default:0"`
}

type Poll struct {
	Model
	PostID      int64 `gorm:"uniqueIndex;not null"`
	MultiChoice bool  `gorm:"not null;default:false"`
	EndsAt      *time.Time
	Options     []PollOption
}

func (p *Poll) Closed(now time.Time) bool { return p.EndsAt != nil && !p.EndsAt.After(now) }
func (p *Poll) Total() (n int64) {
	for _, o := range p.Options {
		n += o.VoteCount
	}
	return
}

type PollOption struct {
	Model
	PollID    int64  `gorm:"index;not null"`
	Label     string `gorm:"not null"`
	Position  int    `gorm:"not null;default:0"`
	VoteCount int64  `gorm:"not null;default:0"`
}

type PollVote struct {
	PollID    int64 `gorm:"primaryKey"`
	OptionID  int64 `gorm:"primaryKey"`
	UserID    int64 `gorm:"primaryKey"`
	CreatedAt time.Time
}

const (
	LiveScheduled = "scheduled"
	LiveOnAir     = "live"
	LiveEnded     = "ended"
)

// Livestream extends a post of kind livestream. Tickets reuse Post.PriceMinor.
type Livestream struct {
	Model
	PostID      int64 `gorm:"uniqueIndex;not null"`
	StartsAt    time.Time
	Status      string `gorm:"index;not null;default:scheduled"`
	StreamURL   string
	ReplayURL   string
	QAEnabled   bool `gorm:"not null"`
	ChatEnabled bool `gorm:"not null"`
	StartedAt   *time.Time
	EndedAt     *time.Time
	PeakViewers int64 `gorm:"not null;default:0"`
}

type LiveQuestion struct {
	Model
	PostID   int64 `gorm:"index;not null"`
	UserID   int64 `gorm:"not null"`
	User     *User
	Body     string `gorm:"not null"`
	Votes    int64  `gorm:"not null;default:0"`
	Answered bool   `gorm:"not null;default:false"`
}

type LiveQuestionVote struct {
	QuestionID int64 `gorm:"primaryKey"`
	UserID     int64 `gorm:"primaryKey"`
}

type Comment struct {
	Model
	PostID    int64 `gorm:"index;not null"`
	Post      *Post
	UserID    int64 `gorm:"index;not null"`
	User      *User
	ParentID  *int64 `gorm:"index"`
	Body      string `gorm:"not null"`
	LikeCount int64  `gorm:"not null;default:0"`
	IsPinned  bool   `gorm:"not null;default:false"`
	Loved     bool   `gorm:"not null;default:false"`         // hearted by the creator
	Status    string `gorm:"index;not null;default:visible"` // visible | held | removed
	EditedAt  *time.Time
	Replies   []Comment `gorm:"-"`
	Liked     bool      `gorm:"-"`
	ByCreator bool      `gorm:"-"`
	Tier      string    `gorm:"-"`
}

type Like struct {
	UserID     int64  `gorm:"primaryKey"`
	TargetType string `gorm:"primaryKey;size:16"` // post | comment
	TargetID   int64  `gorm:"primaryKey"`
	CreatedAt  time.Time
}

type Bookmark struct {
	UserID    int64 `gorm:"primaryKey"`
	PostID    int64 `gorm:"primaryKey"`
	CreatedAt time.Time
}

// Boost is a creator recommending somebody else's post to their own audience.
type Boost struct {
	CreatorID int64 `gorm:"primaryKey"`
	PostID    int64 `gorm:"primaryKey;index"`
	CreatedAt time.Time
	Creator   *Creator
}

// PageView feeds traffic insights. One row per visitor, target and day.
type PageView struct {
	ID        int64     `gorm:"primaryKey"`
	CreatedAt time.Time `gorm:"index"`
	Day       string    `gorm:"uniqueIndex:idx_view,priority:4;size:10;not null"`
	CreatorID int64     `gorm:"uniqueIndex:idx_view,priority:1;not null"`
	PostID    int64     `gorm:"uniqueIndex:idx_view,priority:2;not null;default:0"`
	Visitor   string    `gorm:"uniqueIndex:idx_view,priority:3;not null"`
	Source    string    `gorm:"not null;default:direct"`
}

// Progress remembers where a user stopped listening or watching.
type Progress struct {
	UserID    int64 `gorm:"primaryKey"`
	PostID    int64 `gorm:"primaryKey"`
	Post      *Post
	Seconds   int       `gorm:"not null;default:0"`
	Total     int       `gorm:"not null;default:0"`
	UpdatedAt time.Time `gorm:"index"`
}

func (p Progress) Percent() int {
	if p.Total <= 0 {
		return 0
	}
	return min(100, p.Seconds*100/p.Total)
}

// Niche is a topic community where members of any page can meet.
type Niche struct {
	Model
	Slug        string `gorm:"uniqueIndex;not null"`
	Name        string `gorm:"not null"`
	Description string
	CoverURL    string
	Rules       string
	CategoryID  *int64
	Category    *Category
	CreatedBy   int64
	Status      string `gorm:"index;not null;default:active"` // pending | active | hidden
	MemberCount int64  `gorm:"not null;default:0"`
	PostCount   int64  `gorm:"not null;default:0"`
}

type NicheMember struct {
	NicheID   int64  `gorm:"primaryKey"`
	UserID    int64  `gorm:"primaryKey;index"`
	Role      string `gorm:"not null;default:member"` // member | moderator
	CreatedAt time.Time
}
