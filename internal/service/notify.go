package service

import (
	"bytes"
	"context"
	"html/template"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/realtime"
	"github.com/npbtruong/gotreon/internal/repository"
)

// NotifyService writes in-app notifications and queues emails (outbox pattern:
// the email row commits together with the business change, a job delivers it).
type NotifyService struct{ Deps }

// Note is one notification to send.
type Note struct {
	UserID  int64
	Kind    string
	ActorID int64
	Params  map[string]string
	URL     string
	NoEmail bool
}

// UserTopic is the realtime topic of one user.
func UserTopic(id int64) string { return "user:" + strconv.FormatInt(id, 10) }

// Send delivers a notification following the user's channel preferences.
func (s *NotifyService) Send(ctx context.Context, n Note) error {
	if n.UserID == 0 || n.UserID == n.ActorID {
		return nil
	}
	u, err := s.Store.Users.Get(ctx, n.UserID)
	if err != nil {
		return err
	}
	if u.Status != domain.UserActive {
		return nil
	}
	if !slices.Contains(u.MutedInApp, n.Kind) {
		row := &domain.Notification{UserID: n.UserID, Kind: n.Kind, Params: n.Params, URL: n.URL}
		if n.ActorID != 0 {
			row.ActorID = &n.ActorID
		}
		if err := s.Store.Notifications.Create(ctx, row); err != nil {
			return err
		}
		s.Broker.Publish(ctx, UserTopic(n.UserID), realtime.Event{Name: "notification", Data: "1"})
	}
	kind := domain.NotificationKindOf(n.Kind)
	if n.NoEmail || !kind.Email || slices.Contains(u.MutedEmails, n.Kind) {
		return nil
	}
	text := s.I18n.Format(u.Locale, kind.Text, n.Params)
	return s.queue(ctx, u.Email, n.Kind, text, text, s.absolute(n.URL), s.I18n.T(u.Locale, "Xem trên Gotreon"), u.Locale)
}

// Default email templates; staff can edit the copies stored in the database.
var DefaultEmailTemplates = []domain.EmailTemplate{
	{Key: "verify_email", Name: "Xác minh email", Subject: "Xác minh email của bạn", Body: "Chào {name},\n\nBấm nút bên dưới để xác minh địa chỉ email. Liên kết có hiệu lực trong 24 giờ."},
	{Key: "reset_password", Name: "Đặt lại mật khẩu", Subject: "Đặt lại mật khẩu Gotreon", Body: "Chào {name},\n\nChúng tôi nhận được yêu cầu đặt lại mật khẩu. Liên kết có hiệu lực trong 1 giờ. Nếu không phải bạn, hãy bỏ qua email này."},
	{Key: "magic_link", Name: "Đăng nhập không mật khẩu", Subject: "Liên kết đăng nhập Gotreon", Body: "Chào {name},\n\nBấm nút bên dưới để đăng nhập. Liên kết chỉ dùng được một lần trong 15 phút."},
	{Key: "change_email", Name: "Đổi email", Subject: "Xác nhận email mới", Body: "Chào {name},\n\nBấm nút bên dưới để xác nhận đây là email mới của bạn."},
	{Key: "email_changed", Name: "Email đã đổi", Subject: "Email của tài khoản Gotreon đã được đổi", Body: "Chào {name},\n\nTài khoản Gotreon của bạn vừa chuyển sang một địa chỉ email khác. Nếu không phải bạn làm, hãy liên hệ bộ phận hỗ trợ ngay."},
	{Key: "team_invite", Name: "Mời vào nhóm quản lý", Subject: "Bạn được mời quản lý trang {creator}", Body: "Chào bạn,\n\n{actor} mời bạn cùng quản lý trang {creator} trên Gotreon với vai trò {role}."},
	{Key: "gift", Name: "Quà tặng thành viên", Subject: "{actor} tặng bạn gói thành viên của {creator}", Body: "Bạn nhận được {months} tháng thành viên “{tier}” của {creator}.\n\nLời nhắn: {message}\n\nMã quà tặng: {code}"},
	{Key: "staff_message", Name: "Thông báo từ đội ngũ", Subject: "{subject}", Body: "{message}"},
}

// Template queues an email built from an editable template.
func (s *NotifyService) Template(ctx context.Context, to, locale, key string, params map[string]string, link, button string) error {
	tpl, err := s.Store.EmailTemplates.Maybe(ctx, repository.Where("key = ?", key))
	if err != nil {
		return err
	}
	if tpl == nil {
		i := slices.IndexFunc(DefaultEmailTemplates, func(t domain.EmailTemplate) bool { return t.Key == key })
		if i < 0 {
			return domain.ErrNotFound
		}
		tpl = &DefaultEmailTemplates[i]
	}
	return s.queue(ctx, to, key, s.I18n.Format(locale, tpl.Subject, params), s.I18n.Format(locale, tpl.Body, params), s.absolute(link), s.I18n.T(locale, button), locale)
}

