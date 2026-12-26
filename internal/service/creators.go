package service

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
)

// CreatorService manages creator pages, their team, goals and verification.
type CreatorService struct {
	Deps
	notify   *NotifyService
	platform *PlatformService
}

// Create opens a page for a user (one page per account).
func (s *CreatorService) Create(ctx context.Context, u *domain.User, name, slug, currency string, categoryID int64, adult bool) (*domain.Creator, error) {
	if !s.platform.Bool(ctx, "creator_signup_open") {
		return nil, domain.Invalid("Hiện chưa mở đăng ký trang sáng tạo mới")
	}
	if !u.IsVerified() {
		return nil, domain.Invalid("Hãy xác minh email trước khi mở trang sáng tạo")
	}
	name, slug = strings.TrimSpace(name), strings.ToLower(strings.TrimSpace(slug))
	if name == "" || len([]rune(name)) > 80 {
		return nil, domain.InvalidField("name", "Hãy nhập tên trang (tối đa 80 ký tự)")
	}
	if err := s.checkSlug(ctx, slug, 0); err != nil {
		return nil, err
	}
	if _, err := s.platform.Currency(ctx, currency); err != nil {
		return nil, domain.InvalidField("currency", "Loại tiền không được hỗ trợ")
	}
	c := domain.NewCreator(u.ID, slug, name)
	c.Currency, c.Country, c.AvatarURL, c.IsAdult = currency, u.Country, u.AvatarURL, adult
	if categoryID != 0 {
		c.CategoryID = &categoryID
	}
	err := s.Store.Tx(ctx, func(ctx context.Context) error {
		plan, err := s.Store.Plans.Maybe(ctx, repository.Where("is_default = ?", true))
		if err != nil {
			return err
		}
		if plan != nil {
			c.PlanID = &plan.ID
		}
		if err := s.Store.Creators.Create(ctx, c); err != nil {
			return domain.Invalid("Bạn đã có một trang sáng tạo")
		}
		if u.ReferredBy != nil {
			_, err = s.Store.Referrals.CreateIgnore(ctx, &domain.Referral{ReferrerID: *u.ReferredBy, UserID: u.ID, Status: "joined"})
		}
		return err
	})
	return c, err
}

func (s *CreatorService) checkSlug(ctx context.Context, slug string, self int64) error {
	if !domain.ValidSlug(slug) {
		return domain.InvalidField("slug", "Địa chỉ trang gồm 3–40 ký tự a-z, 0-9, gạch nối và không trùng từ hệ thống")
	}
	if ok, err := s.Store.Creators.Exists(ctx, repository.Where("slug = ? AND id <> ?", slug, self)); err != nil {
		return err
	} else if ok {
		return domain.InvalidField("slug", "Địa chỉ trang đã có người sử dụng")
	}
	return nil
}

// BySlug loads a page with everything its public profile needs.
func (s *CreatorService) BySlug(ctx context.Context, slug string) (*domain.Creator, error) {
	return s.Store.Creators.First(ctx, repository.Where("slug = ?", slug), repository.With("Category", "User"), repository.WithOrdered("Links", "position"))
}

// ManagedBy returns the pages a user can open in the studio, with their role.
func (s *CreatorService) ManagedBy(ctx context.Context, userID int64) ([]domain.CreatorTeamMember, error) {
	out := []domain.CreatorTeamMember{}
	own, err := s.Store.Creators.Maybe(ctx, repository.Where("user_id = ?", userID), repository.With("Plan"))
	if err != nil {
		return nil, err
	}
	if own != nil {
		out = append(out, domain.CreatorTeamMember{CreatorID: own.ID, Creator: own, Role: domain.TeamAdmin})
	}
	team, err := s.Store.Team.List(ctx, repository.Where("user_id = ? AND accepted_at IS NOT NULL", userID), repository.With("Creator", "Creator.Plan"))
	return append(out, team...), err
}

