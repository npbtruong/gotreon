package service

import (
	"context"
	"net/mail"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pquerna/otp/totp"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/oauth"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
)

type AuthService struct {
	Deps
	notify   *NotifyService
	platform *PlatformService
}

// Client identifies the browser behind a request.
type Client struct{ IP, UserAgent string }

// Network is the address to count by. One IPv6 customer owns a whole /64, so single
// addresses there would let anybody start over with every request.
func (c Client) Network() string {
	ip, err := netip.ParseAddr(c.IP)
	if err != nil {
		return c.IP
	}
	if ip = ip.Unmap(); ip.Is4() {
		return ip.String()
	}
	p, _ := ip.WithZone("").Prefix(64)
	return p.String()
}

// Limit throttles an action; it returns ErrRateLimited above max hits per window.
func (s *AuthService) Limit(ctx context.Context, key string, max int64, window time.Duration) error {
	n, err := s.Cache.Incr(ctx, "limit:"+security.Hash(key), window) // hashed: keys hold text from strangers
	if err != nil {
		s.Log.Error("rate limiter unavailable", "err", err)
		return nil
	}
	if n > max {
		return domain.ErrRateLimited
	}
	return nil
}

// maxEmail is the longest address that mail servers accept.
const maxEmail = 254

func NormalizeEmail(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	a, err := mail.ParseAddress(s)
	if err != nil || len(s) > maxEmail || a.Address != s || !strings.Contains(s[strings.LastIndexByte(s, '@')+1:], ".") {
		return "", domain.InvalidField("email", "Địa chỉ email không hợp lệ")
	}
	return s, nil
}

func ValidatePassword(p string) error {
	if len([]rune(p)) < 8 || len(p) > 200 {
		return domain.InvalidField("password", "Mật khẩu cần ít nhất 8 ký tự")
	}
	if slices.Contains([]string{"12345678", "123456789", "password", "password1", "qwertyui", "11111111", "iloveyou"}, strings.ToLower(p)) {
		return domain.InvalidField("password", "Mật khẩu này quá phổ biến, hãy chọn mật khẩu khác")
	}
	return nil
}

type RegisterInput struct{ Name, Email, Password, Locale, Referral string }

// Register creates an account and sends the verification email.
func (s *AuthService) Register(ctx context.Context, in RegisterInput) (*domain.User, error) {
	if !s.platform.Bool(ctx, "registration_open") {
		return nil, domain.Invalid("Hiện chúng tôi tạm ngừng nhận đăng ký mới")
	}
	email, err := NormalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 80 {
		return nil, domain.InvalidField("name", "Hãy nhập tên hiển thị (tối đa 80 ký tự)")
	}
	if err := ValidatePassword(in.Password); err != nil {
		return nil, err
	}
	if ok, err := s.Store.Users.Exists(ctx, repository.Where("email = ?", email)); err != nil {
		return nil, err
	} else if ok {
		return nil, domain.InvalidField("email", "Email này đã được đăng ký")
	}
	var u *domain.User
	err = s.Store.Tx(ctx, func(ctx context.Context) error {
		if u, err = s.create(ctx, email, name, in.Locale, in.Referral); err != nil {
			return err
		}
		if _, err := s.Store.Users.Update(ctx, map[string]any{"password_hash": security.HashPassword(in.Password)}, repository.ByID(u.ID)); err != nil {
			return err
		}
		return s.SendVerification(ctx, u)
	})
	return u, err
}

func (s *AuthService) create(ctx context.Context, email, name, locale, referral string) (*domain.User, error) {
	username, err := s.freeUsername(ctx, name)
	if err != nil {
		return nil, err
	}
	u := domain.NewUser(email, username, name)
	if locale != "" {
		u.Locale = locale
	}
	if referral != "" {
		if ref, err := s.Store.Users.Maybe(ctx, repository.Where("username = ? AND status = ?", referral, domain.UserActive)); err == nil && ref != nil {
			u.ReferredBy = &ref.ID
		}
	}
	return u, s.Store.Users.Create(ctx, u)
}

func (s *AuthService) freeUsername(ctx context.Context, name string) (string, error) {
	base := domain.Slugify(name)
	if len(base) > 30 {
		base = strings.Trim(base[:30], "-")
	}
	if !domain.ValidSlug(base) {
		base = "user-" + strings.ToLower(security.Code(1, 6))
	}
	for i := range 20 {
		c := base
		if i > 0 {
			c += "-" + strings.ToLower(security.Code(1, 4))
		}
		if ok, err := s.Store.Users.Exists(ctx, repository.Where("username = ?", c)); err != nil {
			return "", err
		} else if !ok {
			return c, nil
		}
	}
	return "", domain.ErrConflict
}

