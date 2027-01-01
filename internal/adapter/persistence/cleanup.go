package persistence

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// MarkDeleted implements feeds.Cleaner.
func (s *Store) MarkDeleted(ctx context.Context, u feeds.User, now time.Time) error {
	_, err := s.exec(ctx, `INSERT INTO people AS p (app_id, user_id, deleted_at) VALUES ($1, $2, $3)
		ON CONFLICT (app_id, user_id) DO UPDATE SET deleted_at = EXCLUDED.deleted_at WHERE p.deleted_at IS NULL`, u.App, u.ID, now)
	return err
}

// Users returns the IDs of the users and machines of app that there is
// something of, without those that ward is known to have deleted.
func (s *Store) Users(ctx context.Context, app string) ([]string, error) {
	return rows(ctx, s, text, `SELECT id FROM (
			SELECT author AS id FROM posts WHERE app_id = $1 AND deleted_at IS NULL
			UNION SELECT author FROM comments WHERE app_id = $1 AND deleted_at IS NULL
			UNION SELECT user_id FROM reactions WHERE app_id = $1
			UNION SELECT subscriber FROM subscriptions WHERE app_id = $1
			UNION SELECT author FROM subscriptions WHERE app_id = $1
			UNION SELECT user_id FROM memberships WHERE app_id = $1
			UNION SELECT user_id FROM hidden_pairs WHERE app_id = $1
			UNION SELECT peer_id FROM hidden_pairs WHERE app_id = $1
			UNION SELECT reporter FROM reports WHERE app_id = $1
			UNION SELECT author FROM report_cases WHERE app_id = $1
			UNION SELECT author FROM takedowns WHERE app_id = $1
		) u WHERE id <> '' AND NOT EXISTS (SELECT 1 FROM people p WHERE p.app_id = $1 AND p.user_id = u.id AND p.deleted_at IS NOT NULL)
		ORDER BY id`, app)
}

// Kept returns how much there is of a user, and nothing of one that ward is
// known to have deleted.
func (s *Store) Kept(ctx context.Context, u feeds.User) (feeds.Kept, error) {
	found, err := rows(ctx, s, func(r *sql.Rows) (feeds.Kept, error) {
		var k feeds.Kept
		err := r.Scan(&k.Posts, &k.Comments, &k.Reactions, &k.Subscriptions, &k.Memberships, &k.Pairs, &k.Reports, &k.Cases, &k.Takedowns)
		return k, err
	}, `SELECT (SELECT count(*) FROM posts WHERE app_id = $1 AND author = $2 AND deleted_at IS NULL),
			(SELECT count(*) FROM comments WHERE app_id = $1 AND author = $2 AND deleted_at IS NULL),
			(SELECT count(*) FROM reactions WHERE app_id = $1 AND user_id = $2),
			(SELECT count(*) FROM subscriptions WHERE app_id = $1 AND (subscriber = $2 OR author = $2)),
			(SELECT count(*) FROM memberships WHERE app_id = $1 AND user_id = $2),
			(SELECT count(*) FROM hidden_pairs WHERE app_id = $1 AND (user_id = $2 OR peer_id = $2)),
			(SELECT count(*) FROM reports WHERE app_id = $1 AND reporter = $2),
			(SELECT count(*) FROM report_cases WHERE app_id = $1 AND author = $2),
			(SELECT count(*) FROM takedowns WHERE app_id = $1 AND author = $2)
		WHERE NOT EXISTS (SELECT 1 FROM people WHERE app_id = $1 AND user_id = $2 AND deleted_at IS NOT NULL)`, u.App, u.ID)
	if err != nil || len(found) == 0 {
		return feeds.Kept{}, err
	}
	return found[0], nil
}

