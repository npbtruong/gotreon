package service

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
)

// AutomationService sends the messages creators configure once and forget.
type AutomationService struct {
	Deps
	messages *MessageService
	notify   *NotifyService
	platform *PlatformService
}

func (s *AutomationService) List(ctx context.Context, creatorID int64) ([]domain.Automation, error) {
	return s.Store.Automations.List(ctx, repository.Where("creator_id = ?", creatorID), repository.With("Promotion"), repository.Order("id"))
}

func (s *AutomationService) Save(ctx context.Context, creatorID int64, a domain.Automation) error {
	a.Subject, a.Body = strings.TrimSpace(a.Subject), strings.TrimSpace(a.Body)
	if a.Subject == "" || a.Body == "" || len([]rune(a.Body)) > 5000 {
		return domain.Invalid("Hãy nhập tiêu đề và nội dung")
	}
	if !slices.ContainsFunc(domain.AutomationTriggers, func(t domain.PermissionInfo) bool { return t.Key == a.Trigger }) || a.DelayDays < 0 || a.DelayDays > 365 {
		return domain.Invalid("Điều kiện kích hoạt không hợp lệ")
	}
	if a.PromotionID != nil {
		if ok, err := s.Store.Promotions.Exists(ctx, repository.Where("id = ? AND creator_id = ?", *a.PromotionID, creatorID)); err != nil || !ok {
			return domain.ErrNotFound
		}
	}
	a.CreatorID = creatorID
	if a.ID == 0 {
		return s.Store.Automations.Create(ctx, &a)
	}
	n, err := s.Store.Automations.Update(ctx, map[string]any{"trigger": a.Trigger, "delay_days": a.DelayDays, "subject": a.Subject, "body": a.Body, "promotion_id": a.PromotionID, "enabled": a.Enabled}, repository.Where("id = ? AND creator_id = ?", a.ID, creatorID))
	if err == nil && n == 0 {
		return domain.ErrNotFound
	}
	return err
}

func (s *AutomationService) Delete(ctx context.Context, creatorID, id int64) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		n, err := s.Store.Automations.Delete(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID))
		if err != nil || n == 0 {
			return err
		}
		_, err = s.Store.AutomationRuns.Delete(ctx, repository.Where("automation_id = ?", id))
		return err
	})
}

// Run sends every due automated message exactly once per event.
func (s *AutomationService) Run(ctx context.Context) (int, error) {
	if !s.platform.Enabled(ctx, domain.FlagAutomation, 0) {
		return 0, nil
	}
	rows, err := s.Store.Automations.List(ctx, repository.Where("enabled = ?", true), repository.With("Promotion"))
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, a := range rows {
		events, err := s.Store.AutomationTargets(ctx, a, domain.Now())
		if err != nil {
			return sent, err
		}
		if len(events) == 0 {
			continue
		}
		c, err := s.Store.Creators.Get(ctx, a.CreatorID, repository.With("User"))
		if err != nil {
			return sent, err
		}
		for _, e := range events {
			fresh, err := s.Store.AutomationRuns.CreateIgnore(ctx, &domain.AutomationRun{AutomationID: a.ID, EventID: e.ID})
			if err != nil {
				return sent, err
			}
			if !fresh || e.User == nil || e.User.Status != domain.UserActive || c.Status != domain.CreatorPublished {
				continue
			}
			body := strings.NewReplacer("{name}", e.User.DisplayName, "{creator}", c.Name).Replace(a.Body)
			if a.Promotion != nil && a.Promotion.Usable(domain.Now()) && a.Promotion.Code != "" {
				body += "\n\n" + a.Promotion.Title + ": " + a.Promotion.Code + "\n" + s.Config.BaseURL + c.URL() + "/membership?code=" + a.Promotion.Code
			}
			conv, err := s.messages.Start(ctx, c.ID, e.UserID)
			if err != nil {
				return sent, err
			}
			if _, err := s.messages.Send(ctx, conv, c.User, MessageInput{Body: body, FromCreator: true}); err != nil {
				return sent, err
			}
			if err := s.notify.Plain(ctx, e.User.Email, e.User.Locale, "automation", a.Subject, body, "/messages/"+strconv.FormatInt(conv.ID, 10)); err != nil {
				return sent, err
			}
			if _, err := s.Store.Automations.Update(ctx, map[string]any{"sent_count": repository.Expr("sent_count + 1")}, repository.ByID(a.ID)); err != nil {
				return sent, err
			}
			sent++
		}
	}
	return sent, nil
}
