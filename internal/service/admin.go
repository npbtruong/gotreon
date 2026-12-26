package service

import (
	"context"
	"slices"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
)

// AdminService contains the staff-only operations that have no home elsewhere.
type AdminService struct {
	Deps
	auth   *AuthService
	notify *NotifyService
}

// over checks that a staff member may act on an account. Colleagues can only be
// managed by staff who hold every permission that the colleague has, and nobody
// uses these tools on their own account.
func (s *AdminService) over(ctx context.Context, staff *domain.User, id int64) error {
	u, err := s.Store.Users.Get(ctx, id, repository.With("StaffRole"))
	if err != nil {
		return err
	}
	if u.ID == staff.ID || u.IsStaff() && (!staff.Can(domain.PermStaff) || !covers(staff, u.StaffRole.Permissions)) {
		return domain.Invalid("Bạn không có quyền thay đổi tài khoản nhân sự này")
	}
	return nil
}

// SuspendUser locks an account and signs it out everywhere.
func (s *AdminService) SuspendUser(ctx context.Context, staff *domain.User, id int64, reason string) error {
	if err := s.over(ctx, staff, id); err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		return domain.InvalidField("reason", "Hãy ghi lý do")
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if _, err := s.Store.Users.Update(ctx, map[string]any{"status": domain.UserSuspended, "status_reason": reason}, repository.ByID(id)); err != nil {
			return err
		}
		return s.auth.RevokeSessions(ctx, id, 0, 0)
	})
}

func (s *AdminService) RestoreUser(ctx context.Context, staff *domain.User, id int64) error {
	if err := s.over(ctx, staff, id); err != nil {
		return err
	}
	_, err := s.Store.Users.Update(ctx, map[string]any{"status": domain.UserActive, "status_reason": ""}, repository.Where("id = ? AND status = ?", id, domain.UserSuspended))
	return err
}

func (s *AdminService) VerifyEmail(ctx context.Context, staff *domain.User, id int64) error {
	if err := s.over(ctx, staff, id); err != nil {
		return err
	}
	_, err := s.Store.Users.Update(ctx, map[string]any{"email_verified_at": domain.Now()}, repository.ByID(id))
	return err
}

// ResetTOTP helps a user who lost the second factor.
func (s *AdminService) ResetTOTP(ctx context.Context, staff *domain.User, id int64) error {
	if err := s.over(ctx, staff, id); err != nil {
		return err
	}
	_, err := s.Store.Users.Update(ctx, map[string]any{"totp_enabled": false, "totp_secret": "", "recovery_codes": "[]"}, repository.ByID(id))
	return err
}

// SignOut ends every session of an account.
func (s *AdminService) SignOut(ctx context.Context, staff *domain.User, id int64) error {
	if err := s.over(ctx, staff, id); err != nil {
		return err
	}
	return s.auth.RevokeSessions(ctx, id, 0, 0)
}

// Impersonate opens a one-hour support session as another user. Staff accounts
// cannot be impersonated, so the feature never raises anybody's privileges.
func (s *AdminService) Impersonate(ctx context.Context, staff *domain.User, id int64, c Client) (string, error) {
	u, err := s.Store.Users.Get(ctx, id)
	if err != nil {
		return "", err
	}
	if u.StaffRoleID != nil || u.Status != domain.UserActive {
		return "", domain.Invalid("Không thể đăng nhập thay tài khoản này")
	}
	return s.auth.StartSession(ctx, u, c, &staff.ID)
}

