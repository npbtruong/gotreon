package service

import (
	"context"
	"hash/fnv"
	"math"
	"strconv"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/cache"
	"github.com/npbtruong/gotreon/internal/repository"
)

// PlatformService owns settings, feature flags, currencies and the audit log.
type PlatformService struct{ Deps }

// SettingDef describes one editable setting. Adding a setting only requires a
// new line here: storage and the admin form are generic.
type SettingDef struct{ Key, Group, Label, Type, Default, Help string }

var SettingDefs = []SettingDef{
	{"site_name", "Chung", "Tên nền tảng", "text", "Gotreon", ""},
	{"site_tagline", "Chung", "Khẩu hiệu", "text", "Ngôi nhà của nhà sáng tạo độc lập", ""},
	{"support_email", "Chung", "Email hỗ trợ", "text", "support@gotreon.local", ""},
	{"maintenance", "Chung", "Chế độ bảo trì", "bool", "false", "Chỉ nhân sự truy cập được trang web"},
	{"registration_open", "Đăng ký", "Cho phép đăng ký tài khoản", "bool", "true", ""},
	{"creator_signup_open", "Đăng ký", "Cho phép mở trang sáng tạo", "bool", "true", ""},
	{"creator_review", "Đăng ký", "Duyệt trang trước khi công khai", "bool", "false", "Trang mới phải được nhân sự duyệt"},
	{"adult_requires_id", "An toàn", "Trang 18+ phải xác minh danh tính", "bool", "true", ""},
	{"storage_gb", "An toàn", "Dung lượng tệp tối đa của mỗi trang (GB)", "int", "50", ""},
	{"strikes_to_suspend", "An toàn", "Số cảnh cáo để tự động khoá trang", "int", "3", "Đủ số này là trang bị khoá ngay, không cần ai duyệt. Đặt 0 để không bao giờ tự khoá."},
	{"payout_hold_days", "Tài chính", "Số ngày giữ tiền trước khi chi trả", "int", "7", "Để còn tiền khi phải hoàn lại cho khách. Chỉ áp dụng cho khoản thu mới."},
	{"payout_requires_id", "Tài chính", "Chi trả yêu cầu xác minh danh tính", "bool", "true", ""},
	{"referral_bonus", "Tài chính", "Thưởng giới thiệu (US cent)", "int", "2500", "Cộng vào số dư khi người được giới thiệu đạt ngưỡng"},
	{"referral_threshold", "Tài chính", "Ngưỡng thành viên trả phí để nhận thưởng", "int", "10", ""},
	{"announcement_bar", "Giao diện", "Dòng thông báo đầu trang chủ", "text", "", ""},
}

func (s *PlatformService) all(ctx context.Context) map[string]string {
	m, err := cache.Remember(ctx, s.Cache, "settings", 30*time.Second, func() (map[string]string, error) {
		rows, err := s.Store.Settings.List(ctx)
		m := map[string]string{}
		for _, r := range rows {
			m[r.Key] = r.Value
		}
		return m, err
	})
	if err != nil {
		s.Log.Error("load settings", "err", err)
	}
	return m
}

// Setting returns the stored value or the default of the definition.
func (s *PlatformService) Setting(ctx context.Context, key string) string {
	if v, ok := s.all(ctx)[key]; ok {
		return v
	}
	for _, d := range SettingDefs {
		if d.Key == key {
			return d.Default
		}
	}
	return ""
}
func (s *PlatformService) Bool(ctx context.Context, key string) bool {
	return s.Setting(ctx, key) == "true"
}
func (s *PlatformService) Int(ctx context.Context, key string) int {
	n, _ := strconv.Atoi(s.Setting(ctx, key))
	return n
}