// Plain queues a free-form message, e.g. an automation or a broadcast.
func (s *NotifyService) Plain(ctx context.Context, to, locale, kind, subject, body, link string) error {
	return s.queue(ctx, to, kind, subject, body, s.absolute(link), s.I18n.T(locale, "Xem trên Gotreon"), locale)
}

func (s *NotifyService) absolute(link string) string {
	if strings.HasPrefix(link, "/") {
		return s.Config.BaseURL + link
	}
	return link
}

var emailLayout = template.Must(template.New("email").Parse(`<!doctype html><html><body style="margin:0;background:#F7F8F4;font-family:Inter,Arial,sans-serif;color:#18231F">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr><td align="center" style="padding:32px 16px">
<table role="presentation" width="560" style="max-width:560px;width:100%;background:#fff;border:1px solid #E2E9E3;border-radius:16px"><tr><td style="padding:32px">
<div style="font-family:Manrope,Arial,sans-serif;font-weight:800;font-size:20px;color:#176B55;margin-bottom:24px">Gotreon</div>
{{range .Lines}}<p style="margin:0 0 12px;font-size:16px;line-height:1.6">{{.}}</p>{{end}}
{{if .Link}}<p style="margin:24px 0 0"><a href="{{.Link}}" style="display:inline-block;background:#176B55;color:#fff;text-decoration:none;font-weight:600;padding:12px 20px;border-radius:10px">{{.Button}}</a></p>{{end}}
</td></tr></table>{{with .Footer}}<p style="font-size:12px;color:#65736D;margin:16px 0 0">{{.}}</p>{{end}}</td></tr></table></body></html>`))

func (s *NotifyService) queue(ctx context.Context, to, kind, subject, body, link, button, locale string) error {
	footer := ""
	if domain.EmailOptional(kind) {
		footer = s.I18n.T(locale, "Bạn có thể tắt loại email này trong Cài đặt → Thông báo.")
	}
	var b bytes.Buffer
	if err := emailLayout.Execute(&b, map[string]any{"Lines": strings.Split(body, "\n"), "Link": link, "Button": button, "Footer": footer}); err != nil {
		return err
	}
	subject = strings.Join(strings.Fields(subject), " ") // no header injection
	return s.Store.Emails.Create(ctx, &domain.Email{To: to, Subject: subject, HTML: b.String(), Kind: kind, Status: "queued", NextAt: domain.Now()})
}

// DeliverEmails sends the queued emails; failures back off exponentially.
func (s *NotifyService) DeliverEmails(ctx context.Context) (int, error) {
	rows, err := s.Store.Emails.List(ctx, repository.Where("status = ? AND next_at <= ?", "queued", domain.Now()), repository.Order("next_at"), repository.Limit(50))
	if err != nil {
		return 0, err
	}
	for _, e := range rows {
		values := map[string]any{"attempts": e.Attempts + 1}
		if err := s.Mailer.Send(e.To, e.Subject, e.HTML); err == nil {
			values["status"], values["sent_at"], values["error"] = "sent", domain.Now(), ""
		} else {
			values["error"] = err.Error()
			values["next_at"] = domain.Now().Add(time.Minute << min(e.Attempts, 8))
			if e.Attempts >= 6 {
				values["status"] = "failed"
			}
		}
		if _, err := s.Store.Emails.Update(ctx, values, repository.ByID(e.ID)); err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}

// List returns a page of notifications.
func (s *NotifyService) List(ctx context.Context, userID int64, group string, page int) (domain.Page[domain.Notification], error) {
	kinds := []string{}
	for _, k := range domain.NotificationKinds {
		if k.Group == group {
			kinds = append(kinds, k.Key)
		}
	}
	return s.Store.Notifications.Page(ctx, page, 30, []repository.Scope{repository.Where("user_id = ?", userID),
		repository.If(len(kinds) > 0, repository.Where("kind IN ?", kinds))}, repository.With("Actor"), repository.Order("id DESC"))
}

// Unread counts unread notifications and messages.
func (s *NotifyService) Unread(ctx context.Context, userID int64) (notes, messages int64) {
	notes, _ = s.Store.Notifications.Count(ctx, repository.Where("user_id = ? AND read_at IS NULL", userID))
	messages, _ = s.Store.UnreadMessages(ctx, userID)
	return
}

// Open marks one notification as read and returns its target.
func (s *NotifyService) Open(ctx context.Context, userID, id int64) (string, error) {
	n, err := s.Store.Notifications.First(ctx, repository.Where("id = ? AND user_id = ?", id, userID))
	if err != nil {
		return "", err
	}
	_, err = s.Store.Notifications.Update(ctx, map[string]any{"read_at": domain.Now()}, repository.ByID(id))
	if n.URL == "" {
		n.URL = "/notifications"
	}
	return n.URL, err
}

func (s *NotifyService) ReadAll(ctx context.Context, userID int64) error {
	_, err := s.Store.Notifications.Update(ctx, map[string]any{"read_at": domain.Now()}, repository.Where("user_id = ? AND read_at IS NULL", userID))
	return err
}
