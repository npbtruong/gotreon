package repository

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"github.com/npbtruong/gotreon/internal/domain"
)

// Feed scopes.
const (
	FeedCreator  = "creator"  // one page
	FeedHome     = "home"     // pages the viewer joined, plus boosted posts
	FeedDiscover = "discover" // ranked public posts
	FeedQuips    = "quips"
	FeedNiche    = "niche"
	FeedSaved    = "saved"
	FeedLiked    = "liked"
	FeedTag      = "tag"
	FeedStudio   = "studio" // management list, every status
)

// PostFilter describes a post listing.
type PostFilter struct {
	Scope                          string
	ViewerID, CreatorID, NicheID   int64
	CollectionID, CategoryID       int64
	Kind, Tag, Query, Status, Sort string
	PaidOnly, ShowAdult            bool
	Page, PerPage                  int
}

// PostIDs returns one page of matching ids and the total.
func (s *Store) PostIDs(ctx context.Context, f PostFilter) ([]int64, int64, error) {
	if f.PerPage == 0 {
		f.PerPage = 12
	}
	q := s.q(ctx).Table("posts p").Joins("JOIN creators c ON c.id = p.creator_id")
	if f.Scope != FeedStudio {
		q = q.Where("p.status = 'published' AND c.status = 'published'")
		if !f.ShowAdult {
			q = q.Where("p.is_adult = 0")
		}
	}
	order := "p.published_at DESC, p.id DESC"
	switch f.Scope {
	case FeedCreator:
		q = q.Where("(p.creator_id = ? OR p.id IN (SELECT post_id FROM post_collaborators WHERE creator_id = ? AND status = 'accepted'))", f.CreatorID, f.CreatorID)
		if f.Kind != domain.PostQuip {
			q = q.Where("p.kind <> 'quip'")
		}
		if f.Sort == "" && f.Query == "" && f.Tag == "" && f.CollectionID == 0 {
			order = "p.is_pinned DESC, " + order
		}
	case FeedStudio:
		q = q.Where("p.creator_id = ?", f.CreatorID)
		order = "coalesce(p.published_at, p.publish_at, p.created_at) DESC, p.id DESC"
	case FeedHome:
		joined := "SELECT creator_id FROM memberships WHERE user_id = ? AND status <> 'ended' AND is_blocked = 0"
		q = q.Where("(p.creator_id IN ("+joined+") OR p.id IN (SELECT post_id FROM boosts WHERE creator_id IN ("+joined+")) OR p.id IN (SELECT post_id FROM post_collaborators WHERE status = 'accepted' AND creator_id IN ("+joined+")))", f.ViewerID, f.ViewerID, f.ViewerID)
		if f.PaidOnly {
			q = q.Where("p.creator_id IN (SELECT creator_id FROM memberships WHERE user_id = ? AND kind <> 'free' AND status <> 'ended')", f.ViewerID)
		}
	case FeedDiscover:
		// Post-level ranking: engagement decayed by age, lifted when the topic matches
		// the tags and categories the viewer already follows.
		q = q.Where("c.allow_discovery = 1 AND (p.access = 'public' OR p.teaser <> '')")
		if f.ViewerID != 0 {
			q = q.Where("p.creator_id NOT IN (SELECT creator_id FROM memberships WHERE user_id = ? AND (status <> 'ended' OR is_blocked = 1)) AND c.user_id <> ? AND c.user_id NOT IN (SELECT blocked_id FROM user_blocks WHERE blocker_id = ?)", f.ViewerID, f.ViewerID, f.ViewerID)
			q = q.Joins(`LEFT JOIN (SELECT pt.post_id, count(*) hits FROM post_tags pt WHERE pt.tag_id IN (SELECT pt2.tag_id FROM post_tags pt2 JOIN likes l ON l.target_type = 'post' AND l.target_id = pt2.post_id AND l.user_id = ?) GROUP BY pt.post_id) taste ON taste.post_id = p.id`, f.ViewerID).
				Joins(`LEFT JOIN (SELECT DISTINCT c2.category_id FROM memberships m2 JOIN creators c2 ON c2.id = m2.creator_id WHERE m2.user_id = ? AND m2.status <> 'ended') cats ON cats.category_id = c.category_id`, f.ViewerID)
			order = "((1 + p.like_count * 2 + p.comment_count * 3 + p.view_count * 0.1 + (SELECT count(*) FROM boosts b WHERE b.post_id = p.id) * 10) * (1 + 0.5 * coalesce(taste.hits, 0) + CASE WHEN cats.category_id IS NOT NULL THEN 1 ELSE 0 END)) / pow((julianday('now') - julianday(p.published_at)) * 24 + 12, 0.8) DESC, p.id DESC"
		} else {
			order = "(1 + p.like_count * 2 + p.comment_count * 3 + p.view_count * 0.1 + (SELECT count(*) FROM boosts b WHERE b.post_id = p.id) * 10) / pow((julianday('now') - julianday(p.published_at)) * 24 + 12, 0.8) DESC, p.id DESC"
		}
	case FeedQuips:
		q = q.Where("p.kind = 'quip' AND c.allow_discovery = 1")
	case FeedNiche:
		q = q.Where("p.niche_id = ?", f.NicheID)
	case FeedSaved:
		q = q.Joins("JOIN bookmarks bm ON bm.post_id = p.id AND bm.user_id = ?", f.ViewerID)
		order = "bm.created_at DESC"
	case FeedLiked:
		q = q.Joins("JOIN likes lk ON lk.target_type = 'post' AND lk.target_id = p.id AND lk.user_id = ?", f.ViewerID)
		order = "lk.created_at DESC"
	case FeedTag:
	}
	if f.Kind != "" {
		q = q.Where("p.kind = ?", f.Kind)
	}
	if f.Status != "" {
		q = q.Where("p.status = ?", f.Status)
	}
	if f.CategoryID != 0 {
		q = q.Where("c.category_id = ?", f.CategoryID)
	}
	if f.Tag != "" {
		q = q.Where("p.id IN (SELECT pt.post_id FROM post_tags pt JOIN tags t ON t.id = pt.tag_id WHERE t.slug = ?)", f.Tag)
	}
	if f.CollectionID != 0 {
		q = q.Joins("JOIN collection_posts cp ON cp.post_id = p.id AND cp.collection_id = ?", f.CollectionID)
		order = "cp.position, p.id"
	}
	if m := ftsQuery(f.Query); m != "" {
		q = q.Where("p.id IN (SELECT ref FROM search_index WHERE kind = 'post' AND search_index MATCH ?)", m)
	}
	switch f.Sort {
	case "oldest":
		order = "p.published_at, p.id"
	case "popular":
		order = "p.like_count + p.comment_count * 2 DESC, p.id DESC"
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	ids := []int64{}
	err := q.Session(&gorm.Session{}).Order(order).Limit(f.PerPage).Offset((max(1, f.Page)-1)*f.PerPage).Pluck("p.id", &ids).Error
	return ids, total, err
}

// ftsQuery turns user input into a safe prefix query ("" when nothing is left).
func ftsQuery(s string) string {
	if r := []rune(s); len(r) > 100 { // every word is a prefix scan of the index
		s = string(r[:100])
	}
	words := strings.FieldsFunc(domain.StripDiacritics(s), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r > 127)
	})
	words = words[:min(len(words), 8)]
	for i, w := range words {
		words[i] = `"` + w + `"*`
	}
	return strings.Join(words, " ")
}