type PageInput struct {
	Name, Slug, Tagline, About, IntroVideo, AccentColor, Layout, Tags string
	CategoryID                                                        int64
	LinkLabels, LinkURLs                                              []string
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// UpdatePage saves the public presentation of a page.
func (s *CreatorService) UpdatePage(ctx context.Context, c *domain.Creator, in PageInput) error {
	in.Name, in.Slug = strings.TrimSpace(in.Name), strings.ToLower(strings.TrimSpace(in.Slug))
	if in.Name == "" || len([]rune(in.Name)) > 80 {
		return domain.InvalidField("name", "Hãy nhập tên trang (tối đa 80 ký tự)")
	}
	if err := s.checkSlug(ctx, in.Slug, c.ID); err != nil {
		return err
	}
	if in.IntroVideo != "" && EmbedURL(in.IntroVideo) == "" {
		return domain.InvalidField("intro_video", "Video giới thiệu phải là liên kết YouTube hoặc Vimeo")
	}
	if !hexColor.MatchString(in.AccentColor) {
		in.AccentColor = "#176B55"
	}
	if in.Layout != "list" {
		in.Layout = "grid"
	}
	links := []domain.CreatorLink{}
	for i, u := range in.LinkURLs {
		if u = strings.TrimSpace(u); u == "" {
			continue
		}
		if !security.IsHTTPURL(u) {
			return domain.InvalidField("links", "Liên kết phải bắt đầu bằng https://")
		}
		label := ""
		if i < len(in.LinkLabels) {
			label = strings.TrimSpace(in.LinkLabels[i])
		}
		if label == "" {
			label = strings.TrimPrefix(strings.Split(strings.TrimPrefix(u, "https://"), "/")[0], "www.")
		}
		links = append(links, domain.CreatorLink{CreatorID: c.ID, Label: domain.Truncate(label, 40), URL: u, Position: i})
	}
	c.Name, c.Slug, c.Tagline, c.AboutHTML = in.Name, in.Slug, domain.Truncate(strings.TrimSpace(in.Tagline), 140), CleanHTML(in.About)
	c.IntroVideo, c.AccentColor, c.Layout = in.IntroVideo, in.AccentColor, in.Layout
	c.Tags = domain.SplitList(in.Tags)
	if len(c.Tags) > 10 {
		c.Tags = c.Tags[:10]
	}
	c.CategoryID, c.Category = nil, nil
	if in.CategoryID != 0 {
		c.CategoryID = &in.CategoryID
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.Store.Creators.Patch(ctx, c, "name", "slug", "tagline", "about_html", "intro_video", "accent_color", "layout", "tags", "category_id"); err != nil {
			return err
		}
		if _, err := s.Store.CreatorLinks.Delete(ctx, repository.Where("creator_id = ?", c.ID)); err != nil {
			return err
		}
		return s.Store.CreatorLinks.CreateAll(ctx, links)
	})
}

// SetImage updates the avatar or cover.
func (s *CreatorService) SetImage(ctx context.Context, c *domain.Creator, field, url string) error {
	switch field {
	case "avatar_url":
		c.AvatarURL = url
	case "cover_url":
		c.CoverURL = url
	default:
		return domain.ErrNotFound
	}
	_, err := s.Store.Creators.Update(ctx, map[string]any{field: url}, repository.ByID(c.ID))
	return err
}

type CommunityInput struct {
	CommentPolicy, MessagePolicy, BlockedWords, Welcome                         string
	HoldLinks, AllowGifts, AllowDiscovery, ShowMemberCount, ShowEarnings, Adult bool
}

