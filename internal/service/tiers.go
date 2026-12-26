package service

import (
	"context"
	"slices"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
)

// TierService manages membership tiers, benefits and their monthly delivery.
type TierService struct{ Deps }

// List returns the tiers of a page with member counts.
func (s *TierService) List(ctx context.Context, creatorID int64, publishedOnly bool) ([]domain.Tier, error) {
	tiers, err := s.Store.Tiers.List(ctx, repository.Where("creator_id = ? AND status <> ?", creatorID, domain.TierArchived),
		repository.If(publishedOnly, repository.Where("status = ?", domain.TierPublished)), repository.With("Benefits"), repository.Order("position, price_minor"))
	if err != nil {
		return nil, err
	}
	counts, err := s.Store.TierCounts(ctx, creatorID)
	for i := range tiers {
		tiers[i].MemberCount = counts[tiers[i].ID]
	}
	return tiers, err
}

func (s *TierService) Get(ctx context.Context, creatorID, id int64) (*domain.Tier, error) {
	t, err := s.Store.Tiers.First(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID), repository.With("Benefits"))
	if err != nil {
		return nil, err
	}
	counts, err := s.Store.TierCounts(ctx, creatorID)
	t.MemberCount = counts[t.ID]
	return t, err
}

// Save creates or edits a tier. A price change only affects new members: current
// members keep the price stored in their membership.
func (s *TierService) Save(ctx context.Context, c *domain.Creator, t *domain.Tier, benefitIDs []int64) error {
	t.Name, t.CreatorID = strings.TrimSpace(t.Name), c.ID
	if t.Name == "" || len([]rune(t.Name)) > 60 {
		return domain.InvalidField("name", "Hãy nhập tên hạng (tối đa 60 ký tự)")
	}
	cur, err := s.Store.Currencies.Get(ctx, c.Currency)
	if err != nil {
		return err
	}
	if t.PriceMinor < cur.MinPrice {
		return domain.InvalidField("price", "Giá tối thiểu là "+domain.FormatMoney(cur.MinPrice, c.Currency))
	}
	if t.AnnualDiscount < 0 || t.AnnualDiscount > 50 || t.TrialDays < 0 || t.TrialDays > 30 || t.SeatLimit < 0 {
		return domain.Invalid("Giảm giá năm tối đa 50%, dùng thử tối đa 30 ngày")
	}
	if t.Status != domain.TierPublished {
		t.Status = domain.TierDraft
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		benefits, err := s.Store.Benefits.List(ctx, repository.Where("creator_id = ? AND id IN ?", c.ID, benefitIDs))
		if err != nil {
			return err
		}
		if t.ID == 0 {
			n, err := s.Store.Tiers.Count(ctx, repository.Where("creator_id = ? AND status <> ?", c.ID, domain.TierArchived))
			if err != nil {
				return err
			}
			if n >= 20 {
				return domain.Invalid("Mỗi trang có tối đa 20 hạng thành viên")
			}
			t.Position = int(n)
			err = s.Store.Tiers.Create(ctx, t)
			if err != nil {
				return err
			}
		} else if err := s.Store.Tiers.Save(ctx, t); err != nil {
			return err
		}
		if t.Recommended {
			if _, err := s.Store.Tiers.Update(ctx, map[string]any{"recommended": false}, repository.Where("creator_id = ? AND id <> ?", c.ID, t.ID)); err != nil {
				return err
			}
		}
		return repository.ReplaceLinks(ctx, s.Store, &domain.Tier{Model: domain.Model{ID: t.ID}}, "Benefits", benefits)
	})
}

// Archive hides a tier for ever. Members must be moved or have left first.
func (s *TierService) Archive(ctx context.Context, creatorID, id int64) error {
	t, err := s.Get(ctx, creatorID, id)
	if err != nil {
		return err
	}
	if t.MemberCount > 0 {
		return domain.Invalid("Hạng còn thành viên nên không thể xoá. Hãy chuyển sang bản nháp để ngừng nhận người mới.")
	}
	_, err = s.Store.Tiers.Update(ctx, map[string]any{"status": domain.TierArchived}, repository.ByID(id))
	return err
}

