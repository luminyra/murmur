package persistence

import (
	"context"
	"database/sql"
	"time"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

const audienceColumns = "app_id, name, key, owner, posting, revision, settings_revision, members_revision, deleted_revision, member_count"

func scanAudience(r *sql.Rows) (*feed.Audience, error) {
	var a feed.Audience
	err := r.Scan(&a.App, &a.Name, &a.Key, &a.Owner, &a.Posting, &a.Revision, &a.SettingsAt, &a.MembersAt, &a.DeletedAt, &a.Members)
	return &a, err
}

// Audience implements feeds.Reader.
func (s *Store) Audience(ctx context.Context, app, name string) (feed.Audience, error) {
	found, err := rows(ctx, s, scanAudience, "SELECT "+audienceColumns+" FROM audiences WHERE app_id = $1 AND name = $2", app, name)
	if err != nil {
		return feed.Audience{}, err
	}
	if len(found) == 0 {
		return feed.Audience{}, feed.ErrNotFound
	}
	return *found[0], nil
}

// LockAudiences implements feeds.RegisterStore.
func (s *Store) LockAudiences(ctx context.Context, app string, names []string) (map[string]*feed.Audience, error) {
	if err := s.served(ctx, app); err != nil {
		return nil, err
	}
	if _, err := s.exec(ctx, "INSERT INTO audiences (app_id, name) SELECT $1, n FROM unnest($2::text[]) n ORDER BY n COLLATE \"C\" ON CONFLICT DO NOTHING", app, names); err != nil {
		return nil, err
	}
	found, err := rows(ctx, s, scanAudience, "SELECT "+audienceColumns+" FROM audiences WHERE app_id = $1 AND name = ANY ($2) ORDER BY name FOR UPDATE", app, names)
	out := make(map[string]*feed.Audience, len(found))
	for _, a := range found {
		out[a.Name] = a
	}
	return out, err
}

// SaveAudience implements feeds.RegisterStore.
func (s *Store) SaveAudience(ctx context.Context, a feed.Audience) error {
	_, err := s.exec(ctx, `UPDATE audiences SET key = $3, owner = $4, posting = $5, revision = $6, settings_revision = $7, members_revision = $8,
		deleted_revision = $9, member_count = $10 WHERE app_id = $1 AND name = $2`,
		a.App, a.Name, a.Key, a.Owner, a.Posting, a.Revision, a.SettingsAt, a.MembersAt, a.DeletedAt, a.Members)
	return err
}

// NewAudienceKey implements feeds.RegisterStore.
func (s *Store) NewAudienceKey(ctx context.Context) (int64, error) {
	return value[int64](ctx, s, "SELECT nextval('audience_keys')")
}

func (s *Store) countMembers(ctx context.Context, a feed.Audience) (int64, error) {
	return value[int64](ctx, s, "SELECT count(*) FROM memberships WHERE app_id = $1 AND audience_key = $2 AND member", a.App, a.Key)
}

// ReplaceMembers implements feeds.RegisterStore. It writes only what
// changes: a member of an older revision who stays keeps their row, for
// which members_revision speaks.
func (s *Store) ReplaceMembers(ctx context.Context, a feed.Audience, users []string) (int64, error) {
	if users == nil {
		users = []string{}
	}
	if _, err := s.exec(ctx, `DELETE FROM memberships m WHERE m.app_id = $1 AND m.audience_key = $2 AND m.revision <= $3
		AND NOT EXISTS (SELECT 1 FROM unnest($4::text[]) u WHERE u COLLATE "C" = m.user_id)`, a.App, a.Key, a.MembersAt, users); err != nil {
		return 0, err
	}
	if _, err := s.exec(ctx, `INSERT INTO memberships AS m (app_id, audience_key, user_id, member, revision)
		SELECT $1, $2, u, true, $3 FROM unnest($4::text[]) u
		ON CONFLICT (app_id, audience_key, user_id) DO UPDATE SET member = true, revision = EXCLUDED.revision
		WHERE m.revision <= EXCLUDED.revision AND NOT m.member`, a.App, a.Key, a.MembersAt, users); err != nil {
		return 0, err
	}
	return s.countMembers(ctx, a)
}

// MoveMembers implements feeds.RegisterStore.
func (s *Store) MoveMembers(ctx context.Context, a feed.Audience, old, upTo int64) (int64, error) {
	if _, err := s.exec(ctx, "DELETE FROM memberships WHERE app_id = $1 AND audience_key = $2 AND revision <= $3", a.App, old, upTo); err != nil {
		return 0, err
	}
	if _, err := s.exec(ctx, "UPDATE memberships SET audience_key = $3 WHERE app_id = $1 AND audience_key = $2", a.App, old, a.Key); err != nil {
		return 0, err
	}
	return s.countMembers(ctx, a)
}

// Memberships implements feeds.RegisterStore.
func (s *Store) Memberships(ctx context.Context, a feed.Audience, users []string) (map[string]feed.State, error) {
	out := make(map[string]feed.State, len(users))
	_, err := rows(ctx, s, func(r *sql.Rows) (struct{}, error) {
		var user string
		var state feed.State
		err := r.Scan(&user, &state.On, &state.Revision)
		out[user] = state
		return struct{}{}, err
	}, "SELECT user_id, member, revision FROM memberships WHERE app_id = $1 AND audience_key = $2 AND user_id = ANY ($3)", a.App, a.Key, users)
	return out, err
}

// SetMemberships implements feeds.RegisterStore.
func (s *Store) SetMemberships(ctx context.Context, a feed.Audience, states map[string]feed.State) error {
	users, on, revisions := make([]string, 0, len(states)), make([]bool, 0, len(states)), make([]int64, 0, len(states))
	for user, state := range states {
		users, on, revisions = append(users, user), append(on, state.On), append(revisions, state.Revision)
	}
	_, err := s.exec(ctx, `INSERT INTO memberships (app_id, audience_key, user_id, member, revision)
		SELECT $1, $2, u, o, r FROM unnest($3::text[], $4::boolean[], $5::bigint[]) x (u, o, r)
		ON CONFLICT (app_id, audience_key, user_id) DO UPDATE SET member = EXCLUDED.member, revision = EXCLUDED.revision`, a.App, a.Key, users, on, revisions)
	return err
}

// AddPart implements feeds.RegisterStore.
func (s *Store) AddPart(ctx context.Context, app, audience string, revision int64, part, parts int, users []string, now time.Time) ([]string, feed.Outcome, error) {
	if users == nil {
		users = []string{}
	}
	other, err := value[bool](ctx, s, "SELECT EXISTS (SELECT 1 FROM audience_parts WHERE app_id = $1 AND name = $2 AND revision = $3 AND parts <> $4)", app, audience, revision, parts)
	if err != nil {
		return nil, 0, err
	}
	if other {
		return nil, feed.Conflict, nil
	}
	if _, err := s.exec(ctx, `INSERT INTO audience_parts (app_id, name, revision, part, parts, user_ids, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (app_id, name, revision, part) DO UPDATE SET user_ids = EXCLUDED.user_ids, created_at = EXCLUDED.created_at`,
		app, audience, revision, part, parts, users, now); err != nil {
		return nil, 0, err
	}
	n, err := value[int](ctx, s, "SELECT count(*) FROM audience_parts WHERE app_id = $1 AND name = $2 AND revision = $3", app, audience, revision)
	if err != nil {
		return nil, 0, err
	}
	if n < parts {
		return nil, feed.Pending, nil
	}
	all, err := rows(ctx, s, text, "SELECT DISTINCT unnest(user_ids) FROM audience_parts WHERE app_id = $1 AND name = $2 AND revision = $3", app, audience, revision)
	if err != nil {
		return nil, 0, err
	}
	// Parts of older revisions can no longer take effect.
	_, err = s.exec(ctx, "DELETE FROM audience_parts WHERE app_id = $1 AND name = $2 AND revision <= $3", app, audience, revision)
	return all, feed.Applied, err
}

// LockPairs implements feeds.RegisterStore. The row of a pair whose first
// user sorts before the other stands for both.
func (s *Store) LockPairs(ctx context.Context, app string, pairs []feeds.Pair) (map[feeds.Pair]feed.State, error) {
	a, b := make([]string, len(pairs)), make([]string, len(pairs))
	for i, p := range pairs {
		a[i], b[i] = p.A, p.B
	}
	if err := s.served(ctx, app); err != nil {
		return nil, err
	}
	if _, err := s.exec(ctx, `INSERT INTO hidden_pairs (app_id, user_id, peer_id, hidden, revision)
		SELECT $1, a, b, false, 0 FROM unnest($2::text[], $3::text[]) x (a, b) ORDER BY a COLLATE "C", b COLLATE "C" ON CONFLICT DO NOTHING`, app, a, b); err != nil {
		return nil, err
	}
	out := make(map[feeds.Pair]feed.State, len(pairs))
	_, err := rows(ctx, s, func(r *sql.Rows) (struct{}, error) {
		var p feeds.Pair
		var state feed.State
		err := r.Scan(&p.A, &p.B, &state.On, &state.Revision)
		out[p] = state
		return struct{}{}, err
	}, `SELECT h.user_id, h.peer_id, h.hidden, h.revision FROM hidden_pairs h
		WHERE h.app_id = $1 AND (h.user_id, h.peer_id) IN (SELECT a COLLATE "C", b COLLATE "C" FROM unnest($2::text[], $3::text[]) x (a, b))
		ORDER BY h.user_id, h.peer_id FOR UPDATE OF h`, app, a, b)
	return out, err
}

// SetPairs implements feeds.RegisterStore.
func (s *Store) SetPairs(ctx context.Context, app string, states map[feeds.Pair]feed.State) error {
	if len(states) == 0 {
		return nil
	}
	var a, b []string
	var hidden []bool
	var revisions []int64
	for p, state := range states {
		a, b = append(a, p.A, p.B), append(b, p.B, p.A)
		hidden, revisions = append(hidden, state.On, state.On), append(revisions, state.Revision, state.Revision)
	}
	_, err := s.exec(ctx, `INSERT INTO hidden_pairs (app_id, user_id, peer_id, hidden, revision)
		SELECT $1, a, b, h, r FROM unnest($2::text[], $3::text[], $4::boolean[], $5::bigint[]) x (a, b, h, r)
		ON CONFLICT (app_id, user_id, peer_id) DO UPDATE SET hidden = EXCLUDED.hidden, revision = EXCLUDED.revision`, app, a, b, hidden, revisions)
	return err
}

// LockPeople implements feeds.RegisterStore.
func (s *Store) LockPeople(ctx context.Context, app string, users []string) (map[string]feeds.Standing, error) {
	if err := s.served(ctx, app); err != nil {
		return nil, err
	}
	if _, err := s.exec(ctx, "INSERT INTO people (app_id, user_id) SELECT $1, u FROM unnest($2::text[]) u ORDER BY u COLLATE \"C\" ON CONFLICT DO NOTHING", app, users); err != nil {
		return nil, err
	}
	out := make(map[string]feeds.Standing, len(users))
	_, err := rows(ctx, s, func(r *sql.Rows) (struct{}, error) {
		var user string
		var p feeds.Standing
		err := r.Scan(&user, &p.Subscriptions, &p.Deleted)
		out[user] = p
		return struct{}{}, err
	}, "SELECT user_id, subscriptions, deleted_at IS NOT NULL FROM people WHERE app_id = $1 AND user_id = ANY ($2) ORDER BY user_id FOR UPDATE", app, users)
	return out, err
}

func split(edges []feeds.Edge) (subscribers, authors []string) {
	for _, e := range edges {
		subscribers, authors = append(subscribers, e.Subscriber), append(authors, e.Author)
	}
	return subscribers, authors
}

// Subscriptions implements feeds.RegisterStore.
func (s *Store) Subscriptions(ctx context.Context, app string, edges []feeds.Edge) (map[feeds.Edge]feed.State, error) {
	subscribers, authors := split(edges)
	out := make(map[feeds.Edge]feed.State, len(edges))
	_, err := rows(ctx, s, func(r *sql.Rows) (struct{}, error) {
		var e feeds.Edge
		var state feed.State
		err := r.Scan(&e.Subscriber, &e.Author, &state.On, &state.Revision)
		out[e] = state
		return struct{}{}, err
	}, `SELECT f.subscriber, f.author, f.active, f.revision FROM subscriptions f
		WHERE f.app_id = $1 AND (f.subscriber, f.author) IN (SELECT a COLLATE "C", b COLLATE "C" FROM unnest($2::text[], $3::text[]) x (a, b))`, app, subscribers, authors)
	return out, err
}

// SetSubscriptions implements feeds.RegisterStore. The people of states are
// locked, by LockPeople.
func (s *Store) SetSubscriptions(ctx context.Context, app string, before, states map[feeds.Edge]feed.State, now time.Time) error {
	if len(states) == 0 {
		return nil
	}
	var edges []feeds.Edge
	var on []bool
	var revisions []int64
	moved := counts{}
	for e, state := range states {
		edges, on, revisions = append(edges, e), append(on, state.On), append(revisions, state.Revision)
		switch {
		case state.On && !before[e].On:
			moved.add(e, 1)
		case !state.On && before[e].On:
			moved.add(e, -1)
		}
	}
	subscribers, authors := split(edges)
	if _, err := s.exec(ctx, `INSERT INTO subscriptions AS f (app_id, subscriber, author, active, revision, created_at)
		SELECT $1, a, b, o, r, $6 FROM unnest($2::text[], $3::text[], $4::boolean[], $5::bigint[]) x (a, b, o, r)
		ON CONFLICT (app_id, subscriber, author) DO UPDATE SET active = EXCLUDED.active, revision = EXCLUDED.revision,
			created_at = CASE WHEN f.active = EXCLUDED.active THEN f.created_at ELSE EXCLUDED.created_at END`,
		app, subscribers, authors, on, revisions, now); err != nil {
		return err
	}
	return s.move(ctx, app, moved)
}

// counts are changes of the numbers of subscribers and subscriptions, by
// user.
type counts map[string][2]int64

func (c counts) add(e feeds.Edge, by int64) {
	a := c[e.Subscriber]
	a[1] += by
	c[e.Subscriber] = a
	b := c[e.Author]
	b[0] += by
	c[e.Author] = b
}

// move moves the counts of people, whose rows are locked.
func (s *Store) move(ctx context.Context, app string, moved counts) error {
	var users []string
	var subscribers, subscriptions []int64
	for user, by := range moved {
		users, subscribers, subscriptions = append(users, user), append(subscribers, by[0]), append(subscriptions, by[1])
	}
	if len(users) == 0 {
		return nil
	}
	_, err := s.exec(ctx, `UPDATE people p SET subscribers = p.subscribers + x.s, subscriptions = p.subscriptions + x.t
		FROM unnest($2::text[], $3::bigint[], $4::bigint[]) x (u, s, t) WHERE p.app_id = $1 AND p.user_id = x.u COLLATE "C"`, app, users, subscribers, subscriptions)
	return err
}
