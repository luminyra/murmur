package persistence

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// The scopes of listings.
const everyone = "*"

func authorScope(user string) string { return "u:" + user }
func audienceScope(key int64) string { return "a:" + strconv.FormatInt(key, 10) }

const postColumns = `p.app_id, p.id, p.author, p.by_backend, p.request_id, p.text, p.attachments, p.tags, p.place, p.refs, p.attributes,
	p.visibility, p.audiences, p.created_at, p.deleted_at IS NOT NULL`

// scanned returns where postColumns go.
func scanned(p *feed.Post) []any {
	return []any{
		&p.App, &p.ID, &p.Author, &p.ByBackend, &p.RequestID, &p.Text, column[[]feed.Attachment]{&p.Attachments}, column[[]string]{&p.Tags}, &p.Place,
		column[[]feed.Ref]{&p.Refs}, column[map[string]string]{&p.Attributes}, &p.Visibility, column[[]string]{&p.Audiences}, &p.CreatedAt, &p.Deleted,
	}
}

func (s *Store) post(ctx context.Context, where string, args ...any) (feed.Post, error) {
	var p feed.Post
	err := s.db.Conn(ctx).QueryRowContext(ctx, "SELECT "+postColumns+" FROM posts p WHERE "+where, args...).Scan(scanned(&p)...)
	return p, missing(err)
}

// PostByRequest implements feeds.PostStore.
func (s *Store) PostByRequest(ctx context.Context, app, author string, byBackend bool, requestID string) (feed.Post, error) {
	return s.post(ctx, "p.app_id = $1 AND p.author = $2 AND p.by_backend = $3 AND p.request_id = $4", app, author, byBackend, requestID)
}

// Post implements feeds.PostStore.
func (s *Store) Post(ctx context.Context, app, id string) (feed.Post, error) {
	return s.post(ctx, "p.app_id = $1 AND p.id = $2 AND p.deleted_at IS NULL", app, id)
}

// VisiblePost implements feeds.PostStore.
func (s *Store) VisiblePost(ctx context.Context, u feeds.User, id string) (feed.Post, error) {
	return s.post(ctx, "p.app_id = $1 AND p.id = $3 AND p.deleted_at IS NULL AND "+visible("p"), u.App, u.ID, id)
}

// WasPost implements feeds.PostStore.
func (s *Store) WasPost(ctx context.Context, app, author, id string) (bool, error) {
	return value[bool](ctx, s, `SELECT EXISTS (SELECT 1 FROM posts WHERE app_id = $1 AND id = $2 AND deleted_at IS NOT NULL
		AND ($3 = '' OR author = $3))`, app, id, author)
}

// PostAudiences implements feeds.PostStore.
func (s *Store) PostAudiences(ctx context.Context, u feeds.User, names []string) ([]feeds.PostAudience, error) {
	return rows(ctx, s, func(r *sql.Rows) (feeds.PostAudience, error) {
		var a feeds.PostAudience
		err := r.Scan(&a.App, &a.Name, &a.Key, &a.Owner, &a.Posting, &a.Member)
		return a, err
	}, `SELECT a.app_id, a.name, a.key, a.owner, a.posting,
			`+member("m.audience_key = a.key")+`
		FROM audiences a WHERE a.app_id = $1 AND a.name = ANY ($3) AND a.revision > a.deleted_revision ORDER BY a.name FOR SHARE OF a`,
		u.App, u.ID, names)
}

