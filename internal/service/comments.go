package service

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
)

type CommentService struct {
	Deps
	posts  *PostService
	notify *NotifyService
	mod    *ModerationService
}

// List returns the threads of a post: pinned first, then newest or most liked.
func (s *CommentService) List(ctx context.Context, u *domain.User, v *PostView, sort string, page int) (domain.Page[domain.Comment], error) {
	if !v.CanView && !v.CanManage || !v.AllowComments {
		return domain.Page[domain.Comment]{Number: 1, PerPage: 20}, nil // comments tell what a locked post is about
	}
	order := "is_pinned DESC, id DESC"
	if sort == "top" {
		order = "is_pinned DESC, like_count DESC, id DESC"
	}
	p, err := s.Store.Comments.Page(ctx, page, 20, []repository.Scope{s.visible(u, v), repository.Where("parent_id IS NULL"), s.notBlocked(u)}, repository.With("User"), repository.Order(order))
	if err != nil {
		return p, err
	}
	return p, s.fill(ctx, u, v, p.Items)
}

// Show completes one comment, so that it looks the same as in the list.
func (s *CommentService) Show(ctx context.Context, u *domain.User, v *PostView, c *domain.Comment) error {
	one := []domain.Comment{*c}
	err := s.fill(ctx, u, v, one)
	*c = one[0]
	return err
}

// visible limits the comments of a post to those the reader may see.
func (s *CommentService) visible(u *domain.User, v *PostView) repository.Scope {
	switch {
	case v.CanManage:
		return repository.Where("post_id = ? AND status IN ('visible', 'held')", v.ID)
	case u != nil: // authors see their own held comments
		return repository.Where("post_id = ? AND (status = 'visible' OR status = 'held' AND user_id = ?)", v.ID, u.ID)
	}
	return repository.Where("post_id = ? AND status = ?", v.ID, "visible")
}

// fill adds the replies, the reader's likes and the badges of the authors.
func (s *CommentService) fill(ctx context.Context, u *domain.User, v *PostView, list []domain.Comment) error {
	ids := make([]int64, len(list))
	for i, c := range list {
		ids[i] = c.ID
	}
	replies, err := s.Store.Comments.List(ctx, s.visible(u, v), repository.Where("parent_id IN ?", ids), s.notBlocked(u), repository.With("User"), repository.Order("id"))
	if err != nil {
		return err
	}
	all := append(slices.Clone(ids), make([]int64, 0, len(replies))...)
	users := []int64{}
	for _, c := range list {
		users = append(users, c.UserID)
	}
	for _, r := range replies {
		all, users = append(all, r.ID), append(users, r.UserID)
	}
	liked := map[int64]bool{}
	if u != nil {
		if liked, err = s.Store.LikedIDs(ctx, u.ID, "comment", all); err != nil {
			return err
		}
	}
	tiers, err := s.Store.TierNames(ctx, v.CreatorID, users)
	if err != nil {
		return err
	}
	mark := func(c *domain.Comment) {
		c.Liked, c.ByCreator, c.Tier = liked[c.ID], c.UserID == v.Creator.UserID, tiers[c.UserID]
	}
	for i := range list {
		mark(&list[i])
		for j := range replies {
			if *replies[j].ParentID == list[i].ID {
				mark(&replies[j])
				list[i].Replies = append(list[i].Replies, replies[j])
			}
		}
	}
	return nil
}

func (s *CommentService) notBlocked(u *domain.User) repository.Scope {
	if u == nil {
		return repository.If(false, nil)
	}
	return repository.Where("user_id NOT IN (SELECT blocked_id FROM user_blocks WHERE blocker_id = ? UNION SELECT blocker_id FROM user_blocks WHERE blocked_id = ?)", u.ID, u.ID)
}

// Create adds a comment or a reply (threads are one level deep).
func (s *CommentService) Create(ctx context.Context, u *domain.User, postID, parentID int64, body string) (*domain.Comment, error) {
	body = strings.TrimSpace(body)
	if body == "" || len([]rune(body)) > 3000 {
		return nil, domain.InvalidField("body", "Bình luận cần có nội dung, tối đa 3000 ký tự")
	}
	v, err := s.posts.View(ctx, u, postID)
	if err != nil {
		return nil, err
	}
	if !v.CanComment {
		return nil, domain.Invalid("Bạn chưa thể bình luận bài viết này")
	}
	n, err := s.Cache.Incr(ctx, "limit:comment:"+strconv.FormatInt(u.ID, 10), time.Minute)
	if err == nil && n > 10 {
		return nil, domain.ErrRateLimited
	}
	c := &domain.Comment{PostID: postID, UserID: u.ID, User: u, Body: body, Status: "visible", ByCreator: u.ID == v.Creator.UserID}
	if !v.CanManage {
		verdict, err := s.mod.Screen(ctx, v.Creator, u.ID, body)
		if err != nil {
			return nil, err
		}
		if verdict != "" {
			c.Status = verdict
		}
	}
	var parent *domain.Comment
	if parentID != 0 {
		if parent, err = s.Store.Comments.First(ctx, repository.Where("id = ? AND post_id = ? AND status <> ?", parentID, postID, "removed")); err != nil {
			return nil, err
		}
		root := parent.ID
		if parent.ParentID != nil {
			root = *parent.ParentID
		}
		c.ParentID = &root
	}
	return c, s.Store.Tx(ctx, func(ctx context.Context) error {
		if err := s.Store.Comments.Create(ctx, c); err != nil {
			return err
		}
		if err := s.Store.RefreshComments(ctx, postID); err != nil {
			return err
		}
		if c.Status != "visible" {
			return nil
		}
		params := map[string]string{"actor": u.DisplayName, "title": postTitle(v.Post)}
		link := "/p/" + strconv.FormatInt(postID, 10) + "#comments"
		if parent != nil && parent.UserID != v.Creator.UserID {
			if err := s.notify.Send(ctx, Note{UserID: parent.UserID, ActorID: u.ID, Kind: "comment_reply", Params: params, URL: link}); err != nil {
				return err
			}
		}
		return s.notify.Send(ctx, Note{UserID: v.Creator.UserID, ActorID: u.ID, Kind: "new_comment", Params: params, URL: link})
	})
}

