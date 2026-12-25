package persistence

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// SetReaction implements feeds.PostStore.
func (s *Store) SetReaction(ctx context.Context, u feeds.User, p feed.Post, kind feeds.Reaction, active bool, now time.Time) (int64, bool, error) {
	// The post is held, so that it is not deleted and swept meanwhile.
	if _, err := value[int](ctx, s, "SELECT 1 FROM posts WHERE app_id = $1 AND id = $2 AND deleted_at IS NULL FOR SHARE", u.App, p.ID); err != nil {
		return 0, false, err
	}
	moved, first, private, err := s.moveReaction(ctx, u, p, kind, active, now)
	if err != nil {
		return 0, false, err
	}
	var count int64
	switch {
	case !moved || private:
		count, err = value[int64](ctx, s, "SELECT count FROM reaction_counts WHERE app_id = $1 AND post_id = $2 AND reaction = $3", u.App, p.ID, kind.Name)
		if errors.Is(err, feed.ErrNotFound) {
			err = nil
		}
	case active:
		count, err = value[int64](ctx, s, `INSERT INTO reaction_counts AS k (app_id, post_id, reaction, count) VALUES ($1, $2, $3, 1)
			ON CONFLICT (app_id, post_id, reaction) DO UPDATE SET count = k.count + 1 RETURNING count`, u.App, p.ID, kind.Name)
	default:
		count, err = value[int64](ctx, s, "UPDATE reaction_counts SET count = count - 1 WHERE app_id = $1 AND post_id = $2 AND reaction = $3 RETURNING count",
			u.App, p.ID, kind.Name)
	}
	return count, first, err
}

// moveReaction moves the row of a reaction. It returns whether it did, whether
// that is the first time that others may know of it, and whether the reaction
// that was set or taken back is a private one: it is what its kind was when it
// was set, not what that is now.
func (s *Store) moveReaction(ctx context.Context, u feeds.User, p feed.Post, kind feeds.Reaction, active bool, now time.Time) (moved, first, private bool, err error) {
	if active {
		// Of any number of the same reaction at once, one inserts, or finds
		// the row not active; the others do nothing.
		n, err := s.exec(ctx, `INSERT INTO reactions (app_id, post_id, reaction, user_id, active, private, created_at, post_created_at)
			VALUES ($1, $2, $3, $4, true, $5, $6, $7) ON CONFLICT DO NOTHING`, u.App, p.ID, kind.Name, u.ID, kind.Private, now, p.CreatedAt)
		if err != nil || n > 0 {
			return n > 0, !kind.Private, kind.Private, err
		}
	}
	const this = "app_id = $1 AND post_id = $2 AND reaction = $3 AND user_id = $4"
	type row struct{ active, private bool }
	found, err := rows(ctx, s, func(r *sql.Rows) (row, error) {
		var x row
		err := r.Scan(&x.active, &x.private)
		return x, err
	}, "SELECT active, private FROM reactions WHERE "+this+" FOR UPDATE", u.App, p.ID, kind.Name, u.ID)
	if err != nil || len(found) == 0 || found[0].active == active {
		return false, false, false, err
	}
	private = found[0].private
	if active {
		first, private = private && !kind.Private, kind.Private
	}
	_, err = s.exec(ctx, "UPDATE reactions SET active = $5, private = $6, created_at = $7 WHERE "+this, u.App, p.ID, kind.Name, u.ID, active, private, now)
	return true, first, private, err
}
