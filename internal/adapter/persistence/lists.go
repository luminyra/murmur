package persistence

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// In every statement of a list $1 is the app and $2 the viewer.

// newest is where a list of the newest first starts: after every time a row
// has.
var newest = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

// from returns where a list of the newest first continues.
func from(after feeds.Position) (time.Time, string) {
	if after.At.IsZero() {
		return newest, ""
	}
	return after.At, after.ID
}

// seen is what a post shows the viewer: of the names of its audiences those
// that they are a member of, unless they are its author or, without a user
// ID, the backend. The names of the reactions are in the parameter $3.
const seen = `p.comment_count,
	CASE WHEN p.visibility <> 2 OR p.author = $2 OR $2 = '' THEN p.audiences ELSE COALESCE((SELECT jsonb_agg(p.audiences -> (o - 1)::int ORDER BY o)
		FROM unnest(p.audience_keys) WITH ORDINALITY x (k, o) WHERE EXISTS (SELECT 1 FROM memberships m
			WHERE m.app_id = $1 AND m.user_id = $2 AND m.member AND m.audience_key = x.k)), '[]') END,
	(SELECT COALESCE(jsonb_agg(jsonb_build_object(
		'n', COALESCE((SELECT k.count FROM reaction_counts k WHERE k.app_id = $1 AND k.post_id = p.id AND k.reaction = x.r COLLATE "C"), 0),
		'm', EXISTS (SELECT 1 FROM reactions r WHERE r.app_id = $1 AND r.post_id = p.id AND r.reaction = x.r COLLATE "C" AND r.user_id = $2 AND r.active)
		) ORDER BY x.o), '[]') FROM unnest($3::text[]) WITH ORDINALITY x (r, o))`

// tally is one reaction of a post, as seen reads it.
type tally struct {
	N int64 `json:"n"`
	M bool  `json:"m"`
}

func scanPost(reactions []string) func(*sql.Rows) (feeds.PostView, error) {
	return func(r *sql.Rows) (feeds.PostView, error) {
		var p feeds.PostView
		var audiences []string
		var found []tally
		err := r.Scan(append(scanned(&p.Post), &p.Comments, column[[]string]{&audiences}, column[[]tally]{&found})...)
		p.Audiences = audiences
		p.Reactions = make([]feeds.ReactionView, len(found))
		for i, x := range found {
			p.Reactions[i] = feeds.ReactionView{Name: reactions[i], Count: x.N, Mine: x.M}
		}
		return p, err
	}
}

// PostView implements feeds.Reader.
func (s *Store) PostView(ctx context.Context, u feeds.User, id string, reactions []string) (feeds.PostView, error) {
	where := "p.app_id = $1 AND p.id = $4 AND p.deleted_at IS NULL"
	if u.ID != "" {
		where += " AND " + visible("p")
	}
	found, err := rows(ctx, s, scanPost(reactions), "SELECT "+postColumns+", "+seen+" FROM posts p WHERE "+where, u.App, u.ID, reactions, id)
	if err == nil && len(found) == 0 {
		err = feed.ErrNotFound
	}
	if err != nil {
		return feeds.PostView{}, err
	}
	return found[0], nil
}

