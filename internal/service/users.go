package service

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/i18n"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
)

// UserService manages profiles, preferences and privacy requests.
type UserService struct {
	Deps
	auth   *AuthService
	notify *NotifyService
}

// ProfileInput is the profile form. An empty Timezone follows the device.
type ProfileInput struct{ Name, Username, Bio, Country, Locale, Timezone string }

func (s *UserService) UpdateProfile(ctx context.Context, u *domain.User, in ProfileInput) error {
	name := strings.TrimSpace(in.Name)
	if name == "" || len([]rune(name)) > 80 {
		return domain.InvalidField("name", "Hãy nhập tên hiển thị (tối đa 80 ký tự)")
	}
	username := strings.ToLower(strings.TrimSpace(in.Username))
	if !domain.ValidSlug(username) {
		return domain.InvalidField("username", "Tên người dùng gồm 3–40 ký tự a-z, 0-9, gạch nối")
	}
	if username != u.Username {
		if ok, err := s.Store.Users.Exists(ctx, repository.Where("username = ?", username)); err != nil || ok {
			return domain.InvalidField("username", "Tên người dùng đã có người sử dụng")
		}
	}
	if len(in.Country) == 2 {
		u.Country = strings.ToUpper(in.Country)
	}
	if i18n.Has(in.Locale) {
		u.Locale = in.Locale
	}
	if u.TimezoneFixed = in.Timezone != ""; u.TimezoneFixed {
		zone := domain.LoadZone(in.Timezone)
		if zone == nil {
			return domain.InvalidField("timezone", "Múi giờ không hợp lệ")
		}
		u.Timezone = zone.String()
	}
	u.DisplayName, u.Username, u.Bio = name, username, domain.Truncate(strings.TrimSpace(in.Bio), 500)
	return s.Store.Users.Patch(ctx, u, "display_name", "username", "bio", "country", "locale", "timezone", "timezone_fixed")
}

// SetLocale remembers the language chosen in the footer.
func (s *UserService) SetLocale(ctx context.Context, u *domain.User, code string) error {
	u.Locale = code
	return s.Store.Users.Patch(ctx, u, "locale")
}

// FollowZone remembers the zone of the device in use, for emails and for the next
// device that has not told its zone yet.
func (s *UserService) FollowZone(ctx context.Context, u *domain.User, zone *time.Location) error {
	u.Timezone = zone.String()
	return s.Store.Users.Patch(ctx, u, "timezone")
}

func (s *UserService) SetAvatar(ctx context.Context, u *domain.User, url string) error {
	_, err := s.Store.Users.Update(ctx, map[string]any{"avatar_url": url}, repository.ByID(u.ID))
	return err
}

type PrivacyInput struct{ ProfilePublic, ShowMemberships, AllowMessages, ShowAdult bool }

func (s *UserService) UpdatePrivacy(ctx context.Context, u *domain.User, in PrivacyInput) error {
	_, err := s.Store.Users.Update(ctx, map[string]any{"profile_public": in.ProfilePublic, "show_memberships": in.ShowMemberships, "allow_messages": in.AllowMessages, "show_adult": in.ShowAdult}, repository.ByID(u.ID))
	return err
}

// UpdateNotifications stores the channels a user keeps; everything else is muted.
func (s *UserService) UpdateNotifications(ctx context.Context, u *domain.User, email, inApp map[string]bool) error {
	u.MutedEmails, u.MutedInApp = []string{}, []string{}
	for _, k := range domain.NotificationKinds {
		if k.Key == "security" { // security alerts cannot be disabled
			continue
		}
		if domain.EmailOptional(k.Key) && !email[k.Key] {
			u.MutedEmails = append(u.MutedEmails, k.Key)
		}
		if !inApp[k.Key] {
			u.MutedInApp = append(u.MutedInApp, k.Key)
		}
	}
	return s.Store.Users.Patch(ctx, u, "muted_emails", "muted_in_app")
}

// CloseTour remembers that a guided tour was finished or skipped, so that it does not
// start by itself again.
func (s *UserService) CloseTour(ctx context.Context, u *domain.User, key string) error {
	if !slices.Contains(domain.AccountTours, key) {
		return domain.ErrNotFound
	}
	if u.HasSeenTour(key) {
		return nil
	}
	u.SeenTours = append(u.SeenTours, key)
	return s.Store.Users.Patch(ctx, u, "seen_tours")
}

// --- Blocking -------------------------------------------------------------------

func (s *UserService) Block(ctx context.Context, userID, targetID int64) error {
	if userID == targetID {
		return domain.Invalid("Bạn không thể tự chặn chính mình")
	}
	if _, err := s.Store.Users.Get(ctx, targetID); err != nil {
		return err
	}
	_, err := s.Store.UserBlocks.CreateIgnore(ctx, &domain.UserBlock{BlockerID: userID, BlockedID: targetID})
	return err
}

func (s *UserService) Unblock(ctx context.Context, userID, targetID int64) error {
	_, err := s.Store.UserBlocks.Delete(ctx, repository.Where("blocker_id = ? AND blocked_id = ?", userID, targetID))
	return err
}

