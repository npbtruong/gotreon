package repository

import (
	"context"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
)

// Point is one bar or dot of a chart.
type Point struct {
	Label string
	Value int64
	Extra int64
}

func (s *Store) points(ctx context.Context, sql string, args ...any) ([]Point, error) {
	out := []Point{}
	return out, s.q(ctx).Raw(sql, args...).Scan(&out).Error
}

func (s *Store) number(ctx context.Context, sql string, args ...any) (n int64, err error) {
	err = s.q(ctx).Raw(sql, args...).Scan(&n).Error
	return
}

// month and day are the SQL keys of the reports in domain.HomeZone. The zone has no
// daylight saving time, so a fixed distance to the stored UTC is enough.
func month(column string) string { return "strftime('%Y-%m', " + column + ", '+7 hours')" }
func day(column string) string   { return "date(" + column + ", '+7 hours')" }

const collected = "status IN ('succeeded','partially_refunded','disputed')"

// MonthlyRecurring is the MRR of one page in its own currency.
func (s *Store) MonthlyRecurring(ctx context.Context, creatorID int64) (int64, error) {
	return s.number(ctx, "SELECT coalesce(sum(CASE WHEN cadence = 'annual' THEN price_minor / 12 ELSE price_minor END), 0) FROM memberships WHERE creator_id = ? AND kind = 'paid' AND status IN ('active','past_due') AND is_blocked = 0", creatorID)
}

// EarningsByMonth returns creator net per month, refunds deducted.
func (s *Store) EarningsByMonth(ctx context.Context, creatorID int64, since time.Time) ([]Point, error) {
	return s.points(ctx, "SELECT "+month("created_at")+" label, sum(amount) value FROM ledger_entries WHERE creator_id = ? AND created_at >= ? AND kind IN ('earning','refund','dispute','adjustment') GROUP BY 1 ORDER BY 1", creatorID, since)
}

func (s *Store) EarningsBetween(ctx context.Context, creatorID int64, from, to time.Time) (int64, error) {
	return s.number(ctx, "SELECT coalesce(sum(amount), 0) FROM ledger_entries WHERE creator_id = ? AND created_at >= ? AND created_at < ? AND kind IN ('earning','refund','dispute','adjustment')", creatorID, from, to)
}

// EarningsByTier and EarningsByKind split gross sales.
func (s *Store) EarningsByTier(ctx context.Context, creatorID int64, since time.Time) ([]Point, error) {
	return s.points(ctx, "SELECT coalesce(t.name, '') label, sum(p.creator_net) value, count(*) extra FROM payments p LEFT JOIN tiers t ON t.id = p.tier_id WHERE p.creator_id = ? AND p.created_at >= ? AND p."+collected+" GROUP BY p.tier_id ORDER BY value DESC", creatorID, since)
}

func (s *Store) EarningsByKind(ctx context.Context, creatorID int64, since time.Time) ([]Point, error) {
	return s.points(ctx, `SELECT CASE WHEN kind IN ('membership','renewal','upgrade') AND cadence = 'annual' THEN 'annual' WHEN kind IN ('membership','renewal','upgrade') THEN 'monthly' ELSE kind END label, sum(creator_net) value, count(*) extra
		FROM payments WHERE creator_id = ? AND created_at >= ? AND `+collected+` GROUP BY 1 ORDER BY value DESC`, creatorID, since)
}

// MemberFlow returns, per month, how many paid members joined and left.
func (s *Store) MemberFlow(ctx context.Context, creatorID int64, since time.Time) ([]Point, error) {
	return s.points(ctx, `SELECT `+month("created_at")+` label, sum(kind IN ('joined_paid','gift_redeemed','trial_started')) value, sum(kind IN ('ended','refunded') AND from_tier_id IS NOT NULL) extra
		FROM membership_events WHERE creator_id = ? AND created_at >= ? GROUP BY 1 ORDER BY 1`, creatorID, since)
}

// MemberStates counts members per state for the insight cards.
func (s *Store) MemberStates(ctx context.Context, creatorID int64) (map[string]int64, error) {
	rows, err := s.points(ctx, `SELECT CASE WHEN status = 'trialing' THEN 'trial' WHEN status = 'past_due' THEN 'retrying' WHEN status = 'paused' THEN 'paused' WHEN cancel_at_end = 1 THEN 'cancelling' ELSE kind END label, count(*) value
		FROM memberships WHERE creator_id = ? AND status <> 'ended' AND is_blocked = 0 GROUP BY 1`, creatorID)
	out := map[string]int64{}
	for _, r := range rows {
		out[r.Label] = r.Value
	}
	return out, err
}

func (s *Store) MembersByTier(ctx context.Context, creatorID int64) ([]Point, error) {
	return s.points(ctx, "SELECT t.name label, count(m.id) value FROM tiers t LEFT JOIN memberships m ON m.tier_id = t.id AND m.kind <> 'free' AND m.status <> 'ended' WHERE t.creator_id = ? AND t.status <> 'archived' GROUP BY t.id ORDER BY t.position", creatorID)
}

