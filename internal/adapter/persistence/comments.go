package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

const commentColumns = `c.app_id, c.id, c.post_id, c.post_author, c.author, c.by_backend, c.request_id, c.text, c.reply_to, c.reply_to_author, c.created_at,
	c.deleted_at IS NOT NULL, c.reply_count`

func scannedComment(c *feeds.CommentView) []any {
	return []any{
		&c.App, &c.ID, &c.PostID, &c.PostAuthor, &c.Author, &c.ByBackend, &c.RequestID, &c.Text, &c.ReplyTo, &c.ReplyToAuthor, &c.CreatedAt,
		&c.Deleted, &c.Replies,
	}
}

func (s *Store) comment(ctx context.Context, where string, args ...any) (feeds.CommentView, error) {
	var c feeds.CommentView
	err := s.db.Conn(ctx).QueryRowContext(ctx, "SELECT "+commentColumns+" FROM comments c WHERE "+where, args...).Scan(scannedComment(&c)...)
	return c, missing(err)
}

// CommentByRequest implements feeds.PostStore.
func (s *Store) CommentByRequest(ctx context.Context, app, author string, byBackend bool, requestID string) (feed.Comment, error) {
	c, err := s.comment(ctx, "c.app_id = $1 AND c.author = $2 AND c.by_backend = $3 AND c.request_id = $4", app, author, byBackend, requestID)
	return c.Comment, err
}

// Comment implements feeds.PostStore.
func (s *Store) Comment(ctx context.Context, app, id string) (feed.Comment, error) {
	c, err := s.CommentView(ctx, app, id)
	return c.Comment, err
}

// CommentView implements feeds.Reader.
func (s *Store) CommentView(ctx context.Context, app, id string) (feeds.CommentView, error) {
	return s.comment(ctx, "c.app_id = $1 AND c.id = $2 AND c.deleted_at IS NULL", app, id)
}

// VisibleComment implements feeds.PostStore. That the user may see the post
// is the caller's to check.
func (s *Store) VisibleComment(ctx context.Context, u feeds.User, postID, id string) (feed.Comment, error) {
	c, err := s.comment(ctx, "c.app_id = $1 AND c.id = $3 AND c.post_id = $4 AND c.deleted_at IS NULL AND "+apart("c.author"), u.App, u.ID, id, postID)
	return c.Comment, err
}

// WasComment implements feeds.PostStore.
func (s *Store) WasComment(ctx context.Context, app, user, postID, id string) (bool, error) {
	return value[bool](ctx, s, `SELECT EXISTS (SELECT 1 FROM comments WHERE app_id = $1 AND id = $2 AND deleted_at IS NOT NULL
		AND ($3 = '' OR post_id = $4 AND (author = $3 OR post_author = $3)))`, app, id, user, postID)
}

// AddComment implements feeds.PostStore.
func (s *Store) AddComment(ctx context.Context, c feed.Comment) (bool, error) {
	// The post is held first, as everywhere, and is not deleted meanwhile.
	if _, err := value[int](ctx, s, "SELECT 1 FROM posts WHERE app_id = $1 AND id = $2 AND deleted_at IS NULL FOR NO KEY UPDATE", c.App, c.PostID); err != nil {
		return false, err
	}
	n, err := s.exec(ctx, `INSERT INTO comments (app_id, id, post_id, post_author, author, by_backend, request_id, text, reply_to, reply_to_author, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) ON CONFLICT (app_id, author, by_backend, request_id) DO NOTHING`,
		c.App, c.ID, c.PostID, c.PostAuthor, c.Author, c.ByBackend, c.RequestID, c.Text, c.ReplyTo, c.ReplyToAuthor, c.CreatedAt)
	if err != nil || n == 0 {
		return false, err
	}
	if _, err := s.exec(ctx, "UPDATE posts SET comment_count = comment_count + 1 WHERE app_id = $1 AND id = $2", c.App, c.PostID); err != nil {
		return false, err
	}
	if c.ReplyTo != "" {
		n, err = s.exec(ctx, "UPDATE comments SET reply_count = reply_count + 1 WHERE app_id = $1 AND id = $2 AND deleted_at IS NULL", c.App, c.ReplyTo)
		if err == nil && n == 0 {
			err = feed.ErrNotFound
		}
	}
	if err == nil {
		err = s.countDay(ctx, c.App, c.CreatedAt, 0, 1)
	}
	return err == nil, err
}

// DeleteComment implements feeds.PostStore.
func (s *Store) DeleteComment(ctx context.Context, c feed.Comment, by feed.Actor, reason string, now time.Time) (bool, error) {
	// The post may be deleted already, but not swept: its comments are here.
	if _, err := value[int](ctx, s, "SELECT 1 FROM posts WHERE app_id = $1 AND id = $2 FOR NO KEY UPDATE", c.App, c.PostID); err != nil && !errors.Is(err, feed.ErrNotFound) {
		return false, err
	}
	n, err := s.exec(ctx, `UPDATE comments SET text = '', deleted_at = $3, deleted_by = $4, delete_reason = $5, taken_down = $6
		WHERE app_id = $1 AND id = $2 AND deleted_at IS NULL`, c.App, c.ID, now, by, reason, by.TakesDown())
	if err != nil || n == 0 {
		return false, err
	}
	if _, err := s.exec(ctx, "UPDATE posts SET comment_count = comment_count - 1 WHERE app_id = $1 AND id = $2 AND deleted_at IS NULL", c.App, c.PostID); err != nil {
		return false, err
	}
	if c.ReplyTo != "" {
		_, err = s.exec(ctx, "UPDATE comments SET reply_count = reply_count - 1 WHERE app_id = $1 AND id = $2 AND deleted_at IS NULL", c.App, c.ReplyTo)
	}
	return err == nil, err
}
