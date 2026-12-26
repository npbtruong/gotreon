package service

import (
	"context"
	"strconv"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/cache"
	"github.com/npbtruong/gotreon/internal/repository"
)

// DiscoveryService powers the landing page, explore and search.
type DiscoveryService struct{ Deps }

func (s *DiscoveryService) Categories(ctx context.Context) ([]domain.Category, error) {
	return cache.Remember(ctx, s.Cache, "categories", time.Minute, func() ([]domain.Category, error) {
		return s.Store.Categories.List(ctx, repository.Where("active = ?", true), repository.Order("position, name"))
	})
}

func (s *DiscoveryService) Category(ctx context.Context, slug string) (*domain.Category, error) {
	return s.Store.Categories.First(ctx, repository.Where("slug = ? AND active = ?", slug, true))
}

// Creators lists pages; short public lists are cached.
func (s *DiscoveryService) Creators(ctx context.Context, f repository.CreatorFilter) (domain.Page[domain.Creator], error) {
	if f.PerPage == 0 {
		f.PerPage = 12
	}
	if f.ViewerID != 0 || f.Query != "" || f.Page > 1 {
		return s.Store.SearchCreators(ctx, f)
	}
	key := "creators:" + f.Sort + ":" + strconv.FormatInt(f.CategoryID, 10) + ":" + strconv.FormatBool(f.Featured) + ":" + strconv.Itoa(f.PerPage)
	return cache.Remember(ctx, s.Cache, key, 30*time.Second, func() (domain.Page[domain.Creator], error) { return s.Store.SearchCreators(ctx, f) })
}

func (s *DiscoveryService) Tags(ctx context.Context, creatorID int64, limit int) ([]repository.TagCount, error) {
	return s.Store.PopularTags(ctx, creatorID, limit)
}

// ContinueWatching lists unfinished audio and video.
func (s *DiscoveryService) ContinueWatching(ctx context.Context, userID int64, limit int) ([]domain.Progress, error) {
	return s.Store.Progress.List(ctx, repository.Where("user_id = ? AND seconds > 10 AND seconds < total * 95 / 100", userID), repository.With("Post", "Post.Creator"), repository.Order("updated_at DESC"), repository.Limit(limit))
}