// SetStaffRole grants or removes (0) a staff role.
func (s *AdminService) SetStaffRole(ctx context.Context, staff *domain.User, userID, roleID int64) error {
	if userID == staff.ID {
		return domain.Invalid("Bạn không thể tự đổi quyền của mình")
	}
	var role any
	if roleID != 0 {
		r, err := s.Store.StaffRoles.Get(ctx, roleID)
		if err != nil {
			return err
		}
		if !covers(staff, r.Permissions) {
			return domain.Invalid("Bạn không thể cấp quyền cao hơn quyền của mình")
		}
		role = r.ID
	}
	target, err := s.Store.Users.Get(ctx, userID, repository.With("StaffRole"))
	if err != nil {
		return err
	}
	if target.StaffRole != nil && !covers(staff, target.StaffRole.Permissions) {
		return domain.ErrForbidden
	}
	if role != nil && !target.IsVerified() { // anybody can register an address that is not theirs
		return domain.Invalid("Người này cần xác minh email trước khi được cấp quyền")
	}
	_, err = s.Store.Users.Update(ctx, map[string]any{"staff_role_id": role}, repository.ByID(userID))
	return err
}

// covers reports whether a staff member already holds every permission of a list.
func covers(staff *domain.User, perms []string) bool {
	return !slices.ContainsFunc(perms, func(p string) bool { return !staff.Can(p) })
}

func (s *AdminService) SaveRole(ctx context.Context, staff *domain.User, id int64, name, description string, perms []string) error {
	if name = strings.TrimSpace(name); name == "" {
		return domain.InvalidField("name", "Hãy nhập tên vai trò")
	}
	valid := []string{}
	for _, p := range domain.AllPermissions {
		if slices.Contains(perms, p.Key) {
			valid = append(valid, p.Key)
		}
	}
	if len(valid) == 0 || !covers(staff, valid) {
		return domain.Invalid("Chọn ít nhất một quyền mà bạn đang có")
	}
	if id == 0 {
		return s.Store.StaffRoles.Create(ctx, &domain.StaffRole{Name: name, Description: description, Permissions: valid})
	}
	r, err := s.Store.StaffRoles.Get(ctx, id)
	if err != nil {
		return err
	}
	if r.IsSystem || !covers(staff, r.Permissions) {
		return domain.Invalid("Không thể sửa vai trò này")
	}
	r.Name, r.Description, r.Permissions = name, description, valid
	return s.Store.StaffRoles.Save(ctx, r)
}

func (s *AdminService) DeleteRole(ctx context.Context, id int64) error {
	if used, err := s.Store.Users.Exists(ctx, repository.Where("staff_role_id = ?", id)); err != nil || used {
		return domain.Invalid("Vai trò đang được gán cho nhân sự")
	}
	n, err := s.Store.StaffRoles.Delete(ctx, repository.Where("id = ? AND is_system = ?", id, false))
	if err == nil && n == 0 {
		return domain.Invalid("Không thể xoá vai trò hệ thống")
	}
	return err
}

// SetCreatorStatus suspends or restores a page.
func (s *AdminService) SetCreatorStatus(ctx context.Context, id int64, status domain.CreatorStatus, reason string) error {
	if status == domain.CreatorSuspended && strings.TrimSpace(reason) == "" {
		return domain.InvalidField("reason", "Hãy ghi lý do")
	}
	if status != domain.CreatorSuspended {
		reason = ""
	}
	_, err := s.Store.Creators.Update(ctx, map[string]any{"status": status, "status_reason": reason}, repository.ByID(id))
	return err
}

// SetCreatorFlag toggles is_featured, is_adult or is_verified. The last one opens
// withdrawals, so it belongs to the staff who review identities.
func (s *AdminService) SetCreatorFlag(ctx context.Context, staff *domain.User, id int64, flag string) error {
	if !slices.Contains([]string{"is_featured", "is_verified", "is_adult"}, flag) {
		return domain.ErrNotFound
	}
	if flag == "is_verified" && !staff.Can(domain.PermVerify) {
		return domain.ErrForbidden
	}
	_, err := s.Store.Creators.Update(ctx, map[string]any{flag: repository.Expr("1 - " + flag)}, repository.ByID(id))
	return err
}