// CreatorFilter describes a creator listing.
type CreatorFilter struct {
	Query, Tag, Sort     string
	CategoryID, ViewerID int64
	Featured, ShowAdult  bool
	ExcludeJoined        bool
	Page, PerPage        int
}

// SearchCreators lists published pages.
func (s *Store) SearchCreators(ctx context.Context, f CreatorFilter) (domain.Page[domain.Creator], error) {
	p := domain.Page[domain.Creator]{Number: max(1, f.Page), PerPage: f.PerPage}
	q := s.q(ctx).Model(&domain.Creator{}).Where("status = ? AND allow_discovery = 1", domain.CreatorPublished)
	if !f.ShowAdult {
		q = q.Where("is_adult = 0")
	}
	if f.CategoryID != 0 {
		q = q.Where("category_id = ?", f.CategoryID)
	}
	if f.Featured {
		q = q.Where("is_featured = 1")
	}
	if f.ExcludeJoined && f.ViewerID != 0 {
		q = q.Where("user_id <> ? AND id NOT IN (SELECT creator_id FROM memberships WHERE user_id = ? AND (status <> 'ended' OR is_blocked = 1)) AND user_id NOT IN (SELECT blocked_id FROM user_blocks WHERE blocker_id = ?)", f.ViewerID, f.ViewerID, f.ViewerID)
	}
	if m := ftsQuery(f.Query); m != "" {
		q = q.Where("id IN (SELECT ref FROM search_index WHERE kind = 'creator' AND search_index MATCH ?)", m)
	}
	order := "member_count DESC, id DESC"
	switch f.Sort {
	case "new":
		order = "published_at DESC, id DESC"
	case "trending": // members gained in the last 14 days
		order = "(SELECT count(*) FROM memberships m WHERE m.creator_id = creators.id AND m.joined_at > datetime('now', '-14 days')) DESC, member_count DESC, id DESC"
	case "similar": // same categories as the pages the viewer joined
		order = "category_id IN (SELECT c2.category_id FROM memberships m2 JOIN creators c2 ON c2.id = m2.creator_id WHERE m2.user_id = " + itoa(f.ViewerID) + ") DESC, member_count DESC, id DESC"
	}
	if err := q.Session(&gorm.Session{}).Count(&p.Total).Error; err != nil {
		return p, err
	}
	return p, q.Session(&gorm.Session{}).Preload("Category").Order(order).Limit(f.PerPage).Offset((p.Number - 1) * f.PerPage).Find(&p.Items).Error
}

