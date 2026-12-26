package repository

import (
	"context"

	"github.com/npbtruong/gotreon/internal/domain"
)

// UnreadMessages counts unread private messages on both sides of a user.
func (s *Store) UnreadMessages(ctx context.Context, userID int64) (n int64, err error) {
	err = s.q(ctx).Raw(`SELECT coalesce((SELECT sum(user_unread) FROM conversations WHERE user_id = ?), 0)
		+ coalesce((SELECT sum(creator_unread) FROM conversations WHERE creator_id IN (SELECT id FROM creators WHERE user_id = ?)), 0)`, userID, userID).Scan(&n).Error
	return
}

// ChatUnread counts unread room messages; muted rooms stay silent.
func (s *Store) ChatUnread(ctx context.Context, userID int64) (map[int64]int64, error) {
	return s.counts(ctx, `SELECT m.chat_id id, count(*) n FROM chat_messages m JOIN chat_reads r ON r.chat_id = m.chat_id AND r.user_id = ?
		WHERE m.id > r.last_read AND m.deleted_at IS NULL AND m.user_id <> ? AND r.muted = 0 GROUP BY m.chat_id`, userID, userID)
}

func (s *Store) MarkChatRead(ctx context.Context, chatID, userID, last int64) error {
	return s.q(ctx).Exec("INSERT INTO chat_reads (chat_id, user_id, last_read, muted) VALUES (?, ?, ?, 0) ON CONFLICT (chat_id, user_id) DO UPDATE SET last_read = max(last_read, excluded.last_read)", chatID, userID, last).Error
}

// Reactions groups the emoji of a batch of messages.
func (s *Store) Reactions(ctx context.Context, userID int64, messages []int64) (map[int64][]domain.ReactionCount, error) {
	out := map[int64][]domain.ReactionCount{}
	if len(messages) == 0 {
		return out, nil
	}
	rows := []domain.ReactionCount{}
	err := s.q(ctx).Raw("SELECT message_id, emoji, count(*) count, max(user_id = ?) mine FROM chat_reactions WHERE message_id IN ? GROUP BY message_id, emoji ORDER BY count DESC, emoji", userID, messages).Scan(&rows).Error
	for _, r := range rows {
		out[r.MessageID] = append(out[r.MessageID], r)
	}
	return out, err
}

// Target is the reported content, resolved to a page, an excerpt and a link.
type Target struct {
	CreatorID    *int64
	Excerpt, URL string
}

// ReportTarget finds the content behind a report.
func (s *Store) ReportTarget(ctx context.Context, kind string, id int64) (*Target, error) {
	sql := map[string]string{
		"post":         "SELECT creator_id, coalesce(title, '') || ' – ' || coalesce(teaser, '') excerpt, '/p/' || id url FROM posts WHERE id = ?",
		"comment":      "SELECT p.creator_id, c.body excerpt, '/p/' || c.post_id || '#comment-' || c.id url FROM comments c JOIN posts p ON p.id = c.post_id WHERE c.id = ?",
		"creator":      "SELECT id creator_id, name || ' – ' || coalesce(tagline, '') excerpt, '/' || slug url FROM creators WHERE id = ?",
		"user":         "SELECT NULL creator_id, display_name || ' – ' || coalesce(bio, '') excerpt, '/u/' || username url FROM users WHERE id = ?",
		"product":      "SELECT creator_id, title excerpt, '/shop/' || id url FROM products WHERE id = ?",
		"chat_message": "SELECT c.creator_id, m.body excerpt, '/chats/' || m.chat_id url FROM chat_messages m JOIN chats c ON c.id = m.chat_id WHERE m.id = ?",
		"message":      "SELECT CASE WHEN m.from_creator THEN c.creator_id END creator_id, m.body excerpt, '' url FROM messages m JOIN conversations c ON c.id = m.conversation_id WHERE m.id = ?",
	}[kind]
	if sql == "" {
		return nil, domain.ErrNotFound
	}
	var t Target
	res := s.q(ctx).Raw(sql, id).Scan(&t)
	if res.Error == nil && res.RowsAffected == 0 {
		return nil, domain.ErrNotFound
	}
	return &t, res.Error
}

// RemoveContent takes reported content down.
func (s *Store) RemoveContent(ctx context.Context, kind string, id int64) error {
	sql := map[string]string{
		"post":         "UPDATE posts SET status = 'removed' WHERE id = ?",
		"comment":      "UPDATE comments SET status = 'removed' WHERE id = ?",
		"product":      "UPDATE products SET status = 'removed' WHERE id = ?",
		"chat_message": "UPDATE chat_messages SET deleted_at = datetime('now'), body = '' WHERE id = ?",
		"message":      "UPDATE messages SET deleted_at = datetime('now'), body = '' WHERE id = ?",
		"creator":      "UPDATE creators SET status = 'suspended' WHERE id = ?",
		"user":         "UPDATE users SET status = 'suspended', status_reason = 'Vi phạm tiêu chuẩn cộng đồng' WHERE id = ? AND staff_role_id IS NULL",
	}[kind]
	if sql == "" {
		return domain.ErrNotFound
	}
	return s.q(ctx).Exec(sql, id).Error
}

// PurgePersonalData erases the traces of a deleted account.
func (s *Store) PurgePersonalData(ctx context.Context, userID int64) error {
	for _, sql := range []string{
		"DELETE FROM sessions WHERE user_id = ?", "DELETE FROM auth_tokens WHERE user_id = ?", "DELETE FROM user_identities WHERE user_id = ?",
		"DELETE FROM addresses WHERE user_id = ?", "DELETE FROM payment_methods WHERE user_id = ?", "DELETE FROM notifications WHERE user_id = ?",
		"DELETE FROM bookmarks WHERE user_id = ?", "DELETE FROM progresses WHERE user_id = ?", "DELETE FROM feed_tokens WHERE user_id = ?",
		"UPDATE api_tokens SET revoked_at = datetime('now') WHERE user_id = ?", "DELETE FROM niche_members WHERE user_id = ?",
		"UPDATE comments SET status = 'removed', body = '[đã xoá]' WHERE user_id = ?", "UPDATE chat_messages SET deleted_at = datetime('now'), body = '' WHERE user_id = ?",
		"UPDATE messages SET deleted_at = datetime('now'), body = '' WHERE sender_id = ?",
		"UPDATE checkouts SET purchase = '' WHERE user_id = ? AND status NOT IN ('pending', 'paid')", // may name the recipient of a gift
	} {
		if err := s.q(ctx).Exec(sql, userID).Error; err != nil {
			return err
		}
	}
	return nil
}