// dummyHash keeps the response time equal for unknown emails.
var dummyHash = security.HashPassword("gotreon")

// Login checks the credentials. needTOTP is true when a second factor is required.
func (s *AuthService) Login(ctx context.Context, email, password string, c Client) (u *domain.User, needTOTP bool, err error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if err := s.Limit(ctx, "login:"+c.Network(), 30, 15*time.Minute); err != nil {
		return nil, false, err
	}
	if len(email) > maxEmail {
		return nil, false, domain.Invalid("Email hoặc mật khẩu không đúng")
	}
	// The strict limit counts one address at one place, so that a stranger cannot
	// lock the owner out; the wide one stops guessing from many places.
	if err := s.Limit(ctx, "login:"+c.Network()+":"+email, 10, 15*time.Minute); err != nil {
		return nil, false, err
	}
	if err := s.Limit(ctx, "login:"+email, 100, 15*time.Minute); err != nil {
		return nil, false, err
	}
	u, err = s.Store.Users.Maybe(ctx, repository.Where("email = ?", email))
	if err != nil {
		return nil, false, err
	}
	hash := dummyHash
	if u != nil && u.PasswordHash != "" {
		hash = u.PasswordHash
	}
	if ok := security.VerifyPassword(hash, password); !ok || u == nil || u.PasswordHash == "" {
		return nil, false, domain.Invalid("Email hoặc mật khẩu không đúng")
	}
	if err := s.canLogin(ctx, u); err != nil {
		return nil, false, err
	}
	return u, u.TOTPEnabled, nil
}

func (s *AuthService) canLogin(ctx context.Context, u *domain.User) error {
	switch u.Status {
	case domain.UserSuspended:
		return domain.Invalid("Tài khoản đã bị tạm khoá. Lý do: " + u.StatusReason)
	case domain.UserDeleted:
		return domain.Invalid("Email hoặc mật khẩu không đúng")
	case domain.UserDeactivated: // signing in again reactivates the account
		_, err := s.Store.Users.Update(ctx, map[string]any{"status": domain.UserActive}, repository.ByID(u.ID))
		u.Status = domain.UserActive
		return err
	}
	return nil
}

// CheckTOTP accepts an authenticator code or a one-time recovery code.
func (s *AuthService) CheckTOTP(ctx context.Context, u *domain.User, code string) error {
	if err := s.Limit(ctx, "totp:"+strconv.FormatInt(u.ID, 10), 10, 15*time.Minute); err != nil {
		return err
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	secret, err := s.Keys.Decrypt(u.TOTPSecret)
	if err != nil {
		return err
	}
	if totp.Validate(code, secret) {
		// a code is valid for 30-90 s; refuse a second use in that window
		if fresh, err := s.Cache.SetNX(ctx, "totp-used:"+strconv.FormatInt(u.ID, 10)+":"+code, 2*time.Minute); err == nil && !fresh {
			return domain.Invalid("Mã này vừa được sử dụng, hãy chờ mã mới")
		}
		return nil
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		now, err := s.Store.Users.Get(ctx, u.ID) // read again: each code works once
		if err != nil {
			return err
		}
		i := slices.Index(now.RecoveryCodes, security.Hash(code))
		if i < 0 {
			return domain.Invalid("Mã xác thực không đúng")
		}
		now.RecoveryCodes = slices.Delete(now.RecoveryCodes, i, i+1)
		return s.Store.Users.Patch(ctx, now, "recovery_codes")
	})
}

// StartSession creates a session and returns the raw cookie value.
func (s *AuthService) StartSession(ctx context.Context, u *domain.User, c Client, impersonator *int64) (string, error) {
	raw := security.Token(32)
	now := domain.Now()
	ttl := s.Config.SessionTTL
	if impersonator != nil {
		ttl = time.Hour
	}
	known, err := s.Store.Sessions.Exists(ctx, repository.Where("user_id = ? AND user_agent = ?", u.ID, c.UserAgent))
	if err != nil {
		return "", err
	}
	if err := s.Store.Sessions.Create(ctx, &domain.Session{TokenHash: security.Hash(raw), UserID: u.ID, ImpersonatorID: impersonator, UserAgent: domain.Truncate(c.UserAgent, 300), IP: c.IP, LastSeenAt: now, ExpiresAt: now.Add(ttl)}); err != nil {
		return "", err
	}
	if impersonator == nil {
		if !known && u.LastLoginAt != nil {
			_ = s.notify.Send(ctx, Note{UserID: u.ID, Kind: "security", Params: map[string]string{"@title": "Có đăng nhập mới từ một thiết bị lạ ({ip})", "ip": c.IP}, URL: "/settings/security"})
		}
		if _, err := s.Store.Users.Update(ctx, map[string]any{"last_login_at": now}, repository.ByID(u.ID)); err != nil {
			return "", err
		}
	}
	return raw, nil
}