func (s *AdminService) SetCreatorPlan(ctx context.Context, id, planID int64) error {
	if _, err := s.Store.Plans.Get(ctx, planID); err != nil {
		return err
	}
	_, err := s.Store.Creators.Update(ctx, map[string]any{"plan_id": planID}, repository.ByID(id))
	return err
}

// Adjust adds a manual ledger correction.
func (s *AdminService) Adjust(ctx context.Context, creatorID, amount int64, reason string) error {
	if amount == 0 || strings.TrimSpace(reason) == "" {
		return domain.Invalid("Hãy nhập số tiền khác 0 và lý do")
	}
	c, err := s.Store.Creators.Get(ctx, creatorID)
	if err != nil {
		return err
	}
	return s.Store.Ledger.Create(ctx, &domain.LedgerEntry{CreatorID: creatorID, Kind: "adjustment", Amount: amount, Currency: c.Currency, Description: reason, AvailableAt: domain.Now()})
}

// SavePlan creates or edits a fee plan. Exactly one plan is the default.
func (s *AdminService) SavePlan(ctx context.Context, p domain.Plan) error {
	p.Code, p.Name = strings.ToLower(strings.TrimSpace(p.Code)), strings.TrimSpace(p.Name)
	if p.Code == "" || p.Name == "" || p.FeeBps < 0 || p.FeeBps > 5000 || p.ProcessingBps < 0 || p.ProcessingBps > 2000 || p.ProcessingFixed < 0 {
		return domain.Invalid("Gói phí không hợp lệ (phí nền tảng tối đa 50%, phí xử lý tối đa 20%)")
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if p.ID == 0 {
			if err := s.Store.Plans.Create(ctx, &p); err != nil {
				return err
			}
		} else {
			old, err := s.Store.Plans.Get(ctx, p.ID)
			if err != nil {
				return err
			}
			p.CreatedAt, p.IsDefault = old.CreatedAt, p.IsDefault || old.IsDefault
			if err := s.Store.Plans.Save(ctx, &p); err != nil {
				return err
			}
		}
		if p.IsDefault {
			_, err := s.Store.Plans.Update(ctx, map[string]any{"is_default": false}, repository.Where("id <> ?", p.ID))
			return err
		}
		return nil
	})
}

func (s *AdminService) SaveCurrency(ctx context.Context, c domain.Currency) error {
	c.Code = strings.ToUpper(strings.TrimSpace(c.Code))
	if !domain.IsSupportedCurrency(c.Code) || c.RateToUSD <= 0 || c.MinPrice <= 0 || c.MinPayout <= 0 {
		return domain.Invalid("Loại tiền chưa được hỗ trợ hoặc giá trị không hợp lệ")
	}
	return s.Store.Currencies.Upsert(ctx, &c)
}

func (s *AdminService) SaveTax(ctx context.Context, t domain.TaxRate) error {
	t.Country = strings.ToUpper(strings.TrimSpace(t.Country))
	if len(t.Country) != 2 || t.Name == "" || t.RateBps < 0 || t.RateBps > 5000 {
		return domain.Invalid("Thuế suất không hợp lệ")
	}
	if old, err := s.Store.TaxRates.Maybe(ctx, repository.Where("country = ?", t.Country)); err != nil {
		return err
	} else if old != nil {
		t.Model = old.Model
		return s.Store.TaxRates.Save(ctx, &t)
	}
	return s.Store.TaxRates.Create(ctx, &t)
}

func (s *AdminService) SaveCategory(ctx context.Context, c domain.Category) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Slug = domain.Slugify(c.Slug); c.Slug == "" {
		c.Slug = domain.Slugify(c.Name)
	}
	if c.Name == "" || c.Slug == "" {
		return domain.InvalidField("name", "Hãy nhập tên danh mục")
	}
	defer func() { _ = s.Cache.Delete(ctx, "categories") }()
	if c.ID == 0 {
		return s.Store.Categories.Create(ctx, &c)
	}
	return s.Store.Categories.Save(ctx, &c)
}