func (s *Store) ExitReasons(ctx context.Context, creatorID int64, since time.Time) ([]Point, error) {
	return s.points(ctx, "SELECT reason label, count(*) value FROM exit_surveys WHERE creator_id = ? AND created_at >= ? GROUP BY 1 ORDER BY value DESC", creatorID, since)
}

// ViewsByDay and ViewsBySource describe traffic.
func (s *Store) ViewsByDay(ctx context.Context, creatorID int64, since time.Time) ([]Point, error) {
	return s.points(ctx, "SELECT "+day("created_at")+" label, count(DISTINCT visitor) value FROM page_views WHERE creator_id = ? AND created_at >= ? GROUP BY 1 ORDER BY 1", creatorID, since)
}

func (s *Store) ViewsBySource(ctx context.Context, creatorID int64, since time.Time) ([]Point, error) {
	return s.points(ctx, "SELECT source label, count(*) value FROM page_views WHERE creator_id = ? AND created_at >= ? GROUP BY 1 ORDER BY value DESC LIMIT 8", creatorID, since)
}

// Balance splits the ledger into money that can be withdrawn now and later.
func (s *Store) Balance(ctx context.Context, creatorID int64, now time.Time) (available, pending int64, err error) {
	var r struct{ Available, Pending int64 }
	err = s.q(ctx).Raw("SELECT coalesce(sum(CASE WHEN available_at <= ? THEN amount ELSE 0 END), 0) available, coalesce(sum(CASE WHEN available_at > ? THEN amount ELSE 0 END), 0) pending FROM ledger_entries WHERE creator_id = ?", now, now, creatorID).Scan(&r).Error
	return r.Available, r.Pending, err
}

func (s *Store) UserCreatorBalance(ctx context.Context, userID int64) (int64, error) {
	return s.number(ctx, "SELECT coalesce(sum(amount), 0) FROM ledger_entries WHERE creator_id IN (SELECT id FROM creators WHERE user_id = ?)", userID)
}

// Statement is a monthly summary of a creator's ledger.
type Statement struct {
	Month                                          string
	Earnings, Refunds, Disputes, Payouts, Adjusted int64
}

func (r Statement) Net() int64 { return r.Earnings + r.Refunds + r.Disputes + r.Adjusted }

func (s *Store) Statements(ctx context.Context, creatorID int64) ([]Statement, error) {
	out := []Statement{}
	return out, s.q(ctx).Raw(`SELECT `+month("created_at")+` month, sum(CASE WHEN kind = 'earning' THEN amount ELSE 0 END) earnings, sum(CASE WHEN kind = 'refund' THEN amount ELSE 0 END) refunds,
		sum(CASE WHEN kind = 'dispute' THEN amount ELSE 0 END) disputes, sum(CASE WHEN kind IN ('payout','payout_reversal') THEN amount ELSE 0 END) payouts, sum(CASE WHEN kind = 'adjustment' THEN amount ELSE 0 END) adjusted
		FROM ledger_entries WHERE creator_id = ? GROUP BY 1 ORDER BY 1 DESC`, creatorID).Scan(&out).Error
}

// --- Platform-wide numbers (admin). Amounts are converted to US cents. ------------

const usd = "(CASE WHEN p.currency IN ('VND','JPY','KRW') THEN 100.0 ELSE 1.0 END) * cur.rate_to_usd"

// PlatformTotals are the KPI cards of the admin dashboard.
type PlatformTotals struct {
	Users, NewUsers, Creators, PublishedCreators, PaidMembers                                                                                                   int64
	Gross, Fees, PrevGross, MRR                                                                                                                                 int64
	OpenReports, OpenTickets, PendingPayouts, PendingVerifications, OpenDisputes, PendingAppeals, PendingPages, PendingNiches, OrdersToReview, RefundsToConfirm int64
}