// SaveSettings validates and stores the submitted settings.
func (s *PlatformService) SaveSettings(ctx context.Context, values map[string]string) error {
	err := s.Store.Tx(ctx, func(ctx context.Context) error {
		for _, d := range SettingDefs {
			v := values[d.Key]
			switch d.Type {
			case "bool":
				v = strconv.FormatBool(v == "true" || v == "on")
			case "int":
				if n, err := strconv.Atoi(v); err != nil || n < 0 {
					return domain.InvalidField(d.Key, d.Label+": cần nhập số nguyên không âm")
				}
			}
			if err := s.Store.Settings.Upsert(ctx, &domain.Setting{Key: d.Key, Value: v, UpdatedAt: domain.Now()}); err != nil {
				return err
			}
		}
		return nil
	})
	_ = s.Cache.Delete(ctx, "settings")
	return err
}

// Enabled evaluates a feature flag for a user. Unknown flags are on, so a missing
// row never hides a feature by accident.
func (s *PlatformService) Enabled(ctx context.Context, key string, userID int64) bool {
	flags, err := cache.Remember(ctx, s.Cache, "flags", 30*time.Second, func() (map[string]domain.FeatureFlag, error) {
		rows, err := s.Store.Flags.List(ctx)
		m := map[string]domain.FeatureFlag{}
		for _, f := range rows {
			m[f.Key] = f
		}
		return m, err
	})
	f, ok := flags[key]
	if err != nil || !ok {
		return true
	}
	if !f.Enabled || f.Rollout >= 100 {
		return f.Enabled
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(key + strconv.FormatInt(userID, 10)))
	return int(h.Sum32()%100) < f.Rollout
}

func (s *PlatformService) SaveFlag(ctx context.Context, key string, enabled bool, rollout int) error {
	_, err := s.Store.Flags.Update(ctx, map[string]any{"enabled": enabled, "rollout": min(100, max(0, rollout))}, repository.Where("key = ?", key))
	_ = s.Cache.Delete(ctx, "flags")
	return err
}

// Currencies lists the active currencies.
func (s *PlatformService) Currencies(ctx context.Context) ([]domain.Currency, error) {
	return s.Store.Currencies.List(ctx, repository.Where("active = ?", true), repository.Order("code"))
}

// Currency loads one currency.
func (s *PlatformService) Currency(ctx context.Context, code string) (*domain.Currency, error) {
	return s.Store.Currencies.Get(ctx, code)
}

// Convert changes minor units between currencies with the admin-managed rates.
func (s *PlatformService) Convert(ctx context.Context, amount int64, from, to string) (int64, error) {
	if from == to || amount == 0 {
		return amount, nil
	}
	a, err := s.Currency(ctx, from)
	if err != nil {
		return 0, err
	}
	b, err := s.Currency(ctx, to)
	if err != nil {
		return 0, err
	}
	if b.RateToUSD <= 0 {
		return 0, domain.Invalid("Tỷ giá chưa được cấu hình")
	}
	major := float64(amount) / math.Pow10(domain.Decimals(from)) * a.RateToUSD / b.RateToUSD
	return int64(math.Round(major * math.Pow10(domain.Decimals(to)))), nil
}

// Audit records a privileged action. Failures are logged, never hidden.
func (s *PlatformService) Audit(ctx context.Context, actorID int64, action, targetType string, targetID int64, detail, ip string) {
	err := s.Store.AuditLogs.Create(ctx, &domain.AuditLog{ActorID: &actorID, Action: action, TargetType: targetType, TargetID: targetID, Detail: detail, IP: ip})
	if err != nil {
		s.Log.Error("audit log", "action", action, "err", err)
	}
}

// Announcements returns the banners visible to an audience, in the language of the reader.
func (s *PlatformService) Announcements(ctx context.Context, isCreator bool, locale string) ([]domain.Announcement, error) {
	now := domain.Now()
	audience := "fans"
	if isCreator {
		audience = "creators"
	}
	rows, err := s.Store.Announcements.List(ctx, repository.Where("active = ? AND starts_at <= ? AND (ends_at IS NULL OR ends_at > ?)", true, now, now),
		repository.Where("audience IN ?", []string{"all", audience}), repository.Order("starts_at DESC"), repository.Limit(3))
	for i := range rows {
		rows[i] = rows[i].In(locale)
	}
	return rows, err
}
