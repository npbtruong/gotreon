// Package jobs runs the periodic background work. Every job is idempotent and
// takes a distributed lock, so several instances can share one Redis.
package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/cache"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
)

// Job is one unit of periodic work; Run returns how many items it handled.
type Job struct {
	Name, Schedule, Label string
	Run                   func(context.Context) (int, error)
}

type Scheduler struct {
	cron  *cron.Cron
	log   *slog.Logger
	store *repository.Store
	cache cache.Store
	Jobs  []Job
}

func New(s *service.Services, store *repository.Store, c cache.Store, log *slog.Logger) *Scheduler {
	return &Scheduler{cron: cron.New(cron.WithLocation(time.UTC)), log: log, store: store, cache: c, Jobs: []Job{
		{"publish-posts", "@every 20s", "Đăng bài đã hẹn giờ", s.Posts.PublishDue},
		{"fan-out", "@every 10s", "Báo bài mới cho thành viên", s.Posts.FanOut},
		{"emails", "@every 10s", "Gửi email trong hàng đợi", s.Notify.DeliverEmails},
		{"webhooks", "@every 10s", "Gửi webhook", s.Developer.DeliverWebhooks},
		{"automations", "@every 1m", "Tin nhắn tự động", s.Automations.Run},
		{"renewals", "@every 1m", "Gia hạn, thử lại và kết thúc gói", s.Memberships.RenewDue},
		{"checkouts", "@every 1m", "Đối chiếu đơn VNPay, MoMo và hoàn tiền đơn lỗi", s.Checkouts.Sweep},
		{"progress", "@every 5m", "Cột mốc, mục tiêu, giới thiệu", s.Creators.CheckProgress},
		{"reminders", "@every 1h", "Nhắc gia hạn", s.Memberships.RemindRenewals},
		{"privacy", "@every 5m", "Xuất và xoá dữ liệu cá nhân", s.Users.ProcessPrivacy},
		{"auto-payouts", "0 3 5 * *", "Chi trả tự động ngày 5 hằng tháng", s.Payouts.AutoRequest},
		{"housekeeping", "@every 6h", "Dọn phiên và token hết hạn", s.Users.Housekeeping},
	}}
}

// Start schedules everything until ctx is done.
func (s *Scheduler) Start(ctx context.Context) error {
	for _, j := range s.Jobs {
		if _, err := s.cron.AddFunc(j.Schedule, func() { _, _ = s.execute(ctx, j) }); err != nil {
			return fmt.Errorf("schedule %s: %w", j.Name, err)
		}
	}
	s.cron.Start()
	return nil
}

// Stop waits for the running jobs.
func (s *Scheduler) Stop() { <-s.cron.Stop().Done() }

// RunNow executes a job on demand from the admin panel.
func (s *Scheduler) RunNow(ctx context.Context, name string) (int, error) {
	for _, j := range s.Jobs {
		if j.Name == name {
			return s.execute(ctx, j)
		}
	}
	return 0, domain.ErrNotFound
}

func (s *Scheduler) execute(ctx context.Context, j Job) (n int, err error) {
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	ok, err := s.cache.SetNX(ctx, "job:"+j.Name, 5*time.Minute)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, domain.Invalid("Tác vụ đang chạy")
	}
	defer func() { _ = s.cache.Delete(context.WithoutCancel(ctx), "job:"+j.Name) }()
	start := time.Now()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
		if err == nil && n == 0 {
			return // idle runs are not worth a row
		}
		run := &domain.JobRun{Name: j.Name, Status: "ok", Affected: n, Millis: time.Since(start).Milliseconds()}
		if err != nil {
			run.Status, run.Error = "failed", err.Error()
			s.log.Error("job failed", "job", j.Name, "err", err)
		}
		if serr := s.store.JobRuns.Create(context.WithoutCancel(ctx), run); serr != nil {
			s.log.Error("record job run", "err", serr)
		}
	}()
	return j.Run(ctx)
}