func (s *Store) PlatformTotals(ctx context.Context, from, prev time.Time) (PlatformTotals, error) {
	var t PlatformTotals
	return t, s.q(ctx).Raw(`SELECT (SELECT count(*) FROM users WHERE status <> 'deleted') users, (SELECT count(*) FROM users WHERE created_at >= @from) new_users,
		(SELECT count(*) FROM creators) creators, (SELECT count(*) FROM creators WHERE status = 'published') published_creators, (SELECT count(*) FROM memberships WHERE `+paidAccess+`) paid_members,
		(SELECT cast(coalesce(sum((p.total - p.refunded) * `+usd+`), 0) AS integer) FROM payments p JOIN currencies cur ON cur.code = p.currency WHERE p.`+collected+` AND p.created_at >= @from) gross,
		(SELECT cast(coalesce(sum(p.platform_fee * `+usd+`), 0) AS integer) FROM payments p JOIN currencies cur ON cur.code = p.currency WHERE p.`+collected+` AND p.created_at >= @from) fees,
		(SELECT cast(coalesce(sum((p.total - p.refunded) * `+usd+`), 0) AS integer) FROM payments p JOIN currencies cur ON cur.code = p.currency WHERE p.`+collected+` AND p.created_at >= @prev AND p.created_at < @from) prev_gross,
		(SELECT cast(coalesce(sum((CASE WHEN p.cadence = 'annual' THEN p.price_minor / 12 ELSE p.price_minor END) * `+usd+`), 0) AS integer) FROM memberships p JOIN currencies cur ON cur.code = p.currency WHERE p.kind = 'paid' AND p.status IN ('active','past_due')) mrr,
		(SELECT count(*) FROM reports WHERE status = 'open') open_reports, (SELECT count(*) FROM support_tickets WHERE status = 'open') open_tickets,
		(SELECT count(*) FROM payouts WHERE status IN ('requested','processing')) pending_payouts, (SELECT count(*) FROM verifications WHERE status = 'pending') pending_verifications,
		(SELECT count(*) FROM disputes WHERE status = 'open') open_disputes, (SELECT count(*) FROM strikes WHERE appeal_status = 'pending') pending_appeals,
		(SELECT count(*) FROM creators WHERE status = 'draft' AND status_reason = 'pending_review') pending_pages, (SELECT count(*) FROM niches WHERE status = 'pending') pending_niches,
		(SELECT count(*) FROM checkouts WHERE status = 'review') orders_to_review, (SELECT count(*) FROM refunds WHERE unconfirmed = 1) refunds_to_confirm`,
		map[string]any{"from": from, "prev": prev}).Scan(&t).Error
}

// PlatformRevenue returns gross (value) and platform fees (extra) per month.
func (s *Store) PlatformRevenue(ctx context.Context, since time.Time) ([]Point, error) {
	return s.points(ctx, `SELECT `+month("p.created_at")+` label, cast(sum((p.total - p.refunded) * `+usd+`) AS integer) value, cast(sum(p.platform_fee * `+usd+`) AS integer) extra
		FROM payments p JOIN currencies cur ON cur.code = p.currency WHERE p.`+collected+` AND p.created_at >= ? GROUP BY 1 ORDER BY 1`, since)
}

func (s *Store) SignupsByMonth(ctx context.Context, since time.Time) ([]Point, error) {
	return s.points(ctx, "SELECT "+month("created_at")+" label, count(*) value FROM users WHERE created_at >= ? GROUP BY 1 ORDER BY 1", since)
}

// TopCreators ranks pages by gross sales in US cents.
func (s *Store) TopCreators(ctx context.Context, since time.Time, limit int) ([]Point, error) {
	return s.points(ctx, `SELECT c.name label, cast(sum(p.total * `+usd+`) AS integer) value, c.id extra FROM payments p JOIN creators c ON c.id = p.creator_id JOIN currencies cur ON cur.code = p.currency
		WHERE p.`+collected+` AND p.created_at >= ? GROUP BY c.id ORDER BY value DESC LIMIT ?`, since, limit)
}

// TableSizes feeds the system health screen.
func (s *Store) TableSizes(ctx context.Context) ([]Point, error) {
	return s.points(ctx, `SELECT 'users' label, count(*) value FROM users UNION ALL SELECT 'creators', count(*) FROM creators UNION ALL SELECT 'posts', count(*) FROM posts UNION ALL SELECT 'memberships', count(*) FROM memberships
		UNION ALL SELECT 'payments', count(*) FROM payments UNION ALL SELECT 'comments', count(*) FROM comments UNION ALL SELECT 'chat_messages', count(*) FROM chat_messages UNION ALL SELECT 'media', count(*) FROM media UNION ALL SELECT 'emails', count(*) FROM emails`)
}

// DatabaseBytes returns the size of the database file.
func (s *Store) DatabaseBytes(ctx context.Context) (int64, error) {
	return s.number(ctx, "SELECT page_count * page_size FROM pragma_page_count(), pragma_page_size()")
}

// Ping checks the connection.
func (s *Store) Ping(ctx context.Context) error {
	db, err := s.db.DB()
	if err != nil {
		return err
	}
	return db.PingContext(ctx)
}

// AutomationTargets lists the events that still wait for an automated message.
func (s *Store) AutomationTargets(ctx context.Context, a domain.Automation, now time.Time) ([]domain.MembershipEvent, error) {
	out := []domain.MembershipEvent{}
	return out, s.q(ctx).Where("creator_id = ? AND kind = ? AND created_at >= ? AND created_at <= ? AND id NOT IN (SELECT event_id FROM automation_runs WHERE automation_id = ?)",
		a.CreatorID, a.Trigger, a.CreatedAt, now.AddDate(0, 0, -a.DelayDays), a.ID).Preload("User").Order("id").Limit(100).Find(&out).Error
}
