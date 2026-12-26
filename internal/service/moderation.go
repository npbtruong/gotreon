package service

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
)

// ModerationService screens user content and handles reports and strikes.
type ModerationService struct {
	Deps
	notify   *NotifyService
	platform *PlatformService
}

// Screen decides what happens to a text written on a creator's page:
// "" = publish, "held" = wait for review. Rejected text returns an error.
func (s *ModerationService) Screen(ctx context.Context, c *domain.Creator, userID int64, text string) (string, error) {
	ban, err := s.Store.ChatBans.Maybe(ctx, repository.Where("creator_id = ? AND user_id = ? AND (until IS NULL OR until > ?)", c.ID, userID, domain.Now()))
	if err != nil {
		return "", err
	}
	if ban != nil {
		return "", domain.Invalid("Bạn đang bị hạn chế bình luận và trò chuyện trên trang này")
	}
	terms, err := s.Store.BlockedTerms.List(ctx)
	if err != nil {
		return "", err
	}
	for _, t := range terms {
		if _, hit := domain.ContainsTerm(text, []string{t.Term}); hit {
			if t.Action == "reject" {
				return "", domain.Invalid("Nội dung vi phạm tiêu chuẩn cộng đồng")
			}
			return "held", nil
		}
	}
	if _, hit := domain.ContainsTerm(text, c.BlockedWords); hit {
		return "held", nil
	}
	if c.HoldLinks && (strings.Contains(text, "http://") || strings.Contains(text, "https://") || strings.Contains(text, "www.")) {
		return "held", nil
	}
	return "", nil
}

// Ban silences a member in the comments and chats of a page.
func (s *ModerationService) Ban(ctx context.Context, creatorID, userID int64, days int, reason string) error {
	b := &domain.ChatBan{CreatorID: creatorID, UserID: userID, Reason: domain.Truncate(reason, 300)}
	if days > 0 {
		b.Until = domain.Ptr(domain.Now().AddDate(0, 0, days))
	}
	if _, err := s.Store.ChatBans.Delete(ctx, repository.Where("creator_id = ? AND user_id = ?", creatorID, userID)); err != nil {
		return err
	}
	return s.Store.ChatBans.Create(ctx, b)
}

func (s *ModerationService) Unban(ctx context.Context, creatorID, userID int64) error {
	_, err := s.Store.ChatBans.Delete(ctx, repository.Where("creator_id = ? AND user_id = ?", creatorID, userID))
	return err
}

// Report files a complaint. The excerpt is a snapshot, so the evidence survives
// if the author edits or deletes the content.
func (s *ModerationService) Report(ctx context.Context, u *domain.User, targetType string, targetID int64, reason, details string) error {
	if !slices.ContainsFunc(domain.ReportReasons, func(r domain.PermissionInfo) bool { return r.Key == reason }) {
		return domain.InvalidField("reason", "Hãy chọn lý do")
	}
	t, err := s.Store.ReportTarget(ctx, targetType, targetID)
	if err != nil {
		return err
	}
	if ok, err := s.Store.Reports.Exists(ctx, repository.Where("reporter_id = ? AND target_type = ? AND target_id = ? AND status = ?", u.ID, targetType, targetID, domain.ReportOpen)); err != nil || ok {
		return domain.Invalid("Bạn đã báo cáo nội dung này, chúng tôi đang xem xét")
	}
	return s.Store.Reports.Create(ctx, &domain.Report{ReporterID: &u.ID, TargetType: targetType, TargetID: targetID, CreatorID: t.CreatorID, Reason: reason, Details: domain.Truncate(strings.TrimSpace(details), 2000),
		Excerpt: domain.Truncate(PlainText(t.Excerpt), 300), URL: t.URL, Status: domain.ReportOpen})
}

// Resolve closes a report: dismiss | remove | strike | suspend.
func (s *ModerationService) Resolve(ctx context.Context, staff *domain.User, id int64, action, note string) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		r, err := s.Store.Reports.Get(ctx, id)
		if err != nil {
			return err
		}
		if r.Status != domain.ReportOpen {
			return domain.ErrConflict
		}
		status, result := domain.ReportActioned, "đã gỡ nội dung vi phạm"
		switch action {
		case "dismiss":
			status, result = domain.ReportDismissed, "không phát hiện vi phạm"
		case "remove":
			err = s.Store.RemoveContent(ctx, r.TargetType, r.TargetID)
		case "strike", "suspend":
			if err = s.Store.RemoveContent(ctx, r.TargetType, r.TargetID); err != nil {
				return err
			}
			switch {
			case r.CreatorID == nil && action == "suspend" && r.TargetType == "user": // the account is suspended by now
			case r.CreatorID == nil:
				return domain.Invalid("Báo cáo này không gắn với trang sáng tạo nào")
			case action == "strike":
				err = s.Strike(ctx, staff.ID, *r.CreatorID, &r.ID, note)
			default:
				_, err = s.Store.Creators.Update(ctx, map[string]any{"status": domain.CreatorSuspended, "status_reason": note}, repository.ByID(*r.CreatorID))
			}
			result = "đã áp dụng biện pháp xử lý"
		default:
			return domain.ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := s.Store.Reports.Update(ctx, map[string]any{"status": status, "resolution": action + ": " + note, "handled_by": staff.ID, "handled_at": domain.Now()}, repository.ByID(id)); err != nil {
			return err
		}
		if r.ReporterID != nil {
			return s.notify.Send(ctx, Note{UserID: *r.ReporterID, Kind: "report_result", Params: map[string]string{"@title": result}, URL: "/notifications"})
		}
		return nil
	})
}