// --- Addresses --------------------------------------------------------------------

func (s *UserService) SaveAddress(ctx context.Context, userID int64, a domain.Address) (*domain.Address, error) {
	for _, v := range []*string{&a.FullName, &a.Phone, &a.Line1, &a.Line2, &a.City, &a.Region, &a.Postcode} {
		*v = domain.Truncate(strings.TrimSpace(*v), 200)
	}
	a.Country = strings.ToUpper(strings.TrimSpace(a.Country))
	if a.FullName == "" || a.Line1 == "" || a.City == "" || len(a.Country) != 2 {
		return nil, domain.Invalid("Hãy nhập đủ họ tên, địa chỉ, thành phố và quốc gia")
	}
	a.UserID = userID
	err := s.Store.Tx(ctx, func(ctx context.Context) error {
		if a.ID != 0 {
			old, err := s.Store.Addresses.First(ctx, repository.Where("id = ? AND user_id = ?", a.ID, userID))
			if err != nil {
				return err
			}
			a.CreatedAt = old.CreatedAt
			return s.Store.Addresses.Save(ctx, &a)
		}
		n, err := s.Store.Addresses.Count(ctx, repository.Where("user_id = ?", userID))
		if err != nil {
			return err
		}
		a.IsDefault = n == 0
		return s.Store.Addresses.Create(ctx, &a)
	})
	return &a, err
}

func (s *UserService) DeleteAddress(ctx context.Context, userID, id int64) error {
	if used, err := s.Store.Memberships.Exists(ctx, repository.Where("address_id = ? AND user_id = ? AND status <> ?", id, userID, domain.MemberEnded)); err != nil || used {
		return domain.Invalid("Địa chỉ đang dùng để nhận quyền lợi, hãy đổi địa chỉ trong gói thành viên trước")
	}
	if err := s.Store.ChangeMembership(ctx, map[string]any{"address_id": nil}, repository.Where("address_id = ? AND user_id = ?", id, userID)); err != nil {
		return err
	}
	_, err := s.Store.Addresses.Delete(ctx, repository.Where("id = ? AND user_id = ?", id, userID))
	return err
}

// --- Account lifecycle ---------------------------------------------------------------

func (s *UserService) Deactivate(ctx context.Context, u *domain.User, password string) error {
	if err := s.auth.Reauthenticate(ctx, u, password); err != nil {
		return err
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if _, err := s.Store.Users.Update(ctx, map[string]any{"status": domain.UserDeactivated}, repository.ByID(u.ID)); err != nil {
			return err
		}
		return s.auth.RevokeSessions(ctx, u.ID, 0, 0)
	})
}

// RequestPrivacy opens an export or deletion request. Deletion waits 14 days so
// that it can still be cancelled.
func (s *UserService) RequestPrivacy(ctx context.Context, u *domain.User, kind, password string) error {
	due := domain.Now()
	if kind == "delete" {
		if err := s.auth.Reauthenticate(ctx, u, password); err != nil {
			return err
		}
		bal, err := s.Store.UserCreatorBalance(ctx, u.ID)
		if err != nil {
			return err
		}
		if bal > 0 {
			return domain.Invalid("Trang của bạn vẫn còn số dư, hãy rút tiền trước khi xoá tài khoản")
		}
		due = due.AddDate(0, 0, 14)
	} else if kind != "export" {
		return domain.ErrNotFound
	}
	if ok, err := s.Store.PrivacyRequests.Exists(ctx, repository.Where("user_id = ? AND kind = ? AND status = ?", u.ID, kind, "pending")); err != nil || ok {
		return domain.Invalid("Bạn đã có một yêu cầu đang được xử lý")
	}
	return s.Store.PrivacyRequests.Create(ctx, &domain.PrivacyRequest{UserID: u.ID, Kind: kind, Status: "pending", DueAt: due})
}

func (s *UserService) CancelDeletion(ctx context.Context, userID int64) error {
	_, err := s.Store.PrivacyRequests.Update(ctx, map[string]any{"status": "cancelled"}, repository.Where("user_id = ? AND kind = ? AND status = ?", userID, "delete", "pending"))
	return err
}

// ProcessPrivacy builds due exports and anonymises due deletions.
func (s *UserService) ProcessPrivacy(ctx context.Context) (int, error) {
	rows, err := s.Store.PrivacyRequests.List(ctx, repository.Where("status = ? AND due_at <= ?", "pending", domain.Now()), repository.With("User"), repository.Limit(20))
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		if r.User == nil {
			continue
		}
		path := ""
		if r.Kind == "export" {
			path, err = s.export(ctx, r.User)
		} else {
			err = s.anonymise(ctx, r.User)
		}
		if err != nil {
			return 0, fmt.Errorf("privacy request %d: %w", r.ID, err)
		}
		if _, err := s.Store.PrivacyRequests.Update(ctx, map[string]any{"status": "done", "completed_at": domain.Now(), "file_path": path}, repository.ByID(r.ID)); err != nil {
			return 0, err
		}
		if r.Kind == "export" {
			_ = s.notify.Send(ctx, Note{UserID: r.UserID, Kind: "security", Params: map[string]string{"@title": "Bản sao dữ liệu của bạn đã sẵn sàng để tải"}, URL: "/settings/privacy"})
		}
	}
	return len(rows), nil
}

