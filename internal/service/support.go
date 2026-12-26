package service

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
)

// SupportService handles tickets and the published CMS content.
type SupportService struct {
	Deps
	notify *NotifyService
}

var TicketCategories = []domain.PermissionInfo{{Key: "account", Label: "Tài khoản"}, {Key: "billing", Label: "Thanh toán"}, {Key: "refund", Label: "Yêu cầu hoàn tiền"}, {Key: "creator", Label: "Trang sáng tạo"}, {Key: "safety", Label: "An toàn"}, {Key: "bug", Label: "Báo lỗi"}, {Key: "other", Label: "Khác"}}

// Open creates a ticket with its first message.
func (s *SupportService) Open(ctx context.Context, u *domain.User, category, subject, body, invoice string) (*domain.SupportTicket, error) {
	subject, body = strings.TrimSpace(subject), strings.TrimSpace(body)
	if subject == "" || body == "" || len([]rune(body)) > 5000 {
		return nil, domain.Invalid("Hãy nhập tiêu đề và nội dung yêu cầu")
	}
	if !slices.ContainsFunc(TicketCategories, func(c domain.PermissionInfo) bool { return c.Key == category }) {
		category = "other"
	}
	if n, err := s.Store.Tickets.Count(ctx, repository.Where("user_id = ? AND status <> ?", u.ID, domain.TicketClosed)); err != nil || n >= 10 {
		return nil, domain.Invalid("Bạn đang có quá nhiều yêu cầu chưa đóng")
	}
	t := &domain.SupportTicket{UserID: u.ID, Subject: domain.Truncate(subject, 150), Category: category, Priority: "normal", Status: domain.TicketOpen}
	if invoice != "" {
		p, err := s.Store.Payments.First(ctx, repository.Where("invoice = ? AND user_id = ?", invoice, u.ID))
		if err != nil {
			return nil, domain.InvalidField("invoice", "Không tìm thấy hoá đơn này")
		}
		t.PaymentID = &p.ID
	}
	return t, s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.Store.Tickets.Create(ctx, t); err != nil {
			return err
		}
		return s.Store.TicketMessages.Create(ctx, &domain.TicketMessage{TicketID: t.ID, UserID: u.ID, Body: body})
	})
}

func (s *SupportService) Mine(ctx context.Context, userID int64) ([]domain.SupportTicket, error) {
	return s.Store.Tickets.List(ctx, repository.Where("user_id = ?", userID), repository.Order("id DESC"))
}

// Get loads a ticket; internal notes are stripped for the customer (userID != 0).
func (s *SupportService) Get(ctx context.Context, id, userID int64) (*domain.SupportTicket, error) {
	t, err := s.Store.Tickets.Get(ctx, id, repository.If(userID != 0, repository.Where("user_id = ?", userID)), repository.With("User", "Assignee", "Messages.User"))
	if err == nil && userID != 0 {
		t.Messages = slices.DeleteFunc(t.Messages, func(m domain.TicketMessage) bool { return m.Internal })
	}
	return t, err
}

// Reply adds a message from the customer or from staff.
func (s *SupportService) Reply(ctx context.Context, u *domain.User, t *domain.SupportTicket, body string, staff, internal bool) error {
	if body = strings.TrimSpace(body); body == "" || len([]rune(body)) > 5000 {
		return domain.InvalidField("body", "Hãy nhập nội dung trả lời")
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.Store.TicketMessages.Create(ctx, &domain.TicketMessage{TicketID: t.ID, UserID: u.ID, Body: body, IsStaff: staff, Internal: staff && internal}); err != nil {
			return err
		}
		if staff && internal {
			return nil
		}
		values := map[string]any{"status": domain.TicketOpen}
		if staff {
			values["status"] = domain.TicketPending
			if t.AssigneeID == nil {
				values["assignee_id"] = u.ID
			}
			if err := s.notify.Send(ctx, Note{UserID: t.UserID, ActorID: u.ID, Kind: "support_reply", Params: map[string]string{"title": t.Subject}, URL: "/support/" + strconv.FormatInt(t.ID, 10)}); err != nil {
				return err
			}
		}
		_, err := s.Store.Tickets.Update(ctx, values, repository.ByID(t.ID))
		return err
	})
}

// SetStatus updates what is given. An assignee of 0 leaves the ticket to nobody.
func (s *SupportService) SetStatus(ctx context.Context, id int64, status domain.TicketStatus, priority string, assignee *int64) error {
	values := map[string]any{}
	if slices.Contains([]domain.TicketStatus{domain.TicketOpen, domain.TicketPending, domain.TicketClosed}, status) {
		values["status"] = status
	}
	if slices.Contains([]string{"low", "normal", "high", "urgent"}, priority) {
		values["priority"] = priority
	}
	if assignee != nil {
		values["assignee_id"] = nil
		if *assignee != 0 {
			values["assignee_id"] = *assignee
		}
	}
	if len(values) == 0 {
		return nil
	}
	_, err := s.Store.Tickets.Update(ctx, values, repository.ByID(id))
	return err
}

// Articles lists published CMS entries.
func (s *SupportService) Articles(ctx context.Context, kind, q string, limit int) ([]domain.Article, error) {
	return s.Store.Articles.List(ctx, repository.Where("kind = ? AND published = ?", kind, true), repository.If(q != "", repository.Like(q, "title", "excerpt", "body_html")), repository.If(kind == "news", repository.Order("id DESC")), repository.Order("section, position, id"), repository.Limit(limit))
}

func (s *SupportService) Article(ctx context.Context, kind, slug string) (*domain.Article, error) {
	return s.Store.Articles.First(ctx, repository.Where("kind = ? AND slug = ? AND published = ?", kind, slug, true))
}

func (s *SupportService) Feedback(ctx context.Context, slug string, helpful bool) error {
	col := "unhelpful"
	if helpful {
		col = "helpful"
	}
	_, err := s.Store.Articles.Update(ctx, map[string]any{col: repository.Expr(col + " + 1")}, repository.Where("slug = ? AND kind = ?", slug, "help"))
	return err
}
