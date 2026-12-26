package service

import (
	"context"
	"slices"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
)

// SaveAnnouncement creates or edits a site-wide notice.
func (s *AdminService) SaveAnnouncement(ctx context.Context, a domain.Announcement) error {
	if a.Title = strings.TrimSpace(a.Title); a.Title == "" {
		return domain.InvalidField("title", "Hãy nhập tiêu đề")
	}
	// Half a translation would show a title without its text, or nothing at all.
	a.Body, a.TitleEN, a.BodyEN = strings.TrimSpace(a.Body), strings.TrimSpace(a.TitleEN), strings.TrimSpace(a.BodyEN)
	if a.TitleEN == "" && a.BodyEN != "" {
		return domain.InvalidField("title_en", "Hãy nhập cả tiêu đề tiếng Anh")
	}
	if a.TitleEN != "" && a.BodyEN == "" && a.Body != "" {
		return domain.InvalidField("text_en", "Hãy nhập cả nội dung tiếng Anh")
	}
	if a.LinkURL != "" && !strings.HasPrefix(a.LinkURL, "/") && !security.IsHTTPURL(a.LinkURL) {
		return domain.InvalidField("link_url", "Liên kết phải bắt đầu bằng / hoặc https://")
	}
	if !slices.Contains([]string{"all", "creators", "fans"}, a.Audience) || !slices.Contains([]string{"info", "warning", "success"}, a.Level) {
		return domain.Invalid("Đối tượng hoặc mức độ không hợp lệ")
	}
	if a.EndsAt != nil && !a.EndsAt.After(a.StartsAt) {
		return domain.InvalidField("ends_at", "Ngày kết thúc phải sau ngày bắt đầu")
	}
	if a.ID == 0 {
		return s.Store.Announcements.Create(ctx, &a)
	}
	old, err := s.Store.Announcements.Get(ctx, a.ID)
	if err != nil {
		return err
	}
	a.CreatedAt = old.CreatedAt
	return s.Store.Announcements.Save(ctx, &a)
}

func (s *AdminService) DeleteAnnouncement(ctx context.Context, id int64) error {
	_, err := s.Store.Announcements.Delete(ctx, repository.ByID(id))
	return err
}

// SaveTerm adds a word to the platform filter.
func (s *AdminService) SaveTerm(ctx context.Context, term, action string) error {
	if term = strings.ToLower(strings.TrimSpace(term)); len([]rune(term)) < 2 {
		return domain.InvalidField("term", "Từ khoá cần ít nhất 2 ký tự")
	}
	if action != "reject" {
		action = "hold"
	}
	if ok, err := s.Store.BlockedTerms.Exists(ctx, repository.Where("term = ?", term)); err != nil || ok {
		return domain.InvalidField("term", "Từ khoá đã có trong danh sách")
	}
	return s.Store.BlockedTerms.Create(ctx, &domain.BlockedTerm{Term: term, Action: action})
}

func (s *AdminService) DeleteTerm(ctx context.Context, id int64) error {
	_, err := s.Store.BlockedTerms.Delete(ctx, repository.ByID(id))
	return err
}

// EmailTemplates merges the edited templates with the built-in ones.
func (s *AdminService) EmailTemplates(ctx context.Context) ([]domain.EmailTemplate, error) {
	rows, err := s.Store.EmailTemplates.List(ctx)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(DefaultEmailTemplates)
	for i := range out {
		for _, r := range rows {
			if r.Key == out[i].Key {
				out[i] = r
			}
		}
	}
	return out, nil
}

// SaveTemplate stores an edited email; an empty body restores the default.
func (s *AdminService) SaveTemplate(ctx context.Context, key, subject, body string) error {
	i := slices.IndexFunc(DefaultEmailTemplates, func(t domain.EmailTemplate) bool { return t.Key == key })
	if i < 0 {
		return domain.ErrNotFound
	}
	if strings.TrimSpace(body) == "" || strings.TrimSpace(subject) == "" {
		_, err := s.Store.EmailTemplates.Delete(ctx, repository.Where("key = ?", key))
		return err
	}
	return s.Store.EmailTemplates.Upsert(ctx, &domain.EmailTemplate{Key: key, Name: DefaultEmailTemplates[i].Name, Subject: subject, Body: body, UpdatedAt: domain.Now()})
}

// SetNicheStatus approves, hides or reopens a community.
func (s *AdminService) SetNicheStatus(ctx context.Context, id int64, status string) error {
	if status != "active" && status != "hidden" {
		return domain.ErrNotFound
	}
	_, err := s.Store.Niches.Update(ctx, map[string]any{"status": status}, repository.ByID(id))
	return err
}

// RemoveContent takes a post, comment or product down without a report.
func (s *AdminService) RemoveContent(ctx context.Context, kind string, id int64) error {
	return s.Store.Tx(ctx, func(ctx context.Context) error { return s.Store.RemoveContent(ctx, kind, id) })
}

// RestoreContent undoes a takedown. A post returns as a draft so that its creator
// decides when it is visible again.
func (s *AdminService) RestoreContent(ctx context.Context, kind string, id int64) error {
	var err error
	switch kind {
	case "post":
		_, err = s.Store.Posts.Update(ctx, map[string]any{"status": domain.PostDraft}, repository.Where("id = ? AND status = ?", id, domain.PostRemoved))
	case "product":
		_, err = s.Store.Products.Update(ctx, map[string]any{"status": "draft"}, repository.Where("id = ? AND status = ?", id, "removed"))
	case "comment":
		c, e := s.Store.Comments.Get(ctx, id)
		if e != nil {
			return e
		}
		if _, err = s.Store.Comments.Update(ctx, map[string]any{"status": "visible"}, repository.ByID(id)); err == nil {
			err = s.Store.RefreshComments(ctx, c.PostID)
		}
	default:
		err = domain.ErrNotFound
	}
	return err
}

// Retry puts a failed email or webhook back into its queue.
func (s *AdminService) Retry(ctx context.Context, queue string, id int64) error {
	values := map[string]any{"status": "queued", "attempts": 0, "next_at": domain.Now()}
	var err error
	switch queue {
	case "email":
		_, err = s.Store.Emails.Update(ctx, values, repository.Where("id = ? AND status = ?", id, "failed"))
	case "hook":
		_, err = s.Store.HookDeliveries.Update(ctx, values, repository.Where("id = ? AND status = ?", id, "failed"))
	default:
		err = domain.ErrNotFound
	}
	return err
}

// ReviewPage answers a creator who asked to publish while review is required.
func (s *AdminService) ReviewPage(ctx context.Context, id int64, approve bool, reason string) error {
	c, err := s.Store.Creators.Get(ctx, id)
	if err != nil {
		return err
	}
	if c.StatusReason != "pending_review" {
		return domain.ErrConflict
	}
	title, values := "Trang của bạn đã được duyệt và công khai", map[string]any{"status": domain.CreatorPublished, "status_reason": "", "published_at": domain.Now()}
	if !approve {
		if strings.TrimSpace(reason) == "" {
			return domain.InvalidField("reason", "Hãy ghi lý do")
		}
		title, values = "Trang chưa được duyệt: {note}", map[string]any{"status_reason": ""}
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if _, err := s.Store.Creators.Update(ctx, values, repository.ByID(id)); err != nil {
			return err
		}
		return s.notify.Send(ctx, Note{UserID: c.UserID, Kind: "announcement", Params: map[string]string{"@title": title, "note": reason}, URL: "/studio"})
	})
}