// ReaderState is the reader's own data needed to render a batch of posts.
type ReaderState struct {
	Memberships             map[int64]*domain.Membership // by creator
	Manages                 map[int64]bool               // by creator
	Liked, Saved, Purchased map[int64]bool               // by post
	Votes                   map[int64][]int64            // by post
}

// ReaderState loads everything in a fixed number of queries.
func (s *Store) ReaderState(ctx context.Context, userID int64, posts, creators []int64) (ReaderState, error) {
	st := ReaderState{Memberships: map[int64]*domain.Membership{}, Manages: map[int64]bool{}, Votes: map[int64][]int64{}}
	members, err := s.Memberships.List(ctx, Where("user_id = ? AND creator_id IN ?", userID, creators))
	if err != nil {
		return st, err
	}
	for i := range members {
		st.Memberships[members[i].CreatorID] = &members[i]
	}
	ids := []int64{}
	err = s.q(ctx).Raw("SELECT id FROM creators WHERE user_id = ? UNION SELECT creator_id FROM creator_team_members WHERE user_id = ? AND accepted_at IS NOT NULL AND role IN ('admin','editor','moderator')", userID, userID).Scan(&ids).Error
	if err != nil {
		return st, err
	}
	st.Manages = set(ids)
	if len(posts) == 0 {
		return st, nil
	}
	if st.Liked, err = s.LikedIDs(ctx, userID, "post", posts); err != nil {
		return st, err
	}
	ids = nil
	if err = s.q(ctx).Raw("SELECT post_id FROM bookmarks WHERE user_id = ? AND post_id IN ?", userID, posts).Scan(&ids).Error; err != nil {
		return st, err
	}
	st.Saved = set(ids)
	ids = nil
	// Bought directly, or through a collection sold in the shop.
	err = s.q(ctx).Raw(`SELECT item_id FROM purchases WHERE user_id = ? AND active = 1 AND item_type = 'post' AND item_id IN ?
		UNION SELECT cp.post_id FROM purchases pu JOIN products pr ON pr.id = pu.item_id JOIN collection_posts cp ON cp.collection_id = pr.collection_id
		WHERE pu.user_id = ? AND pu.active = 1 AND pu.item_type = 'product' AND cp.post_id IN ?`, userID, posts, userID, posts).Scan(&ids).Error
	if err != nil {
		return st, err
	}
	st.Purchased = set(ids)
	var votes []struct{ PostID, OptionID int64 }
	err = s.q(ctx).Raw("SELECT po.post_id, v.option_id FROM poll_votes v JOIN polls po ON po.id = v.poll_id WHERE v.user_id = ? AND po.post_id IN ?", userID, posts).Scan(&votes).Error
	for _, v := range votes {
		st.Votes[v.PostID] = append(st.Votes[v.PostID], v.OptionID)
	}
	return st, err
}