// Posts implements feeds.Reader.
func (s *Store) Posts(ctx context.Context, u feeds.User, f feeds.PostFilter, reactions []string, after feeds.Position, limit int) ([]feeds.PostView, error) {
	key := int64(0)
	if f.Audience != "" {
		a, err := s.Audience(ctx, u.App, f.Audience)
		if errors.Is(err, feed.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		key = a.Key
	}
	stmt, args := postsPage(u, f, key, reactions, after, limit)
	return rows(ctx, s, scanPost(reactions), stmt, args...)
}

// postsPage returns the statement of a page of posts and its arguments. It
// finds the page in listings alone, then reads its posts. key is that of
// f.Audience.
func postsPage(u feeds.User, f feeds.PostFilter, key int64, reactions []string, after feeds.Position, limit int) (string, []any) {
	args := params{u.App, u.ID, reactions}
	at, id := from(after)
	l := listing{at: args.add(at), id: args.add(id), limit: args.add(limit)}
	for _, tag := range f.Tags {
		l.tags = append(l.tags, args.add(tag))
	}
	if len(l.tags) == 0 {
		l.tags = []string{"''"}
	}
	return "SELECT " + postColumns + ", " + seen + " FROM (" + l.page(u, f, key, &args) + `) l
		JOIN posts p ON p.app_id = $1 AND p.id = l.post_id ORDER BY l.created_at DESC, l.post_id DESC`, args
}

// listing builds the statement of one page of a list of posts. A list is the
// newest of one or more branches, each the ranges of the primary key of
// listings, one per scope and tag, that are in the list's order already: the
// statement reads no more of a range than a page, and what it reads but does
// not show is only what the viewer may not see there.
type listing struct {
	tags          []string // the parameters that hold the tags, or the empty one
	at, id, limit string   // those of where the page starts, and its size
}

// page returns the statement that finds a page of f: the posts' times and
// IDs.
func (l listing) page(u feeds.User, f feeds.PostFilter, key int64, args *params) string {
	mine := func(where string) string { return l.branch("", args.add(authorScope(u.ID)), where) }
	switch {
	case f.Reaction != "":
		return l.reacted(args.add(f.Reaction), len(f.Tags) > 0)
	case f.Author != "":
		return l.newest(l.branch("", args.add(authorScope(f.Author)), ""))
	case f.Audience != "":
		k := args.add(key)
		in := member("m.audience_key = " + k)
		// Its members read its range. Others find their own posts for it.
		return l.newest(l.branch("", args.add(audienceScope(key)), in), mine(k+" = ANY (l.audience_keys) AND NOT "+in))
	case f.Following:
		return l.newest(l.branch("(SELECT 'u:' || f.author AS scope FROM subscriptions f WHERE f.app_id = $1 AND f.subscriber = $2 AND f.active)", "s.scope", ""), mine(""))
	}
	// Everything: what is for everyone, what is for the viewer's audiences,
	// and their own.
	return l.newest(
		l.branch("", "'"+everyone+"'", ""),
		l.branch("(SELECT 'a:' || m.audience_key AS scope FROM memberships m WHERE m.app_id = $1 AND m.user_id = $2 AND m.member)", "s.scope", ""),
		mine(""),
	)
}

// branch returns the newest of the range of scope, for each row of each
// unless that is empty, and of each tag, of what meets where. Each tag has a
// part of its own, in which PostgreSQL sees how common it is: of tags in an
// array it takes every one for rare, and sorts all the posts of a common
// one.
func (l listing) branch(each, scope, where string) string {
	if where != "" {
		where = " AND " + where
	}
	parts := make([]string, len(l.tags))
	for i, tag := range l.tags {
		parts[i] = "(SELECT l.created_at, l.post_id FROM listings l WHERE l.app_id = $1 AND l.scope = " + scope + " AND l.tag = " + tag + where +
			" AND (l.created_at, l.post_id) < (" + l.at + ", " + l.id + ") AND " + visible("l") +
			" ORDER BY l.created_at DESC, l.post_id DESC LIMIT " + l.limit + ")"
		if each != "" {
			parts[i] = "SELECT n.created_at, n.post_id FROM " + each + " s CROSS JOIN LATERAL " + parts[i] + " n"
		}
	}
	return strings.Join(parts, " UNION ALL ")
}

// newest merges branches, whose ranges may hold the same post.
func (l listing) newest(branches ...string) string {
	return "SELECT DISTINCT created_at, post_id FROM (" + strings.Join(branches, " UNION ALL ") + ") u ORDER BY created_at DESC, post_id DESC LIMIT " + l.limit
}

// reacted returns the statement of a page of the posts on which the viewer
// has reaction. The LIMIT in the lateral part keeps PostgreSQL from turning
// it into a join that reads the posts first.
func (l listing) reacted(reaction string, tagged bool) string {
	tag := ""
	if tagged {
		tag = " AND EXISTS (SELECT 1 FROM listings g WHERE g.app_id = $1 AND g.post_id = r.post_id AND g.tag IN (" + strings.Join(l.tags, ", ") + "))"
	}
	return "SELECT r.post_created_at AS created_at, r.post_id FROM reactions r" +
		" CROSS JOIN LATERAL (SELECT 1 FROM posts p WHERE p.app_id = $1 AND p.id = r.post_id AND p.deleted_at IS NULL AND " + visible("p") + tag + " LIMIT 1) s" +
		" WHERE r.app_id = $1 AND r.user_id = $2 AND r.reaction = " + reaction + " AND r.active AND (r.post_created_at, r.post_id) < (" + l.at + ", " + l.id + ")" +
		" ORDER BY r.post_created_at DESC, r.post_id DESC LIMIT " + l.limit
}

// Comments implements feeds.Reader.
func (s *Store) Comments(ctx context.Context, u feeds.User, postID string, f feeds.CommentFilter, after feeds.Position, limit int) ([]feeds.CommentView, error) {
	args := params{u.App, u.ID, postID, after.At, after.ID, limit}
	return rows(ctx, s, func(r *sql.Rows) (feeds.CommentView, error) {
		var c feeds.CommentView
		err := r.Scan(scannedComment(&c)...)
		return c, err
	}, commentsPage(f, &args), args...)
}

func commentsPage(f feeds.CommentFilter, args *params) string {
	replies := ""
	if f.Top || f.ReplyTo != "" {
		replies = " AND c.reply_to = " + args.add(f.ReplyTo)
	}
	return "SELECT " + commentColumns + " FROM comments c WHERE c.app_id = $1 AND c.post_id = $3" + replies +
		" AND (c.created_at, c.id) > ($4, $5) AND c.deleted_at IS NULL AND " + apart("c.author") + " ORDER BY c.created_at, c.id LIMIT $6"
}

// Reactors implements feeds.Reader.
func (s *Store) Reactors(ctx context.Context, u feeds.User, postID, reaction string, after feeds.Position, limit int) ([]feeds.Reactor, error) {
	at, id := from(after)
	return rows(ctx, s, func(r *sql.Rows) (feeds.Reactor, error) {
		var x feeds.Reactor
		err := r.Scan(&x.UserID, &x.Since)
		return x, err
	}, reactorsPage, u.App, u.ID, postID, reaction, at, id, limit)
}

var reactorsPage = `SELECT r.user_id, r.created_at FROM reactions r WHERE r.app_id = $1 AND r.post_id = $3 AND r.reaction = $4 AND r.active AND NOT r.private
	AND (r.created_at, r.user_id) < ($5, $6) AND ` + apart("r.user_id") + ` ORDER BY r.created_at DESC, r.user_id DESC LIMIT $7`

// Subscribed implements feeds.Reader.
func (s *Store) Subscribed(ctx context.Context, u feeds.User, subscribers bool, after feeds.Position, limit int) ([]feeds.SubscriptionView, error) {
	at, id := from(after)
	return rows(ctx, s, func(r *sql.Rows) (feeds.SubscriptionView, error) {
		var v feeds.SubscriptionView
		err := r.Scan(&v.UserID, &v.Since, &v.Subscribed)
		return v, err
	}, subscribedPage(subscribers), u.App, u.ID, at, id, limit)
}

func subscribedPage(subscribers bool) string {
	me, other, mine := "f.subscriber", "f.author", "true"
	if subscribers {
		me, other = other, me
		mine = "EXISTS (SELECT 1 FROM subscriptions b WHERE b.app_id = $1 AND b.subscriber = $2 AND b.author = f.subscriber AND b.active)"
	}
	return "SELECT " + other + ", f.created_at, " + mine + " FROM subscriptions f WHERE f.app_id = $1 AND " + me + " = $2 AND f.active AND (f.created_at, " +
		other + ") < ($3, $4) AND " + apart(other) + " ORDER BY f.created_at DESC, " + other + " DESC LIMIT $5"
}

// Person implements feeds.Reader.
func (s *Store) Person(ctx context.Context, u feeds.User, id string) (feeds.PersonView, error) {
	p := feeds.PersonView{ID: id}
	err := s.db.Conn(ctx).QueryRowContext(ctx, person, u.App, u.ID, id, authorScope(id)).Scan(&p.Posts, &p.Subscribers, &p.Subscriptions, &p.Subscribed)
	return p, err
}

// person counts the posts that the viewer may see up to 10,000, so that a
// prolific author costs no more than that.
var person = `SELECT (SELECT count(*) FROM (SELECT 1 FROM listings l WHERE l.app_id = $1 AND l.scope = $4 AND l.tag = '' AND ` + visible("l") + ` LIMIT 10000) x),
	COALESCE((SELECT subscribers FROM people WHERE app_id = $1 AND user_id = $3), 0),
	COALESCE((SELECT subscriptions FROM people WHERE app_id = $1 AND user_id = $3), 0),
	EXISTS (SELECT 1 FROM subscriptions WHERE app_id = $1 AND subscriber = $2 AND author = $3 AND active)`