// Resolve loads the user of a session cookie.
func (s *AuthService) Resolve(ctx context.Context, raw string) (*domain.User, *domain.Session, error) {
	sess, err := s.Store.Sessions.First(ctx, repository.Where("token_hash = ? AND expires_at > ?", security.Hash(raw), domain.Now()))
	if err != nil {
		return nil, nil, err
	}
	u, err := s.Store.Users.Get(ctx, sess.UserID, repository.With("StaffRole"))
	if err != nil {
		return nil, nil, err
	}
	if u.Status != domain.UserActive {
		return nil, nil, domain.ErrUnauthorized
	}
	if sess.ImpersonatorID != nil { // a visit ends when the staff member loses the right to it
		staff, err := s.Store.Users.Get(ctx, *sess.ImpersonatorID, repository.With("StaffRole"))
		if err != nil {
			return nil, nil, err
		}
		if staff.Status != domain.UserActive || !staff.Can(domain.PermUsers) {
			return nil, nil, domain.ErrUnauthorized
		}
	}
	if time.Since(sess.LastSeenAt) > 5*time.Minute {
		_, _ = s.Store.Sessions.Update(ctx, map[string]any{"last_seen_at": domain.Now()}, repository.ByID(sess.ID))
	}
	return u, sess, nil
}

func (s *AuthService) Logout(ctx context.Context, raw string) error {
	_, err := s.Store.Sessions.Delete(ctx, repository.Where("token_hash = ?", security.Hash(raw)))
	return err
}

// RevokeSessions signs out other devices; id 0 means every session but keep.
func (s *AuthService) RevokeSessions(ctx context.Context, userID, id, keep int64) error {
	_, err := s.Store.Sessions.Delete(ctx, repository.Where("user_id = ? AND id <> ?", userID, keep), repository.If(id != 0, repository.ByID(id)))
	return err
}

// --- One-time links -----------------------------------------------------------

func (s *AuthService) issueToken(ctx context.Context, userID int64, purpose, payload string, ttl time.Duration) (string, error) {
	raw := security.Token(32)
	return raw, s.Store.AuthTokens.Create(ctx, &domain.AuthToken{UserID: userID, Purpose: purpose, TokenHash: security.Hash(raw), Payload: payload, ExpiresAt: domain.Now().Add(ttl)})
}

// consume marks a token as used; the conditional update makes it single-use.
func (s *AuthService) consume(ctx context.Context, raw, purpose string) (*domain.AuthToken, *domain.User, error) {
	bad := domain.Invalid("Liên kết không hợp lệ hoặc đã hết hạn")
	t, err := s.Store.AuthTokens.First(ctx, repository.Where("token_hash = ? AND purpose = ?", security.Hash(raw), purpose))
	if err != nil {
		return nil, nil, bad
	}
	now := domain.Now()
	n, err := s.Store.AuthTokens.Update(ctx, map[string]any{"used_at": now}, repository.Where("id = ? AND used_at IS NULL AND expires_at > ?", t.ID, now))
	if err != nil {
		return nil, nil, err
	}
	if n == 0 {
		return nil, nil, bad
	}
	u, err := s.Store.Users.Get(ctx, t.UserID)
	return t, u, err
}

func (s *AuthService) SendVerification(ctx context.Context, u *domain.User) error {
	raw, err := s.issueToken(ctx, u.ID, domain.TokenVerifyEmail, u.Email, 24*time.Hour)
	if err != nil {
		return err
	}
	return s.notify.Template(ctx, u.Email, u.Locale, "verify_email", map[string]string{"name": u.DisplayName}, "/auth/verify?token="+raw, "Xác minh email")
}

