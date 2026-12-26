package service

import (
	"context"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
)

// PromotionService manages offers, discount codes and extended trials.
type PromotionService struct{ Deps }

func (s *PromotionService) List(ctx context.Context, creatorID int64) ([]domain.Promotion, error) {
	return s.Store.Promotions.List(ctx, repository.Where("creator_id = ?", creatorID), repository.With("Tier"), repository.Order("active DESC, id DESC"))
}

func (s *PromotionService) Save(ctx context.Context, creatorID int64, p *domain.Promotion) error {
	p.CreatorID = creatorID
	p.Title = strings.TrimSpace(p.Title)
	p.Code = strings.ToUpper(strings.TrimSpace(p.Code))
	if p.Title == "" {
		return domain.InvalidField("title", "Hãy đặt tên chương trình")
	}
	switch p.Kind {
	case "discount":
		if p.PercentOff < 5 || p.PercentOff > 90 {
			return domain.InvalidField("percent_off", "Mức giảm phải từ 5% đến 90%")
		}
		p.Periods, p.TrialDays = max(1, min(12, p.Periods)), 0
	case "trial":
		if p.TrialDays < 3 || p.TrialDays > 60 {
			return domain.InvalidField("trial_days", "Dùng thử từ 3 đến 60 ngày")
		}
		p.PercentOff, p.Scope = 0, "membership"
	default:
		return domain.InvalidField("kind", "Loại khuyến mãi không hợp lệ")
	}
	if p.Scope != "shop" {
		p.Scope = "membership"
	} else if p.Code == "" {
		return domain.InvalidField("code", "Khuyến mãi cửa hàng cần có mã")
	}
	if p.EndsAt != nil && !p.EndsAt.After(p.StartsAt) {
		return domain.InvalidField("ends_at", "Ngày kết thúc phải sau ngày bắt đầu")
	}
	if p.TierID != nil {
		if ok, err := s.Store.Tiers.Exists(ctx, repository.Where("id = ? AND creator_id = ?", *p.TierID, creatorID)); err != nil || !ok {
			return domain.InvalidField("tier_id", "Hạng không hợp lệ")
		}
	}
	if p.Code != "" {
		if !domain.ValidSlug(strings.ToLower(p.Code)) {
			return domain.InvalidField("code", "Mã gồm 3–40 chữ cái, số hoặc gạch nối")
		}
		if ok, err := s.Store.Promotions.Exists(ctx, repository.Where("creator_id = ? AND code = ? AND active = ? AND id <> ?", creatorID, p.Code, true, p.ID)); err != nil || ok {
			return domain.InvalidField("code", "Mã này đang được dùng cho chương trình khác")
		}
	} else if !p.Retention && p.Active {
		// Two public offers at once would make the price ambiguous.
		if ok, err := s.Store.Promotions.Exists(ctx, repository.Where("creator_id = ? AND code = '' AND retention = ? AND active = ? AND id <> ? AND (ends_at IS NULL OR ends_at > ?)", creatorID, false, true, p.ID, domain.Now())); err != nil || ok {
			return domain.Invalid("Mỗi thời điểm chỉ có một ưu đãi công khai. Hãy kết thúc ưu đãi cũ hoặc dùng mã.")
		}
	}
	if p.StartsAt.IsZero() {
		p.StartsAt = domain.Now()
	}
	if p.ID == 0 {
		return s.Store.Promotions.Create(ctx, p)
	}
	return s.Store.Promotions.Save(ctx, p)
}

func (s *PromotionService) Toggle(ctx context.Context, creatorID, id int64) error {
	n, err := s.Store.Promotions.Update(ctx, map[string]any{"active": repository.Expr("1 - active")}, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	if err == nil && n == 0 {
		return domain.ErrNotFound
	}
	return err
}

// Find returns the offer that applies to a purchase. Without a code the public
// offer is used. A wrong code is an error; no public offer is not.
func (s *PromotionService) Find(ctx context.Context, creatorID, userID int64, tierID *int64, scope, code string) (*domain.Promotion, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	rows, err := s.Store.Promotions.List(ctx, repository.Where("creator_id = ? AND scope = ? AND code = ? AND active = ? AND retention = ?", creatorID, scope, code, true, false), repository.Order("percent_off DESC"))
	if err != nil {
		return nil, err
	}
	for i := range rows {
		p := &rows[i]
		if !p.Usable(domain.Now()) || p.TierID != nil && (tierID == nil || *p.TierID != *tierID) {
			continue
		}
		used, err := s.Store.Redemptions.Exists(ctx, repository.Where("promotion_id = ? AND user_id = ?", p.ID, userID))
		if err != nil {
			return nil, err
		}
		if !used {
			return p, nil
		}
		if code != "" {
			return nil, domain.InvalidField("code", "Bạn đã dùng mã này rồi")
		}
	}
	if code != "" {
		return nil, domain.InvalidField("code", "Mã giảm giá không hợp lệ hoặc đã hết hạn")
	}
	return nil, nil
}

// Public returns the banner offer of a page.
func (s *PromotionService) Public(ctx context.Context, creatorID int64) (*domain.Promotion, error) {
	now := domain.Now()
	return s.Store.Promotions.Maybe(ctx, repository.Where("creator_id = ? AND scope = 'membership' AND code = '' AND retention = ? AND active = ? AND starts_at <= ? AND (ends_at IS NULL OR ends_at > ?) AND (max_redemptions = 0 OR redeemed < max_redemptions)", creatorID, false, true, now, now), repository.With("Tier"))
}

// Retention returns the offer shown when a member is about to cancel.
func (s *PromotionService) Retention(ctx context.Context, creatorID, userID int64) (*domain.Promotion, error) {
	p, err := s.Store.Promotions.Maybe(ctx, repository.Where("creator_id = ? AND retention = ? AND active = ? AND kind = 'discount'", creatorID, true, true))
	if err != nil || p == nil || !p.Usable(domain.Now()) {
		return nil, err
	}
	used, err := s.Store.Redemptions.Exists(ctx, repository.Where("promotion_id = ? AND user_id = ?", p.ID, userID))
	if err != nil || used {
		return nil, err
	}
	return p, nil
}

// Redeem records the use of a promotion; the conditional update enforces the cap.
func (s *PromotionService) Redeem(ctx context.Context, p *domain.Promotion, userID, saved int64) error {
	n, err := s.Store.Promotions.Update(ctx, map[string]any{"redeemed": repository.Expr("redeemed + 1")}, repository.Where("id = ? AND (max_redemptions = 0 OR redeemed < max_redemptions)", p.ID))
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.Invalid("Khuyến mãi đã hết lượt sử dụng")
	}
	return s.Store.Redemptions.Create(ctx, &domain.PromotionRedemption{PromotionID: p.ID, UserID: userID, SavedMinor: saved})
}