// LikedIDs returns which targets a user likes.
func (s *Store) LikedIDs(ctx context.Context, userID int64, kind string, targets []int64) (map[int64]bool, error) {
	ids := []int64{}
	err := s.q(ctx).Raw("SELECT target_id FROM likes WHERE user_id = ? AND target_type = ? AND target_id IN ?", userID, kind, targets).Scan(&ids).Error
	return set(ids), err
}

// BoostNames tells which joined creator recommended a post in the home feed.
func (s *Store) BoostNames(ctx context.Context, userID int64, posts []int64) (map[int64]string, error) {
	var rows []struct {
		PostID int64
		Name   string
	}
	err := s.q(ctx).Raw(`SELECT b.post_id, c.name FROM boosts b JOIN creators c ON c.id = b.creator_id JOIN posts p ON p.id = b.post_id
		WHERE b.post_id IN ? AND b.creator_id IN (SELECT creator_id FROM memberships WHERE user_id = ? AND status <> 'ended')
		AND p.creator_id NOT IN (SELECT creator_id FROM memberships WHERE user_id = ? AND status <> 'ended')`, posts, userID, userID).Scan(&rows).Error
	out := map[int64]string{}
	for _, r := range rows {
		out[r.PostID] = r.Name
	}
	return out, err
}

// RefreshLikes recounts the likes of a post or a comment.
func (s *Store) RefreshLikes(ctx context.Context, kind string, id int64) (int64, error) {
	table := "posts"
	if kind == "comment" {
		table = "comments"
	}
	if err := s.q(ctx).Exec("UPDATE "+table+" SET like_count = (SELECT count(*) FROM likes WHERE target_type = ? AND target_id = ?) WHERE id = ?", kind, id, id).Error; err != nil {
		return 0, err
	}
	var n int64
	return n, s.q(ctx).Raw("SELECT like_count FROM "+table+" WHERE id = ?", id).Scan(&n).Error
}

func (s *Store) RefreshComments(ctx context.Context, postID int64) error {
	return s.q(ctx).Exec("UPDATE posts SET comment_count = (SELECT count(*) FROM comments WHERE post_id = ? AND status = 'visible') WHERE id = ?", postID, postID).Error
}

func (s *Store) RefreshPoll(ctx context.Context, pollID int64) error {
	return s.q(ctx).Exec("UPDATE poll_options SET vote_count = (SELECT count(*) FROM poll_votes v WHERE v.option_id = poll_options.id) WHERE poll_id = ?", pollID).Error
}

func (s *Store) RefreshPostCount(ctx context.Context, creatorID int64) error {
	return s.q(ctx).Exec("UPDATE creators SET post_count = (SELECT count(*) FROM posts WHERE creator_id = ? AND status = 'published' AND kind <> 'quip') WHERE id = ?", creatorID, creatorID).Error
}