// UpdateCommunity saves the interaction and visibility rules.
func (s *CreatorService) UpdateCommunity(ctx context.Context, c *domain.Creator, in CommunityInput) error {
	policies := []string{domain.AccessPublic, domain.AccessMembers, domain.AccessPaid, domain.AccessNone}
	if !slices.Contains(policies, in.CommentPolicy) || !slices.Contains(policies, in.MessagePolicy) {
		return domain.Invalid("Chính sách không hợp lệ")
	}
	if in.Adult && !c.IsAdult && s.platform.Bool(ctx, "adult_requires_id") && !c.IsVerified {
		return domain.Invalid("Trang 18+ cần xác minh danh tính trước. Vào Chi trả → Xác minh để gửi hồ sơ.")
	}
	words := domain.SplitList(in.BlockedWords)
	c.CommentPolicy, c.MessagePolicy, c.BlockedWords, c.WelcomeMessage = in.CommentPolicy, in.MessagePolicy, words, domain.Truncate(strings.TrimSpace(in.Welcome), 2000)
	c.HoldLinks, c.AllowGifts, c.AllowDiscovery, c.ShowMemberCount, c.ShowEarnings, c.IsAdult = in.HoldLinks, in.AllowGifts, in.AllowDiscovery, in.ShowMemberCount, in.ShowEarnings, in.Adult
	return s.Store.Creators.Patch(ctx, c, "comment_policy", "message_policy", "blocked_words", "welcome_message", "hold_links", "allow_gifts", "allow_discovery", "show_member_count", "show_earnings", "is_adult")
}

// ChecklistItem is one step of the launch checklist.
type ChecklistItem struct {
	Label, URL string
	Done       bool
	Optional   bool
}

func (s *CreatorService) Checklist(ctx context.Context, c *domain.Creator) ([]ChecklistItem, bool) {
	tiers, _ := s.Store.Tiers.Exists(ctx, repository.Where("creator_id = ? AND status = ?", c.ID, domain.TierPublished))
	posts, _ := s.Store.Posts.Exists(ctx, repository.Where("creator_id = ? AND status = ?", c.ID, domain.PostPublished))
	method, _ := s.Store.PayoutMethods.Exists(ctx, repository.Where("creator_id = ?", c.ID))
	items := []ChecklistItem{
		{"Thêm ảnh đại diện", "/studio/page", c.AvatarURL != "", false},
		{"Viết khẩu hiệu và giới thiệu", "/studio/page", c.Tagline != "" && c.AboutHTML != "", false},
		{"Thêm ảnh bìa", "/studio/page", c.CoverURL != "", true},
		{"Tạo ít nhất một hạng thành viên", "/studio/tiers", tiers, true},
		{"Đăng bài viết đầu tiên", "/studio/posts/new", posts, true},
		{"Thêm phương thức nhận tiền", "/studio/payouts", method, true},
	}
	ready := true
	for _, i := range items {
		ready = ready && (i.Done || i.Optional)
	}
	return items, ready
}

// Publish makes a page public, or sends it to review when staff approval is on.
func (s *CreatorService) Publish(ctx context.Context, c *domain.Creator) (pending bool, err error) {
	if c.Status == domain.CreatorSuspended {
		return false, domain.Invalid("Trang đang bị khoá bởi quản trị viên")
	}
	if _, ready := s.Checklist(ctx, c); !ready {
		return false, domain.Invalid("Hãy hoàn thành các bước bắt buộc trong danh sách trước khi công khai trang")
	}
	if s.platform.Bool(ctx, "creator_review") && c.PublishedAt == nil {
		_, err := s.Store.Creators.Update(ctx, map[string]any{"status_reason": "pending_review"}, repository.ByID(c.ID))
		return true, err
	}
	return false, s.MarkPublished(ctx, c)
}

func (s *CreatorService) MarkPublished(ctx context.Context, c *domain.Creator) error {
	values := map[string]any{"status": domain.CreatorPublished, "status_reason": ""}
	if c.PublishedAt == nil {
		values["published_at"] = domain.Now()
	}
	_, err := s.Store.Creators.Update(ctx, values, repository.ByID(c.ID))
	return err
}

func (s *CreatorService) Unpublish(ctx context.Context, c *domain.Creator) error {
	if c.PaidCount > 0 {
		return domain.Invalid("Trang còn thành viên trả phí nên chưa thể ẩn. Hãy tạm dừng thu phí trước.")
	}
	_, err := s.Store.Creators.Update(ctx, map[string]any{"status": domain.CreatorDraft}, repository.Where("id = ? AND status = ?", c.ID, domain.CreatorPublished))
	return err
}

