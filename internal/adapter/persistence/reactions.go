package persistence

import (
	"context"
	"errors"
	"time"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// SetReaction implements feeds.PostStore.
func (s *Store) SetReaction(ctx context.Context, u feeds.User, p feed.Post, reaction string, active bool, now time.Time) (int64, bool, error) {
	// The post is held, so that it is not deleted and swept meanwhile.
	if _, err := value[int](ctx, s, "SELECT 1 FROM posts WHERE app_id = $1 AND id = $2 AND deleted_at IS NULL FOR SHARE", u.App, p.ID); err != nil {
		return 0, false, err
	}
	var moved int64
	var err error
	first := false
	if active {
		// Of any number of the same reaction at once, one inserts, or finds
		// the row not active; the others do nothing.
		if moved, err = s.exec(ctx, `INSERT INTO reactions (app_id, post_id, reaction, user_id, active, created_at, post_created_at)
			VALUES ($1, $2, $3, $4, true, $5, $6) ON CONFLICT DO NOTHING`, u.App, p.ID, reaction, u.ID, now, p.CreatedAt); err != nil {
			return 0, false, err
		}
		first = moved > 0
	}
	if !first {
		if moved, err = s.exec(ctx, `UPDATE reactions SET active = $5, created_at = $6
			WHERE app_id = $1 AND post_id = $2 AND reaction = $3 AND user_id = $4 AND active <> $5`, u.App, p.ID, reaction, u.ID, active, now); err != nil {
			return 0, false, err
		}
	}
	if moved == 0 {
		count, err := value[int64](ctx, s, "SELECT count FROM reaction_counts WHERE app_id = $1 AND post_id = $2 AND reaction = $3", u.App, p.ID, reaction)
		if errors.Is(err, feed.ErrNotFound) {
			return 0, false, nil
		}
		return count, false, err
	}
	if !active {
		count, err := value[int64](ctx, s, "UPDATE reaction_counts SET count = count - 1 WHERE app_id = $1 AND post_id = $2 AND reaction = $3 RETURNING count",
			u.App, p.ID, reaction)
		return count, false, err
	}
	count, err := value[int64](ctx, s, `INSERT INTO reaction_counts AS k (app_id, post_id, reaction, count) VALUES ($1, $2, $3, 1)
		ON CONFLICT (app_id, post_id, reaction) DO UPDATE SET count = k.count + 1 RETURNING count`, u.App, p.ID, reaction)
	return count, first, err
}