// Strike warns a creator and suspends the page when the limit is reached.
func (s *ModerationService) Strike(ctx context.Context, staffID, creatorID int64, reportID *int64, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return domain.InvalidField("reason", "Hãy ghi rõ lý do cảnh cáo")
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		c, err := s.Store.Creators.Get(ctx, creatorID)
		if err != nil {
			return err
		}
		if err := s.Store.Strikes.Create(ctx, &domain.Strike{CreatorID: creatorID, ReportID: reportID, Reason: reason, IssuedBy: staffID, ExpiresAt: domain.Now().AddDate(0, 3, 0)}); err != nil {
			return err
		}
		n, err := s.Store.Strikes.Count(ctx, repository.Where("creator_id = ? AND expires_at > ? AND appeal_status <> ?", creatorID, domain.Now(), "accepted"))
		if err != nil {
			return err
		}
		if limit := s.platform.Int(ctx, "strikes_to_suspend"); limit > 0 && int(n) >= limit {
			if _, err := s.Store.Creators.Update(ctx, map[string]any{"status": domain.CreatorSuspended, "status_reason": "Đạt giới hạn cảnh cáo: " + reason}, repository.ByID(creatorID)); err != nil {
				return err
			}
		}
		return s.notify.Send(ctx, Note{UserID: c.UserID, Kind: "strike", Params: map[string]string{"title": reason}, URL: "/studio/settings#strikes"})
	})
}

// Appeal lets the creator contest a strike once.
func (s *ModerationService) Appeal(ctx context.Context, creatorID, id int64, text string) error {
	if len([]rune(strings.TrimSpace(text))) < 10 {
		return domain.InvalidField("text", "Hãy giải thích rõ hơn (ít nhất 10 ký tự)")
	}
	n, err := s.Store.Strikes.Update(ctx, map[string]any{"appeal_text": domain.Truncate(text, 3000), "appeal_status": "pending"}, repository.Where("id = ? AND creator_id = ? AND appeal_status = ''", id, creatorID))
	if err == nil && n == 0 {
		return domain.Invalid("Cảnh cáo này đã được khiếu nại")
	}
	return err
}

// AnswerAppeal accepts (the strike is void) or rejects an appeal.
func (s *ModerationService) AnswerAppeal(ctx context.Context, id int64, accept bool, reply string) error {
	st, err := s.Store.Strikes.Get(ctx, id, repository.With("Creator"))
	if err != nil {
		return err
	}
	if st.AppealStatus != "pending" {
		return domain.ErrConflict
	}
	status, text := "rejected", "Khiếu nại không được chấp nhận"
	if accept {
		status, text = "accepted", "Khiếu nại được chấp nhận, cảnh cáo đã huỷ"
	}
	if _, err := s.Store.Strikes.Update(ctx, map[string]any{"appeal_status": status, "appeal_reply": reply}, repository.ByID(id)); err != nil {
		return err
	}
	return s.notify.Send(ctx, Note{UserID: st.Creator.UserID, Kind: "strike", Params: map[string]string{"@title": text}, URL: "/studio/settings#strikes"})
}

// ReviewVerification approves or rejects an identity or tax form.
func (s *ModerationService) ReviewVerification(ctx context.Context, staff *domain.User, id int64, approve bool, note string) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		v, err := s.Store.Verifications.Get(ctx, id, repository.With("Creator"))
		if err != nil {
			return err
		}
		if v.Status != "pending" {
			return domain.ErrConflict
		}
		status, text := "rejected", "bị từ chối: {note}"
		if approve {
			status, text = "approved", "đã được duyệt"
			if v.Kind == "identity" {
				if _, err := s.Store.Creators.Update(ctx, map[string]any{"is_verified": true}, repository.ByID(v.CreatorID)); err != nil {
					return err
				}
			}
		} else if strings.TrimSpace(note) == "" {
			return domain.InvalidField("note", "Hãy ghi lý do từ chối")
		}
		if _, err := s.Store.Verifications.Update(ctx, map[string]any{"status": status, "note": note, "reviewed_by": staff.ID, "reviewed_at": domain.Now()}, repository.ByID(id)); err != nil {
			return err
		}
		return s.notify.Send(ctx, Note{UserID: v.Creator.UserID, Kind: "verification", Params: map[string]string{"@title": text, "note": note}, URL: "/studio/payouts?v=" + strconv.FormatInt(id, 10)})
	})
}