// AddPost implements feeds.PostStore.
func (s *Store) AddPost(ctx context.Context, p feed.Post, audiences []feeds.PostAudience) (bool, error) {
	attachments, err := encoded("[]", p.Attachments, len(p.Attachments))
	if err != nil {
		return false, err
	}
	tags, err := encoded("[]", p.Tags, len(p.Tags))
	if err != nil {
		return false, err
	}
	refs, err := encoded("[]", p.Refs, len(p.Refs))
	if err != nil {
		return false, err
	}
	attributes, err := encoded("{}", p.Attributes, len(p.Attributes))
	if err != nil {
		return false, err
	}
	names, err := encoded("[]", p.Audiences, len(p.Audiences))
	if err != nil {
		return false, err
	}
	keys, scopes := make([]int64, len(audiences)), []string{authorScope(p.Author)}
	if p.Visibility == feed.Everyone {
		scopes = append(scopes, everyone)
	}
	for i, a := range audiences {
		keys[i] = a.Key
		scopes = append(scopes, audienceScope(a.Key))
	}
	if err := s.served(ctx, p.App); err != nil {
		return false, err
	}
	// The same request at the same moment waits here for the first one to
	// commit, and then does nothing.
	n, err := s.exec(ctx, `INSERT INTO posts (app_id, id, author, by_backend, request_id, text, attachments, tags, place, refs, attributes, visibility, audiences, audience_keys, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15) ON CONFLICT (app_id, author, by_backend, request_id) DO NOTHING`,
		p.App, p.ID, p.Author, p.ByBackend, p.RequestID, p.Text, attachments, tags, p.Place, refs, attributes, p.Visibility, names, keys, p.CreatedAt)
	if err != nil || n == 0 {
		return false, err
	}
	_, err = s.exec(ctx, `INSERT INTO listings (app_id, scope, tag, created_at, post_id, author, visibility, audience_keys)
		SELECT $1, scope, tag, $2, $3, $4, $5, $6 FROM unnest($7::text[]) scope, unnest($8::text[]) tag`,
		p.App, p.CreatedAt, p.ID, p.Author, p.Visibility, keys, scopes, append([]string{""}, p.Tags...))
	if err == nil {
		err = s.countDay(ctx, p.App, p.CreatedAt, 1, 0)
	}
	return err == nil, err
}

// countDay counts what was made on a day, in one of its rows.
func (s *Store) countDay(ctx context.Context, app string, at time.Time, posts, comments int) error {
	_, err := s.exec(ctx, `INSERT INTO daily_counts AS d (app_id, day, slot, posts, comments) VALUES ($1, $2::date, pg_backend_pid() % 16, $3, $4)
		ON CONFLICT (app_id, day, slot) DO UPDATE SET posts = d.posts + $3, comments = d.comments + $4`, app, at.UTC().Format(time.DateOnly), posts, comments)
	return err
}

// DeletePost implements feeds.PostStore.
func (s *Store) DeletePost(ctx context.Context, p feed.Post, by feed.Actor, reason string, now time.Time) (bool, error) {
	n, err := s.exec(ctx, `UPDATE posts SET text = '', attachments = '[]', tags = '[]', place = '', refs = '[]', attributes = '{}', deleted_at = $3, deleted_by = $4, delete_reason = $5, taken_down = $6
		WHERE app_id = $1 AND id = $2 AND deleted_at IS NULL`, p.App, p.ID, now, by, reason, by.TakesDown())
	if err != nil || n == 0 {
		return false, err
	}
	_, err = s.exec(ctx, "DELETE FROM listings WHERE app_id = $1 AND post_id = $2", p.App, p.ID)
	return err == nil, err
}

// Hidden implements feeds.PostStore.
func (s *Store) Hidden(ctx context.Context, app, a, b string) (bool, error) {
	return value[bool](ctx, s, "SELECT EXISTS (SELECT 1 FROM hidden_pairs WHERE app_id = $1 AND user_id = $2 AND peer_id = $3 AND hidden)", app, a, b)
}

// Deleted implements feeds.PostStore.
func (s *Store) Deleted(ctx context.Context, u feeds.User) (bool, error) {
	return value[bool](ctx, s, "SELECT EXISTS (SELECT 1 FROM people WHERE app_id = $1 AND user_id = $2 AND deleted_at IS NOT NULL)", u.App, u.ID)
}
