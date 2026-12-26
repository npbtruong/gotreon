package domain

import "time"

// Conversation is a private thread between a page and one user.
type Conversation struct {
	Model
	CreatorID     int64    `gorm:"uniqueIndex:idx_conv;not null"`
	Creator       *Creator `gorm:"foreignKey:CreatorID"`
	UserID        int64    `gorm:"uniqueIndex:idx_conv;index;not null"`
	User          *User
	LastMessage   string
	LastAt        time.Time `gorm:"index"`
	UserUnread    int       `gorm:"not null;default:0"`
	CreatorUnread int       `gorm:"not null;default:0"`
}

type Message struct {
	Model
	ConversationID int64  `gorm:"index;not null"`
	SenderID       int64  `gorm:"not null"`
	FromCreator    bool   `gorm:"not null;default:false"`
	Body           string `gorm:"not null"`
	MediaID        *string
	Media          *Media
	BroadcastID    *int64 `gorm:"index"`
	DeletedAt      *time.Time
}

// Broadcast is one message sent to a whole audience segment.
type Broadcast struct {
	Model
	CreatorID  int64  `gorm:"index;not null"`
	AuthorID   int64  `gorm:"not null"`
	Audience   string `gorm:"not null"` // members | paid | free | tiers | former
	TierID     *int64
	Body       string `gorm:"not null"`
	Recipients int64  `gorm:"not null;default:0"`
}

// Chat is a group room of a creator community.
type Chat struct {
	Model
	CreatorID   int64    `gorm:"index;not null"`
	Creator     *Creator `gorm:"foreignKey:CreatorID"`
	Name        string   `gorm:"not null"`
	Description string
	Access      string `gorm:"not null;default:members"`
	Tiers       []Tier `gorm:"many2many:chat_tiers"`
	Position    int    `gorm:"not null;default:0"`
	SlowMode    int    `gorm:"not null;default:0"`     // seconds between messages
	ReadOnly    bool   `gorm:"not null;default:false"` // announcements
	Archived    bool   `gorm:"not null;default:false"`
	LastAt      *time.Time
	Unread      int64 `gorm:"-"`
}

// ChatMessage belongs to a chat room or to the live chat of a post.
type ChatMessage struct {
	Model
	ChatID    *int64 `gorm:"index"`
	PostID    *int64 `gorm:"index"`
	UserID    int64  `gorm:"index;not null"`
	User      *User
	ReplyToID *int64
	ReplyTo   *ChatMessage `gorm:"foreignKey:ReplyToID"`
	Body      string       `gorm:"not null"`
	MediaID   *string
	Media     *Media
	IsPinned  bool `gorm:"not null;default:false"`
	DeletedAt *time.Time
	Reactions []ReactionCount `gorm:"-"`
	ByCreator bool            `gorm:"-"`
}

type ReactionCount struct {
	MessageID int64
	Emoji     string
	Count     int64
	Mine      bool
}

type ChatReaction struct {
	MessageID int64  `gorm:"primaryKey"`
	UserID    int64  `gorm:"primaryKey"`
	Emoji     string `gorm:"primaryKey;size:16"`
}

// ChatReactions is the closed list of allowed reactions.
var ChatReactions = []string{"👍", "❤️", "😂", "🎉", "🔥", "👏"}

type ChatRead struct {
	ChatID   int64 `gorm:"primaryKey"`
	UserID   int64 `gorm:"primaryKey"`
	LastRead int64 `gorm:"not null;default:0"`
	Muted    bool  `gorm:"not null;default:false"`
}

// ChatBan silences a member in every chat and comment section of a page.
type ChatBan struct {
	Model
	CreatorID int64 `gorm:"uniqueIndex:idx_ban;not null"`
	UserID    int64 `gorm:"uniqueIndex:idx_ban;not null"`
	User      *User
	Until     *time.Time // nil = permanent
	Reason    string
}

// Notification stores a kind and its parameters; the text is rendered in the
// reader's language at display time.
type Notification struct {
	Model
	UserID  int64  `gorm:"index:idx_notif,priority:1;not null"`
	Kind    string `gorm:"not null"`
	ActorID *int64
	Actor   *User             `gorm:"foreignKey:ActorID"`
	Params  map[string]string `gorm:"serializer:json"`
	URL     string
	ReadAt  *time.Time `gorm:"index:idx_notif,priority:2"`
}