// Leaving implements feeds.Cleaner.
func (s *Store) Leaving(ctx context.Context, limit int) ([]feeds.User, error) {
	return rows(ctx, s, func(r *sql.Rows) (feeds.User, error) {
		var u feeds.User
		err := r.Scan(&u.App, &u.ID)
		return u, err
	}, "SELECT app_id, user_id FROM people WHERE deleted_at IS NOT NULL AND forgotten_at IS NULL ORDER BY deleted_at LIMIT $1", limit)
}

// Forgotten implements feeds.Cleaner.
func (s *Store) Forgotten(ctx context.Context, u feeds.User, before, now time.Time) error {
	_, err := s.exec(ctx, "UPDATE people SET forgotten_at = $4 WHERE app_id = $1 AND user_id = $2 AND deleted_at < $3", u.App, u.ID, before, now)
	return err
}

// PostsOf implements feeds.Cleaner.
func (s *Store) PostsOf(ctx context.Context, u feeds.User, limit int) ([]string, error) {
	return rows(ctx, s, text, "SELECT post_id FROM listings WHERE app_id = $1 AND scope = $2 AND tag = '' LIMIT $3", u.App, authorScope(u.ID), limit)
}

// CommentsOf implements feeds.Cleaner.
func (s *Store) CommentsOf(ctx context.Context, u feeds.User, limit int) ([]string, error) {
	return rows(ctx, s, text, "SELECT id FROM comments WHERE app_id = $1 AND author = $2 AND deleted_at IS NULL LIMIT $3", u.App, u.ID, limit)
}

// ForgetReactions implements feeds.Cleaner.
func (s *Store) ForgetReactions(ctx context.Context, u feeds.User, limit int) (int, error) {
	type reaction struct {
		post, name string
		counted    bool
	}
	gone, err := rows(ctx, s, func(r *sql.Rows) (reaction, error) {
		var x reaction
		err := r.Scan(&x.post, &x.name, &x.counted)
		return x, err
	}, `DELETE FROM reactions r USING (SELECT post_id, reaction FROM reactions WHERE app_id = $1 AND user_id = $2 LIMIT $3) x
		WHERE r.app_id = $1 AND r.user_id = $2 AND r.post_id = x.post_id AND r.reaction = x.reaction RETURNING r.post_id, r.reaction, r.active AND NOT r.private`, u.App, u.ID, limit)
	if err != nil {
		return 0, err
	}
	var posts, names []string
	for _, x := range gone {
		if x.counted {
			posts, names = append(posts, x.post), append(names, x.name)
		}
	}
	if len(posts) == 0 {
		return len(gone), nil
	}
	// The counters are locked in one order, so that two of these at once do
	// not wait for each other.
	const these = `k.app_id = $1 AND (k.post_id, k.reaction) IN (SELECT p COLLATE "C", n COLLATE "C" FROM unnest($2::text[], $3::text[]) x (p, n))`
	if _, err := s.exec(ctx, "SELECT 1 FROM reaction_counts k WHERE "+these+" ORDER BY k.post_id, k.reaction FOR UPDATE OF k", u.App, posts, names); err != nil {
		return 0, err
	}
	_, err = s.exec(ctx, "UPDATE reaction_counts k SET count = k.count - 1 WHERE "+these, u.App, posts, names)
	return len(gone), err
}

// ForgetSubscriptions implements feeds.Cleaner.
func (s *Store) ForgetSubscriptions(ctx context.Context, u feeds.User, limit int) (int, error) {
	// The people first, as everywhere: a subscription moves with both of
	// its ends locked.
	edges, err := rows(ctx, s, scanEdge, `(SELECT subscriber, author FROM subscriptions WHERE app_id = $1 AND subscriber = $2 LIMIT $3)
		UNION ALL (SELECT subscriber, author FROM subscriptions WHERE app_id = $1 AND author = $2 LIMIT $3) LIMIT $3`, u.App, u.ID, limit)
	if err != nil || len(edges) == 0 {
		return 0, err
	}
	subscribers, authors := split(edges)
	if _, err := s.LockPeople(ctx, u.App, append(append([]string{}, subscribers...), authors...)); err != nil {
		return 0, err
	}
	active, err := rows(ctx, s, scanEdge, `WITH gone AS (DELETE FROM subscriptions f
		WHERE f.app_id = $1 AND (f.subscriber, f.author) IN (SELECT a COLLATE "C", b COLLATE "C" FROM unnest($2::text[], $3::text[]) x (a, b))
		RETURNING f.subscriber, f.author, f.active) SELECT subscriber, author FROM gone WHERE active`, u.App, subscribers, authors)
	if err != nil {
		return 0, err
	}
	moved := counts{}
	for _, e := range active {
		moved.add(e, -1)
	}
	return len(edges), s.move(ctx, u.App, moved)
}