// PauseBilling stops charging every member until a date (max 3 months).
func (s *CreatorService) PauseBilling(ctx context.Context, c *domain.Creator, months int) error {
	if months < 0 || months > 3 {
		return domain.Invalid("Chỉ có thể tạm dừng thu phí tối đa 3 tháng")
	}
	var until any
	if months > 0 {
		until = domain.AddMonths(domain.Now(), months)
	}
	_, err := s.Store.Creators.Update(ctx, map[string]any{"billing_paused_to": until}, repository.ByID(c.ID))
	return err
}

// --- Team ---------------------------------------------------------------------------

func (s *CreatorService) Invite(ctx context.Context, c *domain.Creator, actor *domain.User, email, role string) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	if !domain.TeamCan(role, domain.CapCommunity) && !domain.TeamCan(role, domain.CapInsights) {
		return domain.InvalidField("role", "Vai trò không hợp lệ")
	}
	if ok, err := s.Store.Team.Exists(ctx, repository.Where("creator_id = ? AND email = ?", c.ID, email)); err != nil || ok {
		return domain.InvalidField("email", "Người này đã được mời")
	}
	raw := security.Token(32)
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.Store.Team.Create(ctx, &domain.CreatorTeamMember{CreatorID: c.ID, Email: email, Role: role, TokenHash: security.Hash(raw)}); err != nil {
			return err
		}
		return s.notify.Template(ctx, email, actor.Locale, "team_invite", map[string]string{"actor": actor.DisplayName, "creator": c.Name, "role": role}, "/invite/"+raw, "Chấp nhận lời mời")
	})
}

// AcceptInvite binds the invitation to the signed-in user with the same email.
func (s *CreatorService) AcceptInvite(ctx context.Context, u *domain.User, raw string) (*domain.CreatorTeamMember, error) {
	t, err := s.Store.Team.First(ctx, repository.Where("token_hash = ? AND accepted_at IS NULL", security.Hash(raw)), repository.With("Creator"))
	if err != nil {
		return nil, domain.Invalid("Lời mời không hợp lệ hoặc đã được sử dụng")
	}
	if t.Email != u.Email {
		return nil, domain.Invalid("Lời mời được gửi cho " + t.Email + ". Hãy đăng nhập bằng email đó.")
	}
	_, err = s.Store.Team.Update(ctx, map[string]any{"user_id": u.ID, "accepted_at": domain.Now(), "token_hash": ""}, repository.ByID(t.ID))
	return t, err
}