// NotificationKind describes a notification and its default channels.
type NotificationKind struct {
	Key, Group, Label, Text string
	Email                   bool
}

var NotificationKinds = []NotificationKind{
	{"new_post", "fan", "Bài viết mới", "{creator} vừa đăng “{title}”", true},
	{"post_live", "fan", "Phát trực tiếp", "{creator} đang phát trực tiếp: “{title}”", true},
	{"comment_reply", "fan", "Trả lời bình luận", "{actor} đã trả lời bình luận của bạn trong “{title}”", true},
	{"comment_loved", "fan", "Tác giả thả tim", "{creator} đã thả tim bình luận của bạn", false},
	{"new_message", "fan", "Tin nhắn mới", "{actor} đã gửi tin nhắn cho bạn", true},
	{"chat_mention", "fan", "Được nhắc tên", "{actor} đã nhắc đến bạn trong {title}", false},
	{"payment_failed", "billing", "Thanh toán thất bại", "Thanh toán cho {creator} không thành công. Hãy cập nhật thẻ của bạn.", true},
	{"payment_receipt", "billing", "Biên nhận", "Bạn đã thanh toán {amount} cho {creator}", true},
	{"renewal_due", "billing", "Đến hạn gia hạn", "Hãy thanh toán {amount} cho gói {creator} trước ngày {date} để giữ quyền lợi", true},
	{"membership_ending", "billing", "Sắp gia hạn hoặc kết thúc", "Gói thành viên của {creator} sẽ {title} vào {date}", true},
	{"refund", "billing", "Hoàn tiền", "Bạn được hoàn {amount} từ {creator}", true},
	{"gift_received", "fan", "Quà tặng", "{actor} đã tặng bạn gói thành viên của {creator}", true},
	{"new_member", "creator", "Thành viên mới", "{actor} vừa tham gia {title}", true},
	{"member_upgrade", "creator", "Đổi hạng", "{actor} đã chuyển sang {title}", false},
	{"member_cancel", "creator", "Huỷ gia hạn", "{actor} đã huỷ gia hạn {title}", true},
	{"new_comment", "creator", "Bình luận mới", "{actor} đã bình luận “{title}”", false},
	{"new_like", "creator", "Lượt thích", "{actor} thích “{title}”", false},
	{"new_sale", "creator", "Đơn bán lẻ", "{actor} đã mua “{title}” với giá {amount}", true},
	{"milestone", "creator", "Cột mốc", "Chúc mừng! Trang của bạn đã đạt {title}", true},
	{"goal_reached", "creator", "Đạt mục tiêu", "Mục tiêu “{title}” đã hoàn thành", true},
	{"collab_invite", "creator", "Lời mời hợp tác", "{creator} mời bạn đồng đăng “{title}”", true},
	{"payout", "creator", "Chi trả", "Khoản chi trả {amount} {title}", true},
	{"verification", "creator", "Xác minh", "Hồ sơ xác minh của bạn {title}", true},
	{"strike", "creator", "Cảnh cáo", "Trang của bạn nhận một cảnh cáo: {title}", true},
	{"support_reply", "account", "Hỗ trợ trả lời", "Bộ phận hỗ trợ đã trả lời yêu cầu “{title}”", true},
	{"report_result", "account", "Kết quả báo cáo", "Báo cáo của bạn đã được xử lý: {title}", false},
	{"security", "account", "Bảo mật", "{title}", true},
	{"announcement", "account", "Thông báo hệ thống", "{title}", false},
}

// EmailOptional reports whether users can turn off the emails of a kind. Links to sign
// in, invitations and security alerts always arrive.
func EmailOptional(key string) bool { return key != "security" && NotificationKindOf(key).Email }

// NotificationKindOf looks up the description of a kind.
func NotificationKindOf(key string) NotificationKind {
	for _, k := range NotificationKinds {
		if k.Key == key {
			return k
		}
	}
	return NotificationKind{Key: key, Text: "{title}"}
}