// VerifyEmail confirms the address of the signed-in user. The link alone is not
// enough: somebody else may have registered this address with their own password,
// and one careless click would make that account trusted.
func (s *AuthService) VerifyEmail(ctx context.Context, me *domain.User, raw string) error {
	bad := domain.Invalid("Liên kết không hợp lệ hoặc đã hết hạn")
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		t, u, err := s.consume(ctx, raw, domain.TokenVerifyEmail)
		if err != nil {
			return err
		}
		if u.ID != me.ID || t.Payload != u.Email {
			return bad
		}
		_, err = s.Store.Users.Update(ctx, map[string]any{"email_verified_at": domain.Now()}, repository.ByID(u.ID))
		return err
	})
}

// claim runs when the owner of a mailbox first proves it on an unverified account.
// Whoever registered the address may be somebody else, so every other way into the
// account is closed.
func (s *AuthService) claim(ctx context.Context, u *domain.User) error {
	had := u.PasswordHash != ""
	u.PasswordHash, u.TOTPSecret, u.TOTPEnabled, u.RecoveryCodes, u.EmailVerifiedAt = "", "", false, nil, domain.Ptr(domain.Now())
	if err := s.Store.Users.Patch(ctx, u, "password_hash", "totp_secret", "totp_enabled", "recovery_codes", "email_verified_at"); err != nil {
		return err
	}
	if _, err := s.Store.Identities.Delete(ctx, repository.Where("user_id = ?", u.ID)); err != nil {
		return err
	}
	if err := s.closeDoors(ctx, u.ID); err != nil || !had {
		return err
	}
	return s.notify.Send(ctx, Note{UserID: u.ID, Kind: "security", Params: map[string]string{"@title": "Mật khẩu cũ đã được gỡ vì email này chưa từng được xác minh. Hãy đặt mật khẩu mới."}, URL: "/settings/security"})
}

// closeDoors ends sessions, API tokens and unused email links of an account.
func (s *AuthService) closeDoors(ctx context.Context, userID int64) error {
	if err := s.RevokeSessions(ctx, userID, 0, 0); err != nil {
		return err
	}
	if _, err := s.Store.APITokens.Update(ctx, map[string]any{"revoked_at": domain.Now()}, repository.Where("user_id = ? AND revoked_at IS NULL", userID)); err != nil {
		return err
	}
	return s.dropLinks(ctx, userID)
}

func (s *AuthService) dropLinks(ctx context.Context, userID int64) error {
	_, err := s.Store.AuthTokens.Delete(ctx, repository.Where("user_id = ? AND used_at IS NULL", userID))
	return err
}

// SendLoginEmail handles both "forgot password" and passwordless login. It never
// tells whether the address exists.
func (s *AuthService) SendLoginEmail(ctx context.Context, email, purpose string, c Client) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if err := s.Limit(ctx, "mail:"+c.Network(), 10, time.Hour); err != nil {
		return err
	}
	if len(email) > maxEmail {
		return nil
	}
	if err := s.Limit(ctx, "mail:"+c.Network()+":"+email, 5, time.Hour); err != nil {
		return err
	}
	if err := s.Limit(ctx, "mail:"+email, 20, time.Hour); err != nil {
		return err
	}
	u, err := s.Store.Users.Maybe(ctx, repository.Where("email = ? AND status IN ?", email, []domain.UserStatus{domain.UserActive, domain.UserDeactivated}))
	if err != nil || u == nil {
		return err
	}
	ttl, path, button := time.Hour, "/reset-password?token=", "Đặt lại mật khẩu"
	if purpose == domain.TokenMagicLink {
		ttl, path, button = 15*time.Minute, "/auth/magic?token=", "Đăng nhập"
	}
	raw, err := s.issueToken(ctx, u.ID, purpose, "", ttl)
	if err != nil {
		return err
	}
	return s.notify.Template(ctx, u.Email, u.Locale, purpose, map[string]string{"name": u.DisplayName}, path+raw, button)
}

// MagicLogin signs in with an emailed link, which also proves the address.
func (s *AuthService) MagicLogin(ctx context.Context, raw string) (*domain.User, error) {
	var u *domain.User
	err := s.Store.Tx(ctx, func(ctx context.Context) (err error) {
		if _, u, err = s.consume(ctx, raw, domain.TokenMagicLink); err != nil {
			return err
		}
		if err := s.canLogin(ctx, u); err != nil || u.EmailVerifiedAt != nil {
			return err
		}
		return s.claim(ctx, u)
	})
	return u, err
}

