package domain

import "time"

// Staff permissions. A role is just a named list of these.
const (
	PermAll        = "*"
	PermDashboard  = "dashboard.view"
	PermUsers      = "users.manage"
	PermCreators   = "creators.manage"
	PermContent    = "content.moderate"
	PermReports    = "reports.manage"
	PermFinance    = "finance.view"
	PermRefunds    = "finance.refund"
	PermPayouts    = "payouts.manage"
	PermVerify     = "verifications.manage"
	PermSupport    = "support.manage"
	PermCMS        = "cms.manage"
	PermMarketing  = "marketing.manage"
	PermSettings   = "settings.manage"
	PermStaff      = "staff.manage"
	PermDevelopers = "developers.manage"
	PermAudit      = "audit.view"
)

// PermissionInfo describes a permission in the role editor.
type PermissionInfo struct{ Key, Label string }

var AllPermissions = []PermissionInfo{
	{PermDashboard, "Xem tổng quan"}, {PermUsers, "Quản lý người dùng"}, {PermCreators, "Quản lý nhà sáng tạo"},
	{PermContent, "Kiểm duyệt nội dung"}, {PermReports, "Xử lý báo cáo vi phạm"}, {PermFinance, "Xem giao dịch"},
	{PermRefunds, "Hoàn tiền và khiếu nại"}, {PermPayouts, "Duyệt chi trả"}, {PermVerify, "Duyệt xác minh và thuế"},
	{PermSupport, "Hỗ trợ khách hàng"}, {PermCMS, "Quản lý bài viết trợ giúp"}, {PermMarketing, "Thông báo và nổi bật"},
	{PermSettings, "Cấu hình hệ thống"}, {PermStaff, "Quản lý nhân sự"}, {PermDevelopers, "Quản lý ứng dụng API"}, {PermAudit, "Xem nhật ký"},
}

// adminPages is the first page of each part of the admin menu, in the order of the menu.
var adminPages = []struct{ perm, path string }{
	{PermDashboard, "/admin"}, {PermUsers, "/admin/users"}, {PermCreators, "/admin/creators"}, {PermVerify, "/admin/verifications"},
	{PermReports, "/admin/reports"}, {PermContent, "/admin/content"}, {PermSupport, "/admin/tickets"}, {PermFinance, "/admin/payments"},
	{PermPayouts, "/admin/payouts"}, {PermMarketing, "/admin/announcements"}, {PermCMS, "/admin/articles"}, {PermSettings, "/admin/settings"},
	{PermStaff, "/admin/staff"}, {PermDevelopers, "/admin/clients"}, {PermAudit, "/admin/audit"},
}

// AdminHome is where a staff member enters the admin area: the overview, or the first
// page of the menu if the role does not include it.
func (u *User) AdminHome() string {
	for _, page := range adminPages {
		if u.Can(page.perm) {
			return page.path
		}
	}
	return "/admin"
}

type StaffRole struct {
	Model
	Name        string `gorm:"uniqueIndex;not null"`
	Description string
	Permissions []string `gorm:"serializer:json"`
	IsSystem    bool     `gorm:"not null;default:false"`
}

// AuditLog records every privileged action. Rows are append-only.
type AuditLog struct {
	Model
	ActorID    *int64 `gorm:"index"`
	Actor      *User  `gorm:"foreignKey:ActorID"`
	Action     string `gorm:"index;not null"`
	TargetType string `gorm:"index:idx_audit_target"`
	TargetID   int64  `gorm:"index:idx_audit_target"`
	Detail     string
	IP         string
}

type ReportStatus string

const (
	ReportOpen      ReportStatus = "open"
	ReportActioned  ReportStatus = "actioned"
	ReportDismissed ReportStatus = "dismissed"
)

// Report is a user complaint about a piece of content or an account.
type Report struct {
	Model
	ReporterID *int64 `gorm:"index"`
	Reporter   *User  `gorm:"foreignKey:ReporterID"`
	TargetType string `gorm:"index:idx_report_target;not null"` // post, comment, creator, user, chat_message, message, product
	TargetID   int64  `gorm:"index:idx_report_target;not null"`
	CreatorID  *int64 `gorm:"index"`
	Reason     string `gorm:"not null"`
	Details    string
	Excerpt    string
	URL        string
	Status     ReportStatus `gorm:"index;not null;default:open"`
	Resolution string
	HandledBy  *int64
	Handler    *User `gorm:"foreignKey:HandledBy"`
	HandledAt  *time.Time
}

var ReportReasons = []PermissionInfo{
	{"spam", "Spam hoặc lừa đảo"}, {"harassment", "Quấy rối, bắt nạt"}, {"hate", "Ngôn từ thù ghét"},
	{"sexual", "Nội dung tình dục không gắn nhãn"}, {"violence", "Bạo lực hoặc nguy hiểm"}, {"minor", "Gây hại cho trẻ em"},
	{"copyright", "Vi phạm bản quyền"}, {"impersonation", "Mạo danh"}, {"fraud", "Không giao quyền lợi đã hứa"}, {"other", "Lý do khác"},
}

// Strike is a formal warning against a creator. It can be appealed once.
type Strike struct {
	Model
	CreatorID    int64    `gorm:"index;not null"`
	Creator      *Creator `gorm:"foreignKey:CreatorID"`
	ReportID     *int64
	Reason       string `gorm:"not null"`
	IssuedBy     int64
	ExpiresAt    time.Time
	AppealText   string
	AppealStatus string // "", pending, accepted, rejected
	AppealReply  string
}

func (s Strike) Active() bool { return s.AppealStatus != "accepted" && s.ExpiresAt.After(Now()) }

// BlockedTerm is a platform-wide auto-moderation rule.
type BlockedTerm struct {
	Model
	Term   string `gorm:"uniqueIndex;not null"`
	Action string `gorm:"not null;default:hold"` // hold | reject
}

type TicketStatus string

const (
	TicketOpen    TicketStatus = "open"
	TicketPending TicketStatus = "pending" // waiting for the customer
	TicketClosed  TicketStatus = "closed"
)

type SupportTicket struct {
	Model
	UserID     int64 `gorm:"index;not null"`
	User       *User
	Subject    string       `gorm:"not null"`
	Category   string       `gorm:"index;not null"`
	Priority   string       `gorm:"not null;default:normal"`
	Status     TicketStatus `gorm:"index;not null;default:open"`
	PaymentID  *int64
	AssigneeID *int64
	Assignee   *User           `gorm:"foreignKey:AssigneeID"`
	Messages   []TicketMessage `gorm:"foreignKey:TicketID"`
}

type TicketMessage struct {
	Model
	TicketID int64 `gorm:"index;not null"`
	UserID   int64 `gorm:"not null"`
	User     *User
	Body     string `gorm:"not null"`
	IsStaff  bool   `gorm:"not null;default:false"`
	Internal bool   `gorm:"not null;default:false"`
}