// Move swaps a tier with its neighbour.
func (s *TierService) Move(ctx context.Context, creatorID, id int64, up bool) error {
	tiers, err := s.List(ctx, creatorID, false)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(tiers, func(t domain.Tier) bool { return t.ID == id })
	j := i + 1
	if up {
		j = i - 1
	}
	if i < 0 || j < 0 || j >= len(tiers) {
		return nil
	}
	tiers[i], tiers[j] = tiers[j], tiers[i]
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		for p, t := range tiers {
			if _, err := s.Store.Tiers.Update(ctx, map[string]any{"position": p}, repository.ByID(t.ID)); err != nil {
				return err
			}
		}
		return nil
	})
}

// --- Benefits ---------------------------------------------------------------------

func (s *TierService) Benefits(ctx context.Context, creatorID int64) ([]domain.Benefit, error) {
	return s.Store.Benefits.List(ctx, repository.Where("creator_id = ?", creatorID), repository.Order("id"))
}

func (s *TierService) SaveBenefit(ctx context.Context, creatorID int64, b domain.Benefit) error {
	if b.Title = strings.TrimSpace(b.Title); b.Title == "" {
		return domain.InvalidField("title", "Hãy nhập tên quyền lợi")
	}
	if !slices.Contains([]string{"digital", "physical", "community", "event", "credit"}, b.Kind) {
		b.Kind = "digital"
	}
	if b.ID != 0 {
		_, err := s.Store.Benefits.Update(ctx, map[string]any{"title": b.Title, "description": b.Description, "kind": b.Kind, "deliverable": b.Deliverable}, repository.Where("id = ? AND creator_id = ?", b.ID, creatorID))
		return err
	}
	b.CreatorID = creatorID
	return s.Store.Benefits.Create(ctx, &b)
}

func (s *TierService) DeleteBenefit(ctx context.Context, creatorID, id int64) error {
	b, err := s.Store.Benefits.First(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	if err != nil {
		return err
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.Store.UnlinkBenefit(ctx, b.ID); err != nil {
			return err
		}
		if _, err := s.Store.Deliveries.Delete(ctx, repository.Where("benefit_id = ?", id)); err != nil {
			return err
		}
		_, err := s.Store.Benefits.Delete(ctx, repository.ByID(id))
		return err
	})
}

// Eligible lists who should receive a benefit in a month (YYYY-MM).
func (s *TierService) Eligible(ctx context.Context, creatorID, benefitID int64, period string) ([]repository.Eligibility, error) {
	return s.Store.EligibleMembers(ctx, creatorID, benefitID, period)
}

// Deliver marks or unmarks a benefit as delivered.
func (s *TierService) Deliver(ctx context.Context, creatorID, benefitID, membershipID, by int64, period, tracking string, done bool) error {
	if ok, err := s.Store.Benefits.Exists(ctx, repository.Where("id = ? AND creator_id = ?", benefitID, creatorID)); err != nil || !ok {
		return domain.ErrNotFound
	}
	if ok, err := s.Store.Memberships.Exists(ctx, repository.Where("id = ? AND creator_id = ?", membershipID, creatorID)); err != nil || !ok {
		return domain.ErrNotFound
	}
	key := repository.Where("benefit_id = ? AND membership_id = ? AND period = ?", benefitID, membershipID, period)
	if !done {
		_, err := s.Store.Deliveries.Delete(ctx, key)
		return err
	}
	fresh, err := s.Store.Deliveries.CreateIgnore(ctx, &domain.BenefitDelivery{BenefitID: benefitID, MembershipID: membershipID, Period: period, Tracking: tracking, DeliveredBy: by})
	if err == nil && !fresh && tracking != "" {
		_, err = s.Store.Deliveries.Update(ctx, map[string]any{"tracking": tracking}, key)
	}
	return err
}