func (s *UserService) export(ctx context.Context, u *domain.User) (string, error) {
	by := repository.Where("user_id = ?", u.ID)
	files := map[string]any{"profile": u}
	var err error
	add := func(name string, load func() (any, error)) {
		if err == nil {
			files[name], err = load()
		}
	}
	add("addresses", func() (any, error) { return s.Store.Addresses.List(ctx, by) })
	add("memberships", func() (any, error) {
		return s.Store.Memberships.List(ctx, by, repository.With("Creator", "Tier"), repository.WithSupported())
	})
	add("payments", func() (any, error) { return s.Store.Payments.List(ctx, by) })
	add("orders", func() (any, error) { return s.Store.Checkouts.List(ctx, by) })
	add("purchases", func() (any, error) { return s.Store.Purchases.List(ctx, by) })
	add("comments", func() (any, error) { return s.Store.Comments.List(ctx, by) })
	add("chat_messages", func() (any, error) { return s.Store.ChatMessages.List(ctx, by) })
	add("messages", func() (any, error) { return s.Store.Messages.List(ctx, repository.Where("sender_id = ?", u.ID)) })
	add("likes", func() (any, error) { return s.Store.Likes.List(ctx, by) })
	if err != nil {
		return "", err
	}
	name := "exports/" + security.Token(16) + ".zip"
	tmp, err := os.CreateTemp("", "gotreon-export-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	z := zip.NewWriter(tmp)
	for n, v := range files {
		w, err := z.Create(n + ".json")
		if err != nil {
			return "", err
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(v); err != nil {
			return "", err
		}
	}
	if err := z.Close(); err != nil {
		return "", err
	}
	if _, err := tmp.Seek(0, 0); err != nil {
		return "", err
	}
	_, err = s.Files.Save(name, tmp)
	return name, err
}

// anonymise erases personal data but keeps the financial records that must be
// retained by law.
func (s *UserService) anonymise(ctx context.Context, u *domain.User) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		id := u.ID
		blank := domain.NewUser(fmt.Sprintf("deleted-%d@invalid.local", id), fmt.Sprintf("deleted-%d", id), "Người dùng đã xoá")
		blank.Model = u.Model
		blank.Status, blank.ProfilePublic, blank.ShowMemberships, blank.AllowMessages = domain.UserDeleted, false, false, false
		if err := s.Store.Users.Save(ctx, blank); err != nil {
			return err
		}
		if err := s.Store.ChangeMembership(ctx, map[string]any{"status": domain.MemberEnded, "ended_at": domain.Now(), "address_id": nil, "payment_method_id": nil}, repository.Where("user_id = ?", id)); err != nil {
			return err
		}
		if _, err := s.Store.Creators.Update(ctx, map[string]any{"status": domain.CreatorSuspended, "status_reason": "account deleted"}, repository.Where("user_id = ?", id)); err != nil {
			return err
		}
		return s.Store.PurgePersonalData(ctx, id)
	})
}

// PublicProfile loads a profile and the memberships its owner agreed to show.
func (s *UserService) PublicProfile(ctx context.Context, username string, viewer *domain.User) (*domain.User, []domain.Membership, error) {
	u, err := s.Store.Users.First(ctx, repository.Where("username = ? AND status = ?", username, domain.UserActive))
	if err != nil {
		return nil, nil, err
	}
	own := viewer != nil && viewer.ID == u.ID
	if !u.ProfilePublic && !own && !viewer.Can(domain.PermUsers) {
		return nil, nil, domain.ErrNotFound
	}
	if !u.ShowMemberships && !own {
		return u, nil, nil
	}
	m, err := s.Store.Memberships.List(ctx, repository.Where("user_id = ? AND status <> ?", u.ID, domain.MemberEnded), repository.With("Creator"), repository.Order("joined_at DESC"), repository.Limit(60))
	return u, m, err
}

// Housekeeping deletes expired sessions and tokens.
func (s *UserService) Housekeeping(ctx context.Context) (int, error) {
	now := domain.Now()
	a, err := s.Store.Sessions.Delete(ctx, repository.Where("expires_at < ?", now))
	if err != nil {
		return 0, err
	}
	b, err := s.Store.AuthTokens.Delete(ctx, repository.Where("expires_at < ?", now.Add(-24*time.Hour)))
	if err != nil {
		return 0, err
	}
	// The choices of an order may name the recipient of a gift: drop them once no
	// late payment can arrive any more.
	c, err := s.Store.Checkouts.Update(ctx, map[string]any{"purchase": ""}, repository.Where("purchase <> '' AND status NOT IN ? AND updated_at < ?", []domain.CheckoutStatus{domain.CheckoutPending, domain.CheckoutPaid}, now.AddDate(0, 0, -30)))
	return int(a + b + c), err
}
