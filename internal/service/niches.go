package service

import (
	"context"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
)

// NicheService runs topic communities that span many creator pages.
type NicheService struct{ Deps }

func (s *NicheService) List(ctx context.Context, q string, category int64, page int) (domain.Page[domain.Niche], error) {
	return s.Store.Niches.Page(ctx, page, 24, []repository.Scope{repository.Where("status = ?", "active"), repository.If(q != "", repository.Like(q, "name", "description")), repository.If(category != 0, repository.Where("category_id = ?", category))}, repository.With("Category"), repository.Order("member_count DESC, id DESC"))
}

func (s *NicheService) Get(ctx context.Context, slug string) (*domain.Niche, error) {
	return s.Store.Niches.First(ctx, repository.Where("slug = ? AND status <> ?", slug, "hidden"), repository.With("Category"))
}

// Mine lists the niches a user joined.
func (s *NicheService) Mine(ctx context.Context, userID int64) ([]domain.Niche, error) {
	return s.Store.Niches.List(ctx, repository.Where("status = ? AND id IN (SELECT niche_id FROM niche_members WHERE user_id = ?)", "active", userID), repository.Order("name"))
}

func (s *NicheService) Role(ctx context.Context, userID, nicheID int64) (string, error) {
	m, err := s.Store.NicheMembers.Maybe(ctx, repository.Where("niche_id = ? AND user_id = ?", nicheID, userID))
	if m == nil {
		return "", err
	}
	return m.Role, nil
}

// Propose creates a niche; it opens after staff approval.
func (s *NicheService) Propose(ctx context.Context, u *domain.User, name, description, rules string, categoryID int64) (*domain.Niche, error) {
	name = strings.TrimSpace(name)
	slug := domain.Slugify(name)
	if len(slug) < 3 || len([]rune(name)) > 60 || strings.TrimSpace(description) == "" {
		return nil, domain.InvalidField("name", "Hãy nhập tên (3–60 ký tự) và mô tả cộng đồng")
	}
	if ok, err := s.Store.Niches.Exists(ctx, repository.Where("slug = ?", slug)); err != nil || ok {
		return nil, domain.InvalidField("name", "Cộng đồng này đã tồn tại")
	}
	n := &domain.Niche{Slug: slug, Name: name, Description: domain.Truncate(description, 500), Rules: domain.Truncate(rules, 2000), CreatedBy: u.ID, Status: "pending", MemberCount: 1}
	if categoryID != 0 {
		n.CategoryID = &categoryID
	}
	return n, s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.Store.Niches.Create(ctx, n); err != nil {
			return err
		}
		return s.Store.NicheMembers.Create(ctx, &domain.NicheMember{NicheID: n.ID, UserID: u.ID, Role: "moderator", CreatedAt: domain.Now()})
	})
}

// ToggleJoin joins or leaves.
func (s *NicheService) ToggleJoin(ctx context.Context, userID int64, slug string) (*domain.Niche, bool, error) {
	n, err := s.Get(ctx, slug)
	if err != nil {
		return nil, false, err
	}
	joined := false
	err = s.Store.Tx(ctx, func(ctx context.Context) error {
		left, err := s.Store.NicheMembers.Delete(ctx, repository.Where("niche_id = ? AND user_id = ?", n.ID, userID))
		if err != nil {
			return err
		}
		if left == 0 {
			joined = true
			if _, err := s.Store.NicheMembers.CreateIgnore(ctx, &domain.NicheMember{NicheID: n.ID, UserID: userID, Role: "member", CreatedAt: domain.Now()}); err != nil {
				return err
			}
		}
		if n.MemberCount, err = s.Store.NicheMembers.Count(ctx, repository.Where("niche_id = ?", n.ID)); err != nil {
			return err
		}
		_, err = s.Store.Niches.Update(ctx, map[string]any{"member_count": n.MemberCount}, repository.ByID(n.ID))
		return err
	})
	return n, joined, err
}

// RemovePost detaches a post from a niche (moderators only).
func (s *NicheService) RemovePost(ctx context.Context, u *domain.User, slug string, postID int64) error {
	n, err := s.Get(ctx, slug)
	if err != nil {
		return err
	}
	role, err := s.Role(ctx, u.ID, n.ID)
	if err != nil {
		return err
	}
	if role != "moderator" && !u.Can(domain.PermContent) {
		return domain.ErrForbidden
	}
	_, err = s.Store.Posts.Update(ctx, map[string]any{"niche_id": nil}, repository.Where("id = ? AND niche_id = ?", postID, n.ID))
	return err
}