func (s *AdminService) SaveArticle(ctx context.Context, staff *domain.User, a domain.Article) (*domain.Article, error) {
	a.Title = strings.TrimSpace(a.Title)
	if a.Slug = domain.Slugify(a.Slug); a.Slug == "" {
		a.Slug = domain.Slugify(a.Title)
	}
	if a.Title == "" || !slices.Contains([]string{"help", "page", "news"}, a.Kind) {
		return nil, domain.InvalidField("title", "Hãy nhập tiêu đề và loại bài")
	}
	a.BodyHTML, a.AuthorID = CleanHTML(a.BodyHTML), staff.ID
	if ok, err := s.Store.Articles.Exists(ctx, repository.Where("slug = ? AND id <> ?", a.Slug, a.ID)); err != nil || ok {
		return nil, domain.InvalidField("slug", "Đường dẫn đã tồn tại")
	}
	if a.ID == 0 {
		return &a, s.Store.Articles.Create(ctx, &a)
	}
	old, err := s.Store.Articles.Get(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	a.CreatedAt, a.Helpful, a.Unhelpful = old.CreatedAt, old.Helpful, old.Unhelpful
	return &a, s.Store.Articles.Save(ctx, &a)
}

// SendMessage emails and notifies one user on behalf of the platform.
func (s *AdminService) SendMessage(ctx context.Context, id int64, subject, message string) error {
	if strings.TrimSpace(subject) == "" || strings.TrimSpace(message) == "" {
		return domain.Invalid("Hãy nhập tiêu đề và nội dung")
	}
	u, err := s.Store.Users.Get(ctx, id)
	if err != nil {
		return err
	}
	if err := s.notify.Send(ctx, Note{UserID: id, Kind: "announcement", Params: map[string]string{"title": subject}, URL: "/notifications"}); err != nil {
		return err
	}
	return s.notify.Template(ctx, u.Email, u.Locale, "staff_message", map[string]string{"subject": subject, "message": message}, "", "")
}

// ToggleClient blocks or allows an OAuth application.
func (s *AdminService) ToggleClient(ctx context.Context, id int64) error {
	c, err := s.Store.OAuthClients.Get(ctx, id)
	if err != nil {
		return err
	}
	if _, err := s.Store.OAuthClients.Update(ctx, map[string]any{"active": !c.Active}, repository.ByID(id)); err != nil {
		return err
	}
	if c.Active {
		_, err = s.Store.APITokens.Update(ctx, map[string]any{"revoked_at": domain.Now()}, repository.Where("client_id = ? AND revoked_at IS NULL", id))
	}
	return err
}

// EnsureOwner creates or promotes the first administrator (used by the CLI).
func (s *AdminService) EnsureOwner(ctx context.Context, email, password string) (*domain.User, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return nil, err
	}
	if err := ValidatePassword(password); err != nil {
		return nil, err
	}
	role, err := s.Store.StaffRoles.First(ctx, repository.Where("is_system = ?", true))
	if err != nil {
		return nil, err
	}
	u, err := s.Store.Users.Maybe(ctx, repository.Where("email = ?", email))
	if err != nil {
		return nil, err
	}
	if u == nil {
		if u, err = s.auth.create(ctx, email, "Administrator", "vi", ""); err != nil {
			return nil, err
		}
	}
	return u, s.Store.Tx(ctx, func(ctx context.Context) error {
		// The account may have been registered by somebody else before it became staff.
		if u.StaffRoleID == nil {
			if err := s.auth.claim(ctx, u); err != nil {
				return err
			}
		}
		u.PasswordHash, u.EmailVerifiedAt, u.StaffRoleID, u.Status = security.HashPassword(password), domain.Ptr(domain.Now()), &role.ID, domain.UserActive
		if err := s.Store.Users.Patch(ctx, u, "password_hash", "email_verified_at", "staff_role_id", "status"); err != nil {
			return err
		}
		return s.auth.closeDoors(ctx, u.ID)
	})
}