// DeletePost removes a post and everything that hangs from it.
func (s *Store) DeletePost(ctx context.Context, id int64) error {
	return s.Tx(ctx, func(ctx context.Context) error {
		for _, sql := range []string{
			"UPDATE posts SET source_post_id = NULL WHERE source_post_id = ?",
			"DELETE FROM poll_votes WHERE poll_id IN (SELECT id FROM polls WHERE post_id = ?)",
			"DELETE FROM poll_options WHERE poll_id IN (SELECT id FROM polls WHERE post_id = ?)",
			"DELETE FROM polls WHERE post_id = ?",
			"DELETE FROM live_question_votes WHERE question_id IN (SELECT id FROM live_questions WHERE post_id = ?)",
			"DELETE FROM live_questions WHERE post_id = ?", "DELETE FROM livestreams WHERE post_id = ?",
			"DELETE FROM likes WHERE target_type = 'comment' AND target_id IN (SELECT id FROM comments WHERE post_id = ?)",
			"DELETE FROM comments WHERE post_id = ?", "DELETE FROM likes WHERE target_type = 'post' AND target_id = ?",
			"DELETE FROM chat_messages WHERE post_id = ?", "DELETE FROM bookmarks WHERE post_id = ?", "DELETE FROM boosts WHERE post_id = ?",
			"DELETE FROM progresses WHERE post_id = ?", "DELETE FROM collection_posts WHERE post_id = ?", "DELETE FROM post_collaborators WHERE post_id = ?",
			"DELETE FROM post_media WHERE post_id = ?", "DELETE FROM post_tiers WHERE post_id = ?", "DELETE FROM post_tags WHERE post_id = ?",
			"DELETE FROM posts WHERE id = ?",
		} {
			if err := s.q(ctx).Exec(sql, id).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// CollectionCounts counts the published posts of every collection of a page.
func (s *Store) CollectionCounts(ctx context.Context, creatorID int64) (map[int64]int64, error) {
	return s.counts(ctx, "SELECT cp.collection_id id, count(*) n FROM collection_posts cp JOIN collections c ON c.id = cp.collection_id JOIN posts p ON p.id = cp.post_id AND p.status = 'published' WHERE c.creator_id = ? GROUP BY cp.collection_id", creatorID)
}

// TagCount is a tag with its number of posts.
type TagCount struct {
	Slug, Name string
	N          int64
}

// PopularTags lists the most used tags, of one page or of the platform (0).
func (s *Store) PopularTags(ctx context.Context, creatorID int64, limit int) ([]TagCount, error) {
	out := []TagCount{}
	return out, s.q(ctx).Raw(`SELECT t.slug, t.name, count(*) n FROM post_tags pt JOIN tags t ON t.id = pt.tag_id JOIN posts p ON p.id = pt.post_id JOIN creators c ON c.id = p.creator_id
		WHERE p.status = 'published' AND c.status = 'published' AND (? = 0 OR p.creator_id = ?) GROUP BY t.id ORDER BY n DESC, t.name LIMIT ?`, creatorID, creatorID, limit).Scan(&out).Error
}

// MediaInUse reports whether a file is referenced anywhere.
func (s *Store) MediaInUse(ctx context.Context, id string) (bool, error) {
	var n int64
	like := "%" + id + "%"
	err := s.q(ctx).Raw(`SELECT (SELECT count(*) FROM post_media WHERE media_id = ?) + (SELECT count(*) FROM product_media WHERE media_id = ?) + (SELECT count(*) FROM messages WHERE media_id = ?)
		+ (SELECT count(*) FROM chat_messages WHERE media_id = ?) + (SELECT count(*) FROM verifications WHERE document_id = ?) + (SELECT count(*) FROM posts WHERE cover_url LIKE ? OR body_html LIKE ?)`, id, id, id, id, id, like, like).Scan(&n).Error
	return n > 0, err
}

func (s *Store) StorageUsed(ctx context.Context, creatorID int64) (n int64, err error) {
	err = s.q(ctx).Raw("SELECT coalesce(sum(size), 0) FROM media WHERE creator_id = ?", creatorID).Scan(&n).Error
	return
}

// PersonalStorage counts the files of a user outside of any page.
func (s *Store) PersonalStorage(ctx context.Context, userID int64) (n int64, err error) {
	err = s.q(ctx).Raw("SELECT coalesce(sum(size), 0) FROM media WHERE user_id = ? AND creator_id IS NULL", userID).Scan(&n).Error
	return
}
