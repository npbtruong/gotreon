package service

import (
	"context"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
)

// InsightService computes the creator analytics.
type InsightService struct{ Deps }

// Months fills gaps so that every month of a chart has a point.
func Months(points []repository.Point, n int) []repository.Point {
	byLabel := map[string]repository.Point{}
	for _, p := range points {
		byLabel[p.Label] = p
	}
	out := make([]repository.Point, 0, n)
	first := monthStart(domain.Now())
	for i := n - 1; i >= 0; i-- {
		label := first.AddDate(0, -i, 0).Format("2006-01")
		p := byLabel[label]
		p.Label = label
		out = append(out, p)
	}
	return out
}

// Days fills gaps in a daily series.
func Days(points []repository.Point, n int) []repository.Point {
	byLabel := map[string]repository.Point{}
	for _, p := range points {
		byLabel[p.Label] = p
	}
	out := make([]repository.Point, 0, n)
	for i := n - 1; i >= 0; i-- {
		label := domain.Now().AddDate(0, 0, -i).Format(time.DateOnly)
		p := byLabel[label]
		p.Label = label
		out = append(out, p)
	}
	return out
}

func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// Overview is the studio home.
type Overview struct {
	ThisMonth, LastMonth, MRR int64
	Available, Pending        int64
	States                    map[string]int64
	Earnings                  []repository.Point
	Events                    []domain.MembershipEvent
	TopPosts                  []domain.Post
	Visitors                  int64
}

// Change is the percentage against last month.
func (o Overview) Change() int {
	if o.LastMonth == 0 {
		return 0
	}
	return int((o.ThisMonth - o.LastMonth) * 100 / o.LastMonth)
}

func (s *InsightService) Overview(ctx context.Context, creatorID int64) (o Overview, err error) {
	now := domain.Now()
	month := monthStart(now)
	if o.ThisMonth, err = s.Store.EarningsBetween(ctx, creatorID, month, now.AddDate(0, 0, 1)); err != nil {
		return
	}
	if o.LastMonth, err = s.Store.EarningsBetween(ctx, creatorID, month.AddDate(0, -1, 0), month); err != nil {
		return
	}
	if o.MRR, err = s.Store.MonthlyRecurring(ctx, creatorID); err != nil {
		return
	}
	if o.Available, o.Pending, err = s.Store.Balance(ctx, creatorID, now); err != nil {
		return
	}
	if o.States, err = s.Store.MemberStates(ctx, creatorID); err != nil {
		return
	}
	pts, err := s.Store.EarningsByMonth(ctx, creatorID, month.AddDate(0, -11, 0))
	if err != nil {
		return
	}
	o.Earnings = Months(pts, 12)
	if o.Events, err = s.Store.MemberEvents.List(ctx, repository.Where("creator_id = ?", creatorID), repository.With("User", "Tier"), repository.Order("id DESC"), repository.Limit(8)); err != nil {
		return
	}
	if o.TopPosts, err = s.TopPosts(ctx, creatorID, 5); err != nil {
		return
	}
	days, err := s.Store.ViewsByDay(ctx, creatorID, now.AddDate(0, 0, -30))
	for _, d := range days {
		o.Visitors += d.Value
	}
	return
}

func (s *InsightService) TopPosts(ctx context.Context, creatorID int64, limit int) ([]domain.Post, error) {
	return s.Store.Posts.List(ctx, repository.Where("creator_id = ? AND status = ?", creatorID, domain.PostPublished), repository.Order("like_count * 2 + comment_count * 3 + view_count DESC, id DESC"), repository.Limit(limit))
}

// Report is the insights screen.
type Report struct {
	Earnings, ByTier, ByKind, Flow, Members, Reasons, Views, Sources []repository.Point
	States                                                           map[string]int64
	MRR                                                              int64
	Surveys                                                          []domain.ExitSurvey
	Posts                                                            []domain.Post
	Churn                                                            int // % of paid members lost this month
}

func (s *InsightService) Report(ctx context.Context, creatorID int64, months int) (r Report, err error) {
	since := monthStart(domain.Now()).AddDate(0, 1-months, 0)
	load := func(dst *[]repository.Point, fn func() ([]repository.Point, error)) {
		if err == nil {
			*dst, err = fn()
		}
	}
	load(&r.Earnings, func() ([]repository.Point, error) { return s.Store.EarningsByMonth(ctx, creatorID, since) })
	load(&r.ByTier, func() ([]repository.Point, error) { return s.Store.EarningsByTier(ctx, creatorID, since) })
	load(&r.ByKind, func() ([]repository.Point, error) { return s.Store.EarningsByKind(ctx, creatorID, since) })
	load(&r.Flow, func() ([]repository.Point, error) { return s.Store.MemberFlow(ctx, creatorID, since) })
	load(&r.Members, func() ([]repository.Point, error) { return s.Store.MembersByTier(ctx, creatorID) })
	load(&r.Reasons, func() ([]repository.Point, error) { return s.Store.ExitReasons(ctx, creatorID, since) })
	load(&r.Views, func() ([]repository.Point, error) {
		return s.Store.ViewsByDay(ctx, creatorID, domain.Now().AddDate(0, 0, -30))
	})
	load(&r.Sources, func() ([]repository.Point, error) {
		return s.Store.ViewsBySource(ctx, creatorID, domain.Now().AddDate(0, 0, -30))
	})
	if err != nil {
		return
	}
	r.Earnings, r.Flow, r.Views = Months(r.Earnings, months), Months(r.Flow, months), Days(r.Views, 30)
	if r.States, err = s.Store.MemberStates(ctx, creatorID); err != nil {
		return
	}
	if r.MRR, err = s.Store.MonthlyRecurring(ctx, creatorID); err != nil {
		return
	}
	if r.Surveys, err = s.Store.ExitSurveys.List(ctx, repository.Where("creator_id = ? AND comment <> ''", creatorID), repository.With("User"), repository.Order("id DESC"), repository.Limit(10)); err != nil {
		return
	}
	if r.Posts, err = s.TopPosts(ctx, creatorID, 15); err != nil {
		return
	}
	paid := r.States["paid"] + r.States["retrying"] + r.States["cancelling"]
	if lost := r.Flow[len(r.Flow)-1].Extra; lost > 0 {
		r.Churn = int(lost * 100 / (paid + lost))
	}
	return
}