// ResetPassword sets a new password and closes every other way in: people reset
// their password when they fear that somebody else has it.
func (s *AuthService) ResetPassword(ctx context.Context, raw, password string) error {
	if err := ValidatePassword(password); err != nil {
		return err
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		_, u, err := s.consume(ctx, raw, domain.TokenResetPassword)
		if err != nil {
			return err
		}
		if u.EmailVerifiedAt == nil {
			if err := s.claim(ctx, u); err != nil {
				return err
			}
		}
		if err := s.closeDoors(ctx, u.ID); err != nil {
			return err
		}
		if _, err := s.Store.Identities.Delete(ctx, repository.Where("user_id = ? AND lower(email) <> ?", u.ID, u.Email)); err != nil {
			return err
		}
		return s.setPassword(ctx, u, password, 0)
	})
}

func (s *AuthService) setPassword(ctx context.Context, u *domain.User, password string, keepSession int64) error {
	if _, err := s.Store.Users.Update(ctx, map[string]any{"password_hash": security.HashPassword(password)}, repository.ByID(u.ID)); err != nil {
		return err
	}
	if err := s.RevokeSessions(ctx, u.ID, 0, keepSession); err != nil {
		return err
	}
	return s.notify.Send(ctx, Note{UserID: u.ID, Kind: "security", Params: map[string]string{"@title": "Mật khẩu của bạn vừa được thay đổi"}, URL: "/settings/security"})
}

// Reauthenticate confirms the password before a sensitive change. Accounts that
// only use social login or magic links have no password to confirm.
func (s *AuthService) Reauthenticate(ctx context.Context, u *domain.User, password string) error {
	if u.PasswordHash == "" {
		return nil
	}
	if err := s.Limit(ctx, "reauth:"+strconv.FormatInt(u.ID, 10), 10, 15*time.Minute); err != nil {
		return err
	}
	if !security.VerifyPassword(u.PasswordHash, password) {
		return domain.InvalidField("current_password", "Mật khẩu hiện tại không đúng")
	}
	return nil
}

func (s *AuthService) ChangePassword(ctx context.Context, u *domain.User, current, next string, sessionID int64) error {
	if err := s.Reauthenticate(ctx, u, current); err != nil {
		return err
	}
	if err := ValidatePassword(next); err != nil {
		return err
	}
	return s.setPassword(ctx, u, next, sessionID)
}

// RequestEmailChange sends a confirmation link to the new address.
func (s *AuthService) RequestEmailChange(ctx context.Context, u *domain.User, password, email string) error {
	if err := s.Reauthenticate(ctx, u, password); err != nil {
		return err
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	if ok, err := s.Store.Users.Exists(ctx, repository.Where("email = ?", email)); err != nil || ok {
		return domain.InvalidField("email", "Email này đã được sử dụng")
	}
	raw, err := s.issueToken(ctx, u.ID, domain.TokenChangeEmail, email, time.Hour)
	if err != nil {
		return err
	}
	return s.notify.Template(ctx, email, u.Locale, "change_email", map[string]string{"name": u.DisplayName}, "/auth/change-email?token="+raw, "Xác nhận email")
}

func (s *AuthService) ConfirmEmailChange(ctx context.Context, raw string) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		t, u, err := s.consume(ctx, raw, domain.TokenChangeEmail)
		if err != nil {
			return err
		}
		if _, err := s.Store.Users.Update(ctx, map[string]any{"email": t.Payload, "email_verified_at": domain.Now()}, repository.ByID(u.ID)); err != nil {
			return err
		}
		if err := s.dropLinks(ctx, u.ID); err != nil { // links sent to the old address
			return err
		}
		return s.notify.Template(ctx, u.Email, u.Locale, "email_changed", map[string]string{"name": u.DisplayName}, "/help", "Liên hệ hỗ trợ")
	})
}

// --- Two-factor authentication --------------------------------------------------

// BeginTOTP generates a pending secret kept in the cache until it is confirmed.
func (s *AuthService) BeginTOTP(ctx context.Context, u *domain.User) (secret, uri string, err error) {
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "Gotreon", AccountName: u.Email})
	if err != nil {
		return "", "", err
	}
	return key.Secret(), key.URL(), s.Cache.Set(ctx, "totp-setup:"+strconv.FormatInt(u.ID, 10), s.Keys.Encrypt(key.Secret()), 15*time.Minute)
}