// load returns a comment with the post as seen by the acting user.
func (s *CommentService) load(ctx context.Context, u *domain.User, id int64) (*domain.Comment, *PostView, error) {
	c, err := s.Store.Comments.Get(ctx, id, repository.With("User"))
	if err != nil {
		return nil, nil, err
	}
	v, err := s.posts.View(ctx, u, c.PostID)
	return c, v, err
}

func (s *CommentService) Edit(ctx context.Context, u *domain.User, id int64, body string) (*domain.Comment, error) {
	c, v, err := s.load(ctx, u, id)
	if err != nil {
		return nil, err
	}
	body = strings.TrimSpace(body)
	if c.UserID != u.ID || c.Status == "removed" {
		return nil, domain.ErrForbidden
	}
	if body == "" || len([]rune(body)) > 3000 {
		return nil, domain.InvalidField("body", "Bình luận cần có nội dung, tối đa 3000 ký tự")
	}
	status := c.Status
	if !v.CanManage {
		verdict, err := s.mod.Screen(ctx, v.Creator, u.ID, body)
		if err != nil {
			return nil, err
		}
		if verdict != "" {
			status = verdict
		}
	}
	columns := []string{"body", "edited_at"}
	if status != c.Status {
		columns = append(columns, "status") // otherwise a removal in between would be undone
	}
	c.Body, c.Status, c.EditedAt = body, status, domain.Ptr(domain.Now())
	if err := s.Store.Comments.Patch(ctx, c, columns...); err != nil {
		return nil, err
	}
	return c, s.Store.RefreshComments(ctx, c.PostID)
}

// Moderate applies: delete (author or team), pin, love, approve (team only).
func (s *CommentService) Moderate(ctx context.Context, u *domain.User, id int64, action string) (*domain.Comment, error) {
	c, v, err := s.load(ctx, u, id)
	if err != nil {
		return nil, err
	}
	if !v.CanManage && !(action == "delete" && (c.UserID == u.ID || u.Can(domain.PermContent))) {
		return nil, domain.ErrForbidden
	}
	columns := []string{"status", "is_pinned"}
	switch action {
	case "delete":
		c.Status, c.IsPinned = "removed", false
	case "approve": // a comment that somebody removed stays removed
		if c.Status != "held" {
			return nil, domain.ErrNotFound
		}
		c.Status = "visible"
	case "pin":
		if !c.IsPinned {
			if _, err := s.Store.Comments.Update(ctx, map[string]any{"is_pinned": false}, repository.Where("post_id = ?", c.PostID)); err != nil {
				return nil, err
			}
		}
		c.IsPinned, columns = !c.IsPinned, []string{"is_pinned"}
	case "love":
		c.Loved, columns = !c.Loved, []string{"loved"}
	default:
		return nil, domain.ErrNotFound
	}
	if err := s.Store.Comments.Patch(ctx, c, columns...); err != nil {
		return nil, err
	}
	if action == "love" && c.Loved {
		if err := s.notify.Send(ctx, Note{UserID: c.UserID, ActorID: u.ID, Kind: "comment_loved", Params: map[string]string{"creator": v.Creator.Name}, URL: "/p/" + strconv.FormatInt(c.PostID, 10) + "#comments"}); err != nil {
			return nil, err
		}
	}
	return c, s.Store.RefreshComments(ctx, c.PostID)
}

func (s *CommentService) ToggleLike(ctx context.Context, u *domain.User, id int64) (*domain.Comment, error) {
	c, v, err := s.load(ctx, u, id)
	if err != nil {
		return nil, err
	}
	if !v.CanView || c.Status != "visible" {
		return nil, domain.ErrForbidden
	}
	if c.Liked, err = s.posts.toggleLike(ctx, u.ID, "comment", id); err != nil {
		return nil, err
	}
	c.LikeCount, err = s.Store.RefreshLikes(ctx, "comment", id)
	return c, err
}

// Inbox lists the comments of a whole page for its moderators.
func (s *CommentService) Inbox(ctx context.Context, creatorID int64, status string, page int) (domain.Page[domain.Comment], error) {
	if status != "held" && status != "removed" {
		status = "visible"
	}
	return s.Store.Comments.Page(ctx, page, 30, []repository.Scope{repository.Where("status = ? AND post_id IN (SELECT id FROM posts WHERE creator_id = ?)", status, creatorID)}, repository.With("User", "Post"), repository.Order("id DESC"))
}
