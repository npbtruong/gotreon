package repository

import (
	"context"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/npbtruong/gotreon/internal/domain"
)

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func set(ids []int64) map[int64]bool {
	m := make(map[int64]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	return m
}

// counts scans "SELECT id, n" rows into a map.
func (s *Store) counts(ctx context.Context, sql string, args ...any) (map[int64]int64, error) {
	var rows []struct{ ID, N int64 }
	err := s.q(ctx).Raw(sql, args...).Scan(&rows).Error
	out := make(map[int64]int64, len(rows))
	for _, r := range rows {
		out[r.ID] = r.N
	}
	return out, err
}

const paidAccess = "kind <> 'free' AND tier_id IS NOT NULL AND is_blocked = 0 AND status IN ('active','trialing','past_due')"

// TierCounts counts current members per tier.
func (s *Store) TierCounts(ctx context.Context, creatorID int64) (map[int64]int64, error) {
	return s.counts(ctx, "SELECT tier_id id, count(*) n FROM memberships WHERE creator_id = ? AND kind <> 'free' AND tier_id IS NOT NULL AND status <> 'ended' GROUP BY tier_id", creatorID)
}

// TierSeats counts the occupied seats of a limited tier. Paused members keep theirs,
// and so do members who will return from a gift.
func (s *Store) TierSeats(ctx context.Context, tierID int64) (int64, error) {
	return s.Memberships.Count(ctx, Where("(tier_id = ? OR own_tier_id = ?) AND kind <> 'free' AND status <> 'ended'", tierID, tierID))
}

// loose columns have nothing to do with access or money. They are changed with a
// plain Update, never by SaveMembership, so ticking a box cannot stop a renewal.
var loose = []string{"email_posts", "notify_posts", "creator_note"}

// SaveMembership writes a membership unless somebody else changed it since it was
// read. Without this check a slow request could bring back access that a refund, a
// block or a renewal has just taken away.
func (s *Store) SaveMembership(ctx context.Context, m *domain.Membership) error {
	seen := m.Version
	m.Version++
	res := s.q(ctx).Model(m).Where("version = ?", seen).Select("*").Omit(append([]string{clause.Associations, "created_at"}, loose...)...).Updates(m)
	if res.Error == nil && res.RowsAffected == 0 {
		m.Version = seen
		return domain.ErrConflict
	}
	return mapErr(res.Error)
}

// ChangeMembership changes single columns that matter for access or money, so that
// copies read earlier are stale.
func (s *Store) ChangeMembership(ctx context.Context, values map[string]any, scopes ...Scope) error {
	values["version"] = Expr("version + 1")
	_, err := s.Memberships.Update(ctx, values, scopes...)
	return err
}

func (s *Store) RefreshMemberCounts(ctx context.Context, creatorID int64) error {
	return s.q(ctx).Exec(`UPDATE creators SET member_count = (SELECT count(*) FROM memberships WHERE creator_id = ? AND status <> 'ended' AND is_blocked = 0),
		paid_count = (SELECT count(*) FROM memberships WHERE creator_id = ? AND `+paidAccess+`) WHERE id = ?`, creatorID, creatorID, creatorID).Error
}

// DueMemberships lists memberships to renew, resume or end.
func (s *Store) DueMemberships(ctx context.Context, now time.Time, limit int) ([]int64, error) {
	ids := []int64{}
	return ids, s.q(ctx).Raw(`SELECT id FROM memberships WHERE (kind <> 'free' AND status IN ('active','trialing') AND period_end <= ?)
		OR (status = 'past_due' AND next_retry_at <= ?) OR (status = 'paused' AND paused_until <= ?) OR (gift_until <= ? AND status <> 'paused') ORDER BY id LIMIT ?`, now, now, now, now, limit).Scan(&ids).Error
}

// supported is all that a member paid to the page (membership, shop and gifts) before
// tax, without what was refunded.
const supported = `(SELECT cast(coalesce(sum(round(1.0 * (p.total - p.refunded) * (p.total - p.tax) / p.total)), 0) AS integer)
	FROM payments p WHERE p.user_id = memberships.user_id AND p.creator_id = memberships.creator_id AND p.` + collected + `)`

// WithSupported fills Membership.Supported.
func WithSupported() Scope {
	return func(db *gorm.DB) *gorm.DB { return db.Select("memberships.*, " + supported + " AS supported") }
}

// AudienceFilter mirrors the filters of the audience screen.
type AudienceFilter struct {
	Kind        string         `form:"kind"` // paid | free | trial | gift | retrying | paused | cancelling | former | annual | blocked
	Query       string         `form:"q"`
	TierID      int64          `form:"tier"`
	PromotionID int64          `form:"promo"`
	JoinedFrom  string         `form:"from"` // days in Zone
	JoinedTo    string         `form:"to"`
	Zone        *time.Location `form:"-"`
	MinLifetime int64          `form:"-"`
	Sort        string         `form:"sort"`
}

func (s *Store) audience(ctx context.Context, creatorID int64, f AudienceFilter) *gorm.DB {
	q := s.q(ctx).Model(&domain.Membership{}).Where("creator_id = ?", creatorID)
	if f.Kind != "blocked" {
		q = q.Where("is_blocked = 0")
	}
	switch f.Kind {
	case "":
		q = q.Where("status <> 'ended'")
	case "paid":
		q = q.Where("kind = 'paid' AND status IN ('active','past_due')")
	case "free":
		q = q.Where("kind = 'free' AND status = 'active'")
	case "trial":
		q = q.Where("status = 'trialing'")
	case "gift":
		q = q.Where("kind = 'gift' AND status = 'active'")
	case "retrying":
		q = q.Where("status = 'past_due'")
	case "paused":
		q = q.Where("status = 'paused'")
	case "cancelling":
		q = q.Where("cancel_at_end = 1 AND kind <> 'free'")
	case "former":
		q = q.Where("ended_at IS NOT NULL AND kind = 'free'")
	case "annual":
		q = q.Where("kind = 'paid' AND cadence = 'annual' AND status <> 'ended'")
	case "blocked":
		q = q.Where("is_blocked = 1")
	}
	if f.Query != "" {
		q = q.Where("user_id IN (?)", Like(f.Query, "display_name", "email", "username")(s.q(ctx).Model(&domain.User{}).Select("id")))
	}
	if f.TierID != 0 {
		q = q.Where("tier_id = ?", f.TierID)
	}
	if f.PromotionID != 0 {
		q = q.Where("user_id IN (SELECT user_id FROM promotion_redemptions WHERE promotion_id = ?)", f.PromotionID)
	}
	if f.Zone == nil {
		f.Zone = domain.HomeZone
	}
	from, to := domain.Days(f.JoinedFrom, f.JoinedTo, f.Zone)
	if from != nil {
		q = q.Where("joined_at >= ?", from)
	}
	if to != nil {
		q = q.Where("joined_at < ?", to)
	}
	if f.MinLifetime > 0 {
		q = q.Where(supported+" >= ?", f.MinLifetime)
	}
	return q
}

func (s *Store) Audience(ctx context.Context, creatorID int64, f AudienceFilter, page, perPage int) (domain.Page[domain.Membership], error) {
	p := domain.Page[domain.Membership]{Number: max(1, page), PerPage: perPage}
	if err := s.audience(ctx, creatorID, f).Count(&p.Total).Error; err != nil {
		return p, err
	}
	order := map[string]string{"lifetime": "supported DESC, id DESC", "oldest": "joined_at, id", "price": "price_minor DESC, id DESC"}[f.Sort]
	if order == "" {
		order = "joined_at DESC, id DESC"
	}
	return p, WithSupported()(s.audience(ctx, creatorID, f)).Preload("User").Preload("Tier").Preload("Address").Order(order).Limit(perPage).Offset((p.Number - 1) * perPage).Find(&p.Items).Error
}

func (s *Store) AudienceAll(ctx context.Context, creatorID int64, f AudienceFilter) ([]domain.Membership, error) {
	out := []domain.Membership{}
	return out, WithSupported()(s.audience(ctx, creatorID, f)).Preload("User").Preload("Tier").Order("joined_at").Find(&out).Error
}

// TierNames maps users to the name of their tier, for comment badges.
func (s *Store) TierNames(ctx context.Context, creatorID int64, users []int64) (map[int64]string, error) {
	var rows []struct {
		UserID int64
		Name   string
	}
	err := s.q(ctx).Raw("SELECT m.user_id, t.name FROM memberships m JOIN tiers t ON t.id = m.tier_id WHERE m.id IN (SELECT id FROM memberships WHERE creator_id = ? AND user_id IN ? AND "+paidAccess+")", creatorID, users).Scan(&rows).Error
	out := map[int64]string{}
	for _, r := range rows {
		out[r.UserID] = r.Name
	}
	return out, err
}

// Eligibility is one member who should receive a benefit in a month.
type Eligibility struct {
	MembershipID                 int64
	DisplayName, Email, TierName string
	Address, Phone, Tracking     string
	Delivered                    bool
}

// EligibleMembers lists members whose tier includes the benefit and whose paid
// period overlaps the month. Trials do not count.
func (s *Store) EligibleMembers(ctx context.Context, creatorID, benefitID int64, period string) ([]Eligibility, error) {
	month, err := time.ParseInLocation("2006-01", period, domain.HomeZone)
	if err != nil {
		return nil, domain.Invalid("Tháng không hợp lệ")
	}
	out := []Eligibility{}
	return out, s.q(ctx).Raw(`SELECT m.id membership_id, u.display_name, u.email, t.name tier_name, d.id IS NOT NULL delivered, coalesce(d.tracking, '') tracking, coalesce(a.phone, '') phone,
		CASE WHEN a.id IS NULL THEN '' ELSE a.full_name || ', ' || a.line1 || CASE WHEN a.line2 <> '' THEN ', ' || a.line2 ELSE '' END || ', ' || a.city || ' ' || coalesce(a.postcode, '') || ', ' || a.country END address
		FROM memberships m JOIN users u ON u.id = m.user_id JOIN tiers t ON t.id = m.tier_id JOIN tier_benefits tb ON tb.tier_id = t.id AND tb.benefit_id = ?
		LEFT JOIN addresses a ON a.id = m.address_id LEFT JOIN benefit_deliveries d ON d.membership_id = m.id AND d.benefit_id = tb.benefit_id AND d.period = ?
		WHERE m.creator_id = ? AND m.kind <> 'free' AND m.status IN ('active','past_due') AND m.is_blocked = 0 AND m.period_start < ? AND m.period_end >= ? ORDER BY delivered, u.display_name`,
		benefitID, period, creatorID, domain.MonthStart(month, 1), domain.MonthStart(month, 0)).Scan(&out).Error
}

func (s *Store) UnlinkBenefit(ctx context.Context, id int64) error {
	return s.q(ctx).Exec("DELETE FROM tier_benefits WHERE benefit_id = ?", id).Error
}

// QualifiedReferrals lists referrals whose page reached the paid-member goal. Only
// members whose payment was kept until the hold ended count: gifts, trials and
// refunded payments cost nothing and would turn the bonus into free money.
func (s *Store) QualifiedReferrals(ctx context.Context, threshold int, before time.Time) ([]domain.Referral, error) {
	return s.Referrals.List(ctx, Where(`status <> 'rewarded' AND user_id IN (SELECT c.user_id FROM creators c JOIN payments p ON p.creator_id = c.id
		WHERE p.status = 'succeeded' AND p.kind IN ('membership','renewal','upgrade') AND p.created_at <= ? GROUP BY c.id HAVING count(DISTINCT p.user_id) >= ?)`, before, max(1, threshold)),
		Where("status = 'joined' OR referrer_id IN (SELECT user_id FROM creators)"))
}