func (s *CreatorService) SetTeamRole(ctx context.Context, creatorID, id int64, role string) error {
	if !slices.Contains([]string{domain.TeamAdmin, domain.TeamEditor, domain.TeamModerator, domain.TeamAnalyst}, role) {
		return domain.InvalidField("role", "Vai trò không hợp lệ")
	}
	_, err := s.Store.Team.Update(ctx, map[string]any{"role": role}, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	return err
}

func (s *CreatorService) RemoveTeam(ctx context.Context, creatorID, id int64) error {
	_, err := s.Store.Team.Delete(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	return err
}

// --- Goals and milestones ---------------------------------------------------------------

func (s *CreatorService) Goals(ctx context.Context, c *domain.Creator) ([]domain.Goal, error) {
	goals, err := s.Store.Goals.List(ctx, repository.Where("creator_id = ?", c.ID), repository.Order("reached_at IS NOT NULL, id"))
	for i := range goals {
		goals[i].Current, err = s.goalValue(ctx, c, goals[i].Kind)
	}
	return goals, err
}

func (s *CreatorService) goalValue(ctx context.Context, c *domain.Creator, kind string) (int64, error) {
	switch kind {
	case "members":
		return c.MemberCount, nil
	case "paid_members":
		return c.PaidCount, nil
	case "posts":
		return c.PostCount, nil
	case "monthly_earnings":
		return s.Store.MonthlyRecurring(ctx, c.ID)
	}
	return 0, nil
}

func (s *CreatorService) SaveGoal(ctx context.Context, c *domain.Creator, g domain.Goal) error {
	g.Title = strings.TrimSpace(g.Title)
	if g.Title == "" || g.Target <= 0 || !slices.Contains([]string{"members", "paid_members", "posts", "monthly_earnings"}, g.Kind) {
		return domain.Invalid("Hãy nhập tiêu đề và chỉ tiêu lớn hơn 0")
	}
	g.CreatorID = c.ID
	if g.ID == 0 {
		return s.Store.Goals.Create(ctx, &g)
	}
	_, err := s.Store.Goals.Update(ctx, map[string]any{"title": g.Title, "description": g.Description, "target": g.Target, "kind": g.Kind, "reached_at": nil}, repository.Where("id = ? AND creator_id = ?", g.ID, c.ID))
	return err
}

func (s *CreatorService) DeleteGoal(ctx context.Context, creatorID, id int64) error {
	_, err := s.Store.Goals.Delete(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	return err
}

var milestoneSteps = []int64{1, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000, 50000, 100000}

// CheckProgress celebrates goals and milestones and settles referral rewards.
func (s *CreatorService) CheckProgress(ctx context.Context) (int, error) {
	creators, err := s.Store.Creators.List(ctx, repository.Where("status = ?", domain.CreatorPublished))
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range creators {
		c := &creators[i]
		for kind, v := range map[string]int64{"members": c.MemberCount, "paid_members": c.PaidCount, "posts": c.PostCount} {
			reached := int64(0)
			for _, step := range milestoneSteps {
				if v >= step {
					reached = step
				}
			}
			if reached == 0 {
				continue
			}
			fresh, err := s.Store.Milestones.CreateIgnore(ctx, &domain.Milestone{CreatorID: c.ID, Kind: kind, Value: reached})
			if err != nil {
				return n, err
			}
			if fresh {
				n++
				label := map[string]string{"members": "{n} thành viên", "paid_members": "{n} thành viên trả phí", "posts": "{n} bài viết"}[kind]
				if err := s.notify.Send(ctx, Note{UserID: c.UserID, Kind: "milestone", Params: map[string]string{"@title": label, "n": strconv.FormatInt(reached, 10)}, URL: "/studio"}); err != nil {
					return n, err
				}
			}
		}
		goals, err := s.Goals(ctx, c)
		if err != nil {
			return n, err
		}
		for _, g := range goals {
			if g.ReachedAt == nil && g.Current >= g.Target {
				n++
				if _, err := s.Store.Goals.Update(ctx, map[string]any{"reached_at": domain.Now()}, repository.ByID(g.ID)); err != nil {
					return n, err
				}
				if err := s.notify.Send(ctx, Note{UserID: c.UserID, Kind: "goal_reached", Params: map[string]string{"title": g.Title}, URL: "/studio/goals"}); err != nil {
					return n, err
				}
			}
		}
	}
	m, err := s.settleReferrals(ctx)
	return n + m, err
}

// settleReferrals credits referrers whose invitee reached the paid-member goal.
func (s *CreatorService) settleReferrals(ctx context.Context) (int, error) {
	rows, err := s.Store.QualifiedReferrals(ctx, s.platform.Int(ctx, "referral_threshold"), domain.Now().AddDate(0, 0, -s.platform.Int(ctx, "payout_hold_days")))
	if err != nil {
		return 0, err
	}
	bonus := int64(s.platform.Int(ctx, "referral_bonus"))
	for _, r := range rows {
		c, err := s.Store.Creators.Maybe(ctx, repository.Where("user_id = ?", r.ReferrerID))
		if err != nil {
			return 0, err
		}
		status := "qualified" // paid out later, once the referrer owns a page
		err = s.Store.Tx(ctx, func(ctx context.Context) error {
			values := map[string]any{"status": status}
			if c != nil {
				amount, err := s.platform.Convert(ctx, bonus, "USD", c.Currency)
				if err != nil {
					return err
				}
				if err := s.Store.Ledger.Create(ctx, &domain.LedgerEntry{CreatorID: c.ID, Kind: "adjustment", Amount: amount, Currency: c.Currency, Description: "Thưởng giới thiệu nhà sáng tạo", AvailableAt: domain.Now()}); err != nil {
					return err
				}
				values["status"], values["rewarded_at"] = "rewarded", domain.Now()
			}
			_, err := s.Store.Referrals.Update(ctx, values, repository.ByID(r.ID))
			return err
		})
		if err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}

// --- Recommendations -----------------------------------------------------------------------

func (s *CreatorService) Recommend(ctx context.Context, c *domain.Creator, slug, note string) error {
	r, err := s.Store.Creators.Maybe(ctx, repository.Where("slug = ? AND status = ?", strings.ToLower(strings.Trim(strings.TrimSpace(slug), "/@")), domain.CreatorPublished))
	if err != nil {
		return err
	}
	if r == nil || r.ID == c.ID {
		return domain.InvalidField("slug", "Không tìm thấy trang sáng tạo này")
	}
	_, err = s.Store.Recommendations.CreateIgnore(ctx, &domain.CreatorRecommendation{CreatorID: c.ID, RecommendedID: r.ID, Note: domain.Truncate(note, 200)})
	return err
}

func (s *CreatorService) Unrecommend(ctx context.Context, creatorID, id int64) error {
	_, err := s.Store.Recommendations.Delete(ctx, repository.Where("id = ? AND creator_id = ?", id, creatorID))
	return err
}

// --- Verification ------------------------------------------------------------------------------

type VerificationInput struct{ Kind, LegalName, EntityType, Country, TaxForm, Number, DocumentID string }

// SubmitVerification stores an identity or tax form; the number is encrypted.
func (s *CreatorService) SubmitVerification(ctx context.Context, c *domain.Creator, in VerificationInput) error {
	number := strings.TrimSpace(in.Number)
	if in.Kind != "identity" && in.Kind != "tax" {
		return domain.ErrNotFound
	}
	if strings.TrimSpace(in.LegalName) == "" || len(number) < 4 || len(number) > 40 || len(in.Country) != 2 {
		return domain.Invalid("Hãy nhập đủ tên pháp lý, quốc gia và số giấy tờ")
	}
	if in.Kind == "identity" && in.DocumentID == "" {
		return domain.InvalidField("document", "Hãy tải lên ảnh giấy tờ")
	}
	if ok, err := s.Store.Verifications.Exists(ctx, repository.Where("creator_id = ? AND kind = ? AND status IN ?", c.ID, in.Kind, []string{"pending", "approved"})); err != nil || ok {
		return domain.Invalid("Hồ sơ này đang chờ duyệt hoặc đã được duyệt")
	}
	return s.Store.Verifications.Create(ctx, &domain.Verification{CreatorID: c.ID, Kind: in.Kind, LegalName: strings.TrimSpace(in.LegalName), EntityType: in.EntityType, Country: strings.ToUpper(in.Country),
		TaxForm: in.TaxForm, SecretEnc: s.Keys.Encrypt(number), Last4: number[len(number)-4:], DocumentID: in.DocumentID, Status: "pending"})
}

// TrackView counts one visit per visitor, target and day.
func (s *CreatorService) TrackView(ctx context.Context, creatorID, postID int64, visitor, source string) {
	fresh, err := s.Store.PageViews.CreateIgnore(ctx, &domain.PageView{CreatorID: creatorID, PostID: postID, Visitor: visitor, Source: source, CreatedAt: domain.Now(), Day: domain.Now().Format(time.DateOnly)})
	if err == nil && fresh && postID != 0 {
		_, err = s.Store.Posts.Update(ctx, map[string]any{"view_count": repository.Expr("view_count + 1")}, repository.ByID(postID))
	}
	if err != nil {
		s.Log.Error("track view", "err", err)
	}
}