// EnableTOTP confirms the pending secret and returns the recovery codes once.
func (s *AuthService) EnableTOTP(ctx context.Context, u *domain.User, code string) ([]string, error) {
	enc, ok := s.Cache.Get(ctx, "totp-setup:"+strconv.FormatInt(u.ID, 10))
	if !ok {
		return nil, domain.Invalid("Phiên thiết lập đã hết hạn, hãy bắt đầu lại")
	}
	secret, err := s.Keys.Decrypt(enc)
	if err != nil {
		return nil, err
	}
	if !totp.Validate(strings.TrimSpace(code), secret) {
		return nil, domain.InvalidField("code", "Mã xác thực không đúng")
	}
	codes, hashes := make([]string, 8), make([]string, 8)
	for i := range codes {
		codes[i] = security.Code(2, 5)
		hashes[i] = security.Hash(codes[i])
	}
	u.TOTPSecret, u.TOTPEnabled, u.RecoveryCodes = enc, true, hashes
	return codes, s.Store.Users.Patch(ctx, u, "totp_secret", "totp_enabled", "recovery_codes")
}

func (s *AuthService) DisableTOTP(ctx context.Context, u *domain.User, password string) error {
	if err := s.Reauthenticate(ctx, u, password); err != nil {
		return err
	}
	u.TOTPSecret, u.TOTPEnabled, u.RecoveryCodes = "", false, nil
	return s.Store.Users.Patch(ctx, u, "totp_secret", "totp_enabled", "recovery_codes")
}

// --- Social login -----------------------------------------------------------------

// Provider finds a configured identity provider.
func (s *AuthService) Provider(key string) (*oauth.Provider, error) {
	for _, p := range s.Providers {
		if p.Key == key {
			return p, nil
		}
	}
	return nil, domain.ErrNotFound
}

// SocialLogin finds, links or creates the account behind an external profile. An
// existing account is only linked when the provider has verified the same email.
func (s *AuthService) SocialLogin(ctx context.Context, provider string, p oauth.Profile, current *domain.User, locale, referral string) (*domain.User, error) {
	var u *domain.User
	err := s.Store.Tx(ctx, func(ctx context.Context) error {
		id, err := s.Store.Identities.Maybe(ctx, repository.Where("provider = ? AND subject = ?", provider, p.Subject))
		if err != nil {
			return err
		}
		if id != nil {
			if current != nil && current.ID != id.UserID {
				return domain.Invalid("Tài khoản này đã liên kết với người dùng khác")
			}
			u, err = s.Store.Users.Get(ctx, id.UserID)
			return err
		}
		known := true
		if u = current; u == nil {
			email, err := NormalizeEmail(p.Email)
			if err != nil {
				return err
			}
			if !p.EmailVerified {
				return domain.Invalid("Hãy xác minh email ở nhà cung cấp trước khi đăng nhập")
			}
			if u, err = s.Store.Users.Maybe(ctx, repository.Where("email = ?", email)); err != nil {
				return err
			}
			if u != nil && u.EmailVerifiedAt == nil {
				return domain.Invalid("Email này đã có tài khoản chưa xác minh. Hãy đăng nhập bằng mật khẩu rồi liên kết trong Cài đặt.")
			}
			if known = u != nil; !known {
				if !s.platform.Bool(ctx, "registration_open") {
					return domain.Invalid("Hiện chúng tôi tạm ngừng nhận đăng ký mới")
				}
				name := p.Name
				if name == "" {
					name = strings.Split(email, "@")[0]
				}
				if u, err = s.create(ctx, email, name, locale, referral); err != nil {
					return err
				}
				if _, err := s.Store.Users.Update(ctx, map[string]any{"email_verified_at": domain.Now()}, repository.ByID(u.ID)); err != nil {
					return err
				}
			}
		}
		if err := s.Store.Identities.Create(ctx, &domain.UserIdentity{UserID: u.ID, Provider: provider, Subject: p.Subject, Email: p.Email}); err != nil || !known {
			return err
		}
		return s.notify.Send(ctx, Note{UserID: u.ID, Kind: "security", Params: map[string]string{"@title": "Tài khoản {provider} vừa được liên kết để đăng nhập", "provider": provider}, URL: "/settings/security"})
	})
	if err != nil {
		return nil, err
	}
	return u, s.canLogin(ctx, u)
}

// UnlinkIdentity removes a social login unless it is the only way to sign in.
func (s *AuthService) UnlinkIdentity(ctx context.Context, u *domain.User, id int64) error {
	if u.PasswordHash == "" {
		return domain.Invalid("Hãy tạo mật khẩu trước khi gỡ liên kết")
	}
	_, err := s.Store.Identities.Delete(ctx, repository.Where("id = ? AND user_id = ?", id, u.ID))
	return err
}
