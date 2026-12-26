package domain

import (
	"slices"
	"strings"
	"time"
)

type UserStatus string

const (
	UserActive      UserStatus = "active"
	UserSuspended   UserStatus = "suspended"
	UserDeactivated UserStatus = "deactivated"
	UserDeleted     UserStatus = "deleted"
)

// User is a single identity shared by the fan side, the creator side and staff.
type User struct {
	Model
	Email           string     `gorm:"uniqueIndex;not null" json:"email"`
	Username        string     `gorm:"uniqueIndex;not null" json:"username"`
	DisplayName     string     `gorm:"not null" json:"display_name"`
	PasswordHash    string     `json:"-"`
	AvatarURL       string     `json:"avatar_url"`
	Bio             string     `json:"bio"`
	Country         string     `gorm:"size:2;default:VN" json:"country"`
	Locale          string     `gorm:"size:5;default:vi" json:"locale"`
	Timezone        string     `gorm:"not null;default:''" json:"timezone"` // IANA name, empty until a device told it
	TimezoneFixed   bool       `gorm:"not null;default:false" json:"-"`     // chosen by hand: do not follow the device
	Status          UserStatus `gorm:"index;not null;default:active" json:"-"`
	StatusReason    string     `json:"-"`
	EmailVerifiedAt *time.Time `json:"-"`
	LastLoginAt     *time.Time `json:"-"`

	TOTPSecret    string   `json:"-"` // encrypted
	TOTPEnabled   bool     `json:"-"`
	RecoveryCodes []string `gorm:"serializer:json" json:"-"` // hashed

	ShowMemberships bool     `gorm:"not null" json:"-"`
	ProfilePublic   bool     `gorm:"not null" json:"-"`
	AllowMessages   bool     `gorm:"not null" json:"-"`
	ShowAdult       bool     `gorm:"not null;default:false" json:"-"`
	MutedEmails     []string `gorm:"serializer:json" json:"-"` // notification kinds without email
	MutedInApp      []string `gorm:"serializer:json" json:"-"`
	SeenTours       []string `gorm:"serializer:json" json:"-"` // guided tours finished or skipped

	StaffRoleID *int64     `gorm:"index" json:"-"`
	StaffRole   *StaffRole `json:"-"`
	ReferredBy  *int64     `gorm:"index" json:"-"`
}

func (u *User) IsStaff() bool    { return u != nil && u.StaffRole != nil }
func (u *User) IsVerified() bool { return u != nil && u.EmailVerifiedAt != nil }

// SampleDomain ends the addresses of the accounts that come with the sample data.
const SampleDomain = "@gotreon.test"

// IsSample reports an account of the sample data.
func IsSample(email string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(email)), SampleDomain)
}

// Can reports whether a staff member holds a permission.
func (u *User) Can(perm string) bool {
	return u.IsStaff() && (slices.Contains(u.StaffRole.Permissions, PermAll) || slices.Contains(u.StaffRole.Permissions, perm))
}

// Initials is the avatar fallback.
func (u *User) Initials() string { return Initials(u.DisplayName) }

// Initials returns at most two uppercase initials of a name.
func Initials(name string) string {
	parts := strings.Fields(name)
	if len(parts) == 0 {
		return "?"
	}
	out := string([]rune(parts[0])[0])
	if len(parts) > 1 {
		out += string([]rune(parts[len(parts)-1])[0])
	}
	return strings.ToUpper(out)
}

// UserIdentity links a user to an external login provider.
type UserIdentity struct {
	Model
	UserID   int64  `gorm:"index;not null"`
	Provider string `gorm:"uniqueIndex:idx_identity;not null"`
	Subject  string `gorm:"uniqueIndex:idx_identity;not null"`
	Email    string
}

// Session is a server-side login session; only the token hash is stored.
type Session struct {
	Model
	TokenHash      string `gorm:"uniqueIndex;not null"`
	UserID         int64  `gorm:"index;not null"`
	ImpersonatorID *int64
	UserAgent      string
	IP             string
	LastSeenAt     time.Time
	ExpiresAt      time.Time `gorm:"index"`
}

// Purposes of one-time tokens.
const (
	TokenVerifyEmail   = "verify_email"
	TokenResetPassword = "reset_password"
	TokenMagicLink     = "magic_link"
	TokenChangeEmail   = "change_email"
)

// AuthToken is a single-use token delivered by email.
type AuthToken struct {
	Model
	UserID    int64  `gorm:"index;not null"`
	Purpose   string `gorm:"index;not null"`
	TokenHash string `gorm:"uniqueIndex;not null"`
	Payload   string
	ExpiresAt time.Time
	UsedAt    *time.Time
}

// UserBlock hides two users from each other.
type UserBlock struct {
	Model
	BlockerID int64 `gorm:"uniqueIndex:idx_block;not null"`
	BlockedID int64 `gorm:"uniqueIndex:idx_block;index;not null"`
	Blocked   *User `gorm:"foreignKey:BlockedID"`
}

// Address is used to ship physical benefits.
type Address struct {
	Model
	UserID    int64  `gorm:"index;not null"`
	FullName  string `gorm:"not null"`
	Phone     string
	Line1     string `gorm:"not null"`
	Line2     string
	City      string `gorm:"not null"`
	Region    string
	Postcode  string
	Country   string `gorm:"size:2;not null"`
	IsDefault bool   `gorm:"not null;default:false"`
}

func (a Address) OneLine() string {
	parts := []string{}
	for _, p := range []string{a.Line1, a.Line2, a.City, a.Region, a.Postcode, a.Country} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

// PrivacyRequest is a data export or account deletion request.
type PrivacyRequest struct {
	Model
	UserID      int64  `gorm:"index;not null"`
	User        *User  `json:"-"`
	Kind        string `gorm:"not null"`                       // export | delete
	Status      string `gorm:"index;not null;default:pending"` // pending | done | cancelled
	DueAt       time.Time
	CompletedAt *time.Time
	FilePath    string `json:"-"`
}