func scanEdge(r *sql.Rows) (feeds.Edge, error) {
	var e feeds.Edge
	err := r.Scan(&e.Subscriber, &e.Author)
	return e, err
}

// ForgetMemberships implements feeds.Cleaner.
func (s *Store) ForgetMemberships(ctx context.Context, u feeds.User, limit int) (int, error) {
	// The audiences first, as everywhere.
	names, err := rows(ctx, s, text, `SELECT a.name FROM audiences a WHERE a.app_id = $1
		AND a.key IN (SELECT audience_key FROM memberships WHERE app_id = $1 AND user_id = $2 LIMIT $3) ORDER BY a.name FOR UPDATE OF a`, u.App, u.ID, limit)
	if err != nil || len(names) == 0 {
		return 0, err
	}
	n, err := s.exec(ctx, `WITH gone AS (DELETE FROM memberships m USING audiences a
		WHERE a.app_id = $1 AND a.name = ANY ($3) AND m.app_id = $1 AND m.audience_key = a.key AND m.user_id = $2 RETURNING m.audience_key, m.member)
		UPDATE audiences a SET member_count = a.member_count - CASE WHEN g.member THEN 1 ELSE 0 END FROM gone g WHERE a.app_id = $1 AND a.key = g.audience_key`,
		u.App, u.ID, names)
	return int(n), err
}

// ForgetPairs implements feeds.Cleaner.
func (s *Store) ForgetPairs(ctx context.Context, u feeds.User, limit int) (int, error) {
	peers, err := rows(ctx, s, text, "SELECT peer_id FROM hidden_pairs WHERE app_id = $1 AND user_id = $2 LIMIT $3", u.App, u.ID, limit)
	if err != nil || len(peers) == 0 {
		return 0, err
	}
	// The rows that stand for the pairs first, in the order of LockPairs.
	const these = `h.app_id = $1 AND (h.user_id = $2 AND h.peer_id = ANY ($3) OR h.peer_id = $2 AND h.user_id = ANY ($3))`
	if _, err := s.exec(ctx, "SELECT 1 FROM hidden_pairs h WHERE "+these+" AND h.user_id < h.peer_id ORDER BY h.user_id, h.peer_id FOR UPDATE", u.App, u.ID, peers); err != nil {
		return 0, err
	}
	_, err = s.exec(ctx, "DELETE FROM hidden_pairs h WHERE "+these, u.App, u.ID, peers)
	return len(peers), err
}

// ForgetReports implements feeds.Cleaner.
func (s *Store) ForgetReports(ctx context.Context, u feeds.User, limit int) (int, error) {
	n, err := s.exec(ctx, `UPDATE reports SET reporter = '', note = '' WHERE app_id = $1 AND id = ANY (ARRAY(
		SELECT id FROM reports WHERE app_id = $1 AND reporter = $2 AND reporter <> '' LIMIT $3))`, u.App, u.ID, limit)
	return int(n), err
}

// CasesOf implements feeds.Cleaner.
func (s *Store) CasesOf(ctx context.Context, u feeds.User, limit int) ([]string, error) {
	return rows(ctx, s, text, `(SELECT id FROM report_cases WHERE app_id = $1 AND author = $2 AND settled_at IS NULL LIMIT $3)
		UNION ALL (SELECT id FROM report_cases WHERE app_id = $1 AND author = $2 AND settled_at IS NOT NULL LIMIT $3) LIMIT $3`, u.App, u.ID, limit)
}

// ForgetCase implements feeds.Cleaner.
func (s *Store) ForgetCase(ctx context.Context, app, id string) (feed.Case, error) {
	c, err := s.oneCase(ctx, "DELETE FROM report_cases c WHERE c.app_id = $1 AND c.id = $2 RETURNING "+caseColumns, app, id)
	if err != nil {
		return c, err
	}
	_, err = s.exec(ctx, "DELETE FROM reports WHERE app_id = $1 AND case_id = $2", app, id)
	return c, err
}

// SweepPost implements feeds.Cleaner.
func (s *Store) SweepPost(ctx context.Context, limit int) (bool, error) {
	more := false
	err := s.db.Tx(ctx, func(ctx context.Context) error {
		var app, id string
		err := missing(s.db.Conn(ctx).QueryRowContext(ctx, `SELECT app_id, id FROM posts WHERE deleted_at IS NOT NULL AND NOT swept
			ORDER BY deleted_at LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&app, &id))
		if errors.Is(err, feed.ErrNotFound) {
			more = false
			return nil
		}
		if err != nil {
			return err
		}
		more = true
		rest := false
		for _, table := range []string{"comments", "reactions", "reaction_counts"} {
			//nolint:gosec // table is one of three constants
			n, err := s.exec(ctx, "DELETE FROM "+table+" WHERE ctid = ANY (ARRAY(SELECT ctid FROM "+table+" WHERE app_id = $1 AND post_id = $2 LIMIT $3))", app, id, limit)
			if err != nil {
				return err
			}
			rest = rest || n >= int64(limit)
		}
		if !rest {
			_, err = s.exec(ctx, "UPDATE posts SET swept = true WHERE app_id = $1 AND id = $2", app, id)
		}
		return err
	})
	return more, err
}

// Expire implements feeds.Cleaner.
func (s *Store) Expire(ctx context.Context, before feeds.Expiry, limit int) (int, error) {
	// The reports of old cases first, for the cases lead to them.
	n, err := s.exec(ctx, `DELETE FROM reports WHERE ctid = ANY (ARRAY(SELECT r.ctid FROM report_cases c JOIN reports r ON r.app_id = c.app_id AND r.case_id = c.id
		WHERE c.settled_at IS NOT NULL AND c.settled_at < $1 LIMIT $2))`, before.Reports, limit)
	if err != nil {
		return 0, err
	}
	most := int(n)
	for _, x := range []struct {
		table, where string
		before       time.Time
	}{
		{"posts", "swept AND deleted_at < $1", before.Tombstones},
		{"comments", "deleted_at IS NOT NULL AND deleted_at < $1", before.Tombstones},
		{"people", "forgotten_at IS NOT NULL AND forgotten_at < $1", before.Tombstones},
		{"audience_parts", "created_at < $1", before.Parts},
		{"report_cases c", "settled_at IS NOT NULL AND settled_at < $1 AND NOT EXISTS (SELECT 1 FROM reports r WHERE r.app_id = c.app_id AND r.case_id = c.id)", before.Reports},
		{"takedowns", "GREATEST(taken_at, settled_at) < $1 AND (appealed_at IS NULL OR settled_at IS NOT NULL)", before.Reports},
		{"daily_counts", "day < $1", before.Days},
	} {
		//nolint:gosec // the table and the condition are constants
		n, err := s.exec(ctx, "DELETE FROM "+x.table+" WHERE ctid = ANY (ARRAY(SELECT ctid FROM "+x.table+" WHERE "+x.where+" LIMIT $2))", x.before, limit)
		if err != nil {
			return most, err
		}
		most = max(most, int(n))
	}
	return most, nil
}
