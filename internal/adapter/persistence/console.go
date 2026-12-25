package persistence

import (
	"context"
	"database/sql"
	"time"

	"github.com/luminyra/murmur/internal/application/console"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

var _ console.Store = consoleStore{}

// consoleStore is what the operators' console reads. In every statement $1
// is the app.
type consoleStore struct{ *Store }

// Console returns the Store of the operators' console.
func (s *Store) Console() console.Store { return consoleStore{s} }

// spots builds the statement that goes through part of a table from one
// position on: outer selects from its rows, aliased s, which has the columns
// at, id and of.
type spots struct {
	args  params
	table string
	at    string // the column of the time
	id    string
	of    string // a further column that match needs, or NULL
	where string
	match string
}

func (q spots) statement(f console.Filter, after feeds.Position, limit int) (string, []any) {
	at, id := from(after)
	if !f.Until.IsZero() && at.After(f.Until) {
		at, id = f.Until, ""
	}
	where := q.where + " AND (" + q.at + ", " + q.id + ") < (" + q.args.add(at) + ", " + q.args.add(id) + ")"
	if !f.Since.IsZero() {
		where += " AND " + q.at + " >= " + q.args.add(f.Since)
	}
	return "SELECT s.at, s.id, " + q.match + " FROM (SELECT " + q.at + " AS at, " + q.id + " AS id, " + q.of + " AS of FROM " + q.table + " WHERE " + where +
		" ORDER BY " + q.at + " DESC, " + q.id + " DESC LIMIT " + q.args.add(limit) + ") s ORDER BY s.at DESC, s.id DESC", q.args
}

// goneWhere is the condition of what is in state f.State and not live.
func goneWhere(f console.Filter) string {
	if f.State == console.TakenDown {
		return " AND deleted_at IS NOT NULL AND taken_down"
	}
	return " AND deleted_at IS NOT NULL AND NOT taken_down"
}

func postSpots(app string, f console.Filter, key int64, after feeds.Position, limit int) (string, []any) {
	q := spots{args: params{app}, at: "created_at", id: "id", of: "audience_keys", match: "true"}
	switch {
	case f.State != console.Live:
		q.table, q.where = "posts", "app_id = $1"+goneWhere(f)
		if f.Author != "" {
			q.where += " AND author = " + q.args.add(f.Author)
		}
	case f.Author != "":
		q.table, q.id, q.where = "listings", "post_id", "app_id = $1 AND tag = '' AND scope = "+q.args.add(authorScope(f.Author))
	case f.Audience != "":
		q.table, q.id, q.where = "listings", "post_id", "app_id = $1 AND tag = '' AND scope = "+q.args.add(audienceScope(key))
		return q.statement(f, after, limit)
	default:
		q.table, q.where = "posts", "app_id = $1 AND deleted_at IS NULL"
	}
	if f.Audience != "" {
		q.match = q.args.add(key) + " = ANY (s.of)"
	}
	return q.statement(f, after, limit)
}

func commentSpots(app string, f console.Filter, key int64, after feeds.Position, limit int) (string, []any) {
	q := spots{args: params{app}, table: "comments", at: "created_at", id: "id", of: "post_id", where: "app_id = $1", match: "true"}
	// The post is read for each row by itself, however many there are.
	post := func(is string) string {
		return "COALESCE((SELECT " + is + " FROM posts p WHERE p.app_id = $1 AND p.id = s.of), false)"
	}
	if f.State == console.Live {
		// Those of a deleted post are gone too, though not yet swept.
		q.where += " AND deleted_at IS NULL"
		q.match = post("p.deleted_at IS NULL")
	} else {
		q.where += goneWhere(f)
	}
	if f.Author != "" {
		q.where += " AND author = " + q.args.add(f.Author)
	}
	if f.Audience != "" {
		in := q.args.add(key) + " = ANY (p.audience_keys)"
		if f.State == console.Live {
			in += " AND p.deleted_at IS NULL"
		}
		q.match = post(in)
	}
	return q.statement(f, after, limit)
}

func scanSpot(r *sql.Rows) (console.Spot, error) {
	var x console.Spot
	err := r.Scan(&x.At, &x.ID, &x.Match)
	return x, err
}

// PostSpots implements console.Store.
func (s consoleStore) PostSpots(ctx context.Context, app string, f console.Filter, key int64, after feeds.Position, limit int) ([]console.Spot, error) {
	stmt, args := postSpots(app, f, key, after, limit)
	return rows(ctx, s.Store, scanSpot, stmt, args...)
}

// CommentSpots implements console.Store.
func (s consoleStore) CommentSpots(ctx context.Context, app string, f console.Filter, key int64, after feeds.Position, limit int) ([]console.Spot, error) {
	stmt, args := commentSpots(app, f, key, after, limit)
	return rows(ctx, s.Store, scanSpot, stmt, args...)
}

// standing are the columns of the cases about the post or comment aliased a.
func standing(a string) string {
	of := "x.app_id = $1 AND x.subject_id = " + a + ".id"
	return `EXISTS (SELECT 1 FROM report_cases x WHERE ` + of + `),
		COALESCE((SELECT x.id FROM report_cases x WHERE ` + of + ` AND x.settled_at IS NULL), ''),
		COALESCE((SELECT x.report_count FROM report_cases x WHERE ` + of + ` AND x.settled_at IS NULL), 0)`
}

func scannedStanding(s *console.Standing) []any {
	return []any{&s.Reported, &s.OpenCase, &s.OpenReports}
}

// moment is a time that may be NULL, and then zero.
type moment struct{ *time.Time }

// Scan implements sql.Scanner.
func (m moment) Scan(src any) error {
	var t sql.NullTime
	err := t.Scan(src)
	*m.Time = t.Time
	return err
}

func scannedDeletion(d *console.Deletion) []any { return []any{moment{&d.At}, &d.By, &d.Reason} }

var consolePosts = "SELECT " + postColumns + `, p.comment_count, p.deleted_at, p.deleted_by, p.delete_reason, ` + standing("p") + `,
	(SELECT COALESCE(jsonb_object_agg(k.reaction, k.count), '{}') FROM reaction_counts k WHERE k.app_id = $1 AND k.post_id = p.id)
	FROM posts p WHERE p.app_id = $1 AND p.id = ANY ($2) ORDER BY p.created_at DESC, p.id DESC`

// Posts implements console.Store.
func (s consoleStore) Posts(ctx context.Context, app string, ids []string) ([]console.Post, error) {
	return rows(ctx, s.Store, func(r *sql.Rows) (console.Post, error) {
		var p console.Post
		into := append(append(scanned(&p.Post), &p.Comments), scannedDeletion(&p.Deletion)...)
		err := r.Scan(append(append(into, scannedStanding(&p.Standing)...), column[map[string]int64]{&p.Counts})...)
		return p, err
	}, consolePosts, app, ids)
}

// consoleComments has the deletion of the comment, or else that of its post.
var consoleComments = "SELECT " + commentColumns + `, COALESCE(c.deleted_at, p.deleted_at),
		CASE WHEN c.deleted_at IS NULL THEN p.deleted_by ELSE c.deleted_by END, CASE WHEN c.deleted_at IS NULL THEN p.delete_reason ELSE c.delete_reason END,
		` + standing("c") + `, p.visibility, p.audiences
	FROM comments c JOIN posts p ON p.app_id = $1 AND p.id = c.post_id WHERE c.app_id = $1`

func scanConsoleComment(r *sql.Rows) (console.Comment, error) {
	var c console.Comment
	into := append(append(scannedComment(&c.CommentView), scannedDeletion(&c.Deletion)...), scannedStanding(&c.Standing)...)
	err := r.Scan(append(into, &c.Visibility, column[[]string]{&c.Audiences})...)
	return c, err
}

// Comments implements console.Store.
func (s consoleStore) Comments(ctx context.Context, app string, ids []string) ([]console.Comment, error) {
	return rows(ctx, s.Store, scanConsoleComment, consoleComments+" AND c.id = ANY ($2) ORDER BY c.created_at DESC, c.id DESC", app, ids)
}

const commentsOn = " AND c.post_id = $2 AND (c.created_at, c.id) > ($3, $4) AND c.deleted_at IS NULL ORDER BY c.created_at, c.id LIMIT $5"

// CommentsOn implements console.Store.
func (s consoleStore) CommentsOn(ctx context.Context, app, postID string, after feeds.Position, limit int) ([]console.Comment, error) {
	return rows(ctx, s.Store, scanConsoleComment, consoleComments+commentsOn, app, postID, after.At, after.ID, limit)
}

// caseViews has the deletion of what was reported: of a comment that of
// itself or its post, and of what murmur forgot since, what the case says.
var caseViews = "SELECT " + caseColumns + `, c.kinds, c.settled_at, c.settled_by, c.settled_by_id, c.settle_reason,
		CASE WHEN p.id IS NULL OR c.subject = 2 AND m.id IS NULL THEN COALESCE(c.settled_at, c.last_at) ELSE COALESCE(m.deleted_at, p.deleted_at) END,
		CASE WHEN p.id IS NULL OR c.subject = 2 AND m.id IS NULL THEN CASE WHEN c.resolution = 'taken_down' THEN c.settled_by ELSE '' END
			WHEN m.deleted_at IS NOT NULL THEN m.deleted_by ELSE p.deleted_by END
	FROM report_cases c LEFT JOIN posts p ON p.app_id = $1 AND p.id = c.post_id LEFT JOIN comments m ON m.app_id = $1 AND c.subject = 2 AND m.id = c.subject_id
	WHERE c.app_id = $1`

func scanCaseView(r *sql.Rows) (console.Case, error) {
	var row caseRow
	var c console.Case
	var kinds map[string]int64
	var d console.Deletion
	err := r.Scan(append(row.scanned(), column[map[string]int64]{&kinds}, moment{&c.Settled.At}, &c.Settled.By, &c.Settled.ByID, &c.Settled.Reason, moment{&d.At}, &d.By)...)
	c.Case, c.State = row.domain(), d.State()
	c.Settled.Resolution = c.Resolution
	for kind, n := range kinds {
		c.Kinds = append(c.Kinds, console.KindCount{Kind: kind, Count: n})
	}
	return c, err
}

func casesPage(app string, f console.CaseFilter, after feeds.Position, limit int) (string, []any) {
	at, id := from(after)
	args := params{app}
	where, by := " AND c.settled_at IS NULL", "c.last_at"
	if f.Settled {
		where, by = " AND c.settled_at IS NOT NULL", "c.settled_at"
	}
	if f.Author != "" {
		where += " AND c.author = " + args.add(f.Author)
	}
	return caseViews + where + " AND (" + by + ", c.id) < (" + args.add(at) + ", " + args.add(id) + ") ORDER BY " + by + " DESC, c.id DESC LIMIT " + args.add(limit), args
}

// Cases implements console.Store.
func (s consoleStore) Cases(ctx context.Context, app string, f console.CaseFilter, after feeds.Position, limit int) ([]console.Case, error) {
	stmt, args := casesPage(app, f, after, limit)
	return rows(ctx, s.Store, scanCaseView, stmt, args...)
}

// CaseView implements console.Store.
func (s consoleStore) CaseView(ctx context.Context, app, id string) (console.Case, error) {
	found, err := rows(ctx, s.Store, scanCaseView, caseViews+" AND c.id = $2", app, id)
	if err == nil && len(found) == 0 {
		err = feed.ErrNotFound
	}
	if err != nil {
		return console.Case{}, err
	}
	return found[0], nil
}

const reportsPage = "SELECT " + reportColumns + `, c.subject, c.subject_id, c.post_id, c.author, c.resolution, c.visibility
	FROM reports r JOIN report_cases c ON c.app_id = $1 AND c.id = r.case_id
	WHERE r.app_id = $1 AND (r.created_at, r.id) < ($3, $4) AND `

const (
	caseReportsPage = reportsPage + "r.case_id = $2 ORDER BY r.created_at DESC, r.id DESC LIMIT $5"
	reportsByPage   = reportsPage + "r.reporter = $2 AND r.reporter <> '' ORDER BY r.created_at DESC, r.id DESC LIMIT $5"
)

func (s consoleStore) reports(ctx context.Context, stmt, app, of string, after feeds.Position, limit int) ([]console.Report, error) {
	at, id := from(after)
	return rows(ctx, s.Store, func(r *sql.Rows) (console.Report, error) {
		var x console.Report
		var subject string
		err := r.Scan(append(scannedReport(&x.Report), &x.Subject, &subject, &x.PostID, &x.Author, &x.Resolution, &x.Visibility)...)
		if x.Subject == feed.OfComment {
			x.CommentID = subject
		}
		return x, err
	}, stmt, app, of, at, id, limit)
}

// CaseReports implements console.Store.
func (s consoleStore) CaseReports(ctx context.Context, app, caseID string, after feeds.Position, limit int) ([]console.Report, error) {
	return s.reports(ctx, caseReportsPage, app, caseID, after, limit)
}

// ReportsBy implements console.Store.
func (s consoleStore) ReportsBy(ctx context.Context, app, user string, after feeds.Position, limit int) ([]console.Report, error) {
	return s.reports(ctx, reportsByPage, app, user, after, limit)
}

// Days implements console.Store.
func (s consoleStore) Days(ctx context.Context, app string, since time.Time) ([]console.Day, error) {
	return rows(ctx, s.Store, func(r *sql.Rows) (console.Day, error) {
		var d console.Day
		err := r.Scan(&d.Date, &d.Posts, &d.Comments)
		return d, err
	}, "SELECT day, sum(posts)::bigint, sum(comments)::bigint FROM daily_counts WHERE app_id = $1 AND day >= $2::date GROUP BY day", app, since.Format(time.DateOnly))
}

const openCount = `SELECT count(*), COALESCE(sum(n), 0)::bigint FROM (
	SELECT report_count AS n FROM report_cases WHERE app_id = $1 AND settled_at IS NULL ORDER BY last_at DESC, id DESC LIMIT $2) x`

// OpenCount implements console.Store.
func (s consoleStore) OpenCount(ctx context.Context, app string, most int) (cases, reports int64, err error) {
	err = s.db.Conn(ctx).QueryRowContext(ctx, openCount, app, most).Scan(&cases, &reports)
	return cases, reports, err
}

// lastTakedowns reads wake's table, whose own queries know one action at a
// time, by the index murmur_audit_takedowns.
const lastTakedowns = `SELECT a.resource_type, a.resource_id, COALESCE(a.attrs ->> 'post', ''), COALESCE(a.attrs ->> 'author', ''), a.reason, a.occurred_at, a.actor_kind, a.actor_id
	FROM murmur_audit a WHERE a.stream = $1 AND a.action IN ('post.delete', 'comment.delete') ORDER BY a.occurred_at DESC, a.id DESC LIMIT $2`

// Takedowns implements console.Store.
func (s consoleStore) Takedowns(ctx context.Context, app string, limit int) ([]console.Takedown, error) {
	return rows(ctx, s.Store, func(r *sql.Rows) (console.Takedown, error) {
		var t console.Takedown
		var kind, id, actor string
		err := r.Scan(&kind, &id, &t.PostID, &t.Author, &t.Reason, &t.At, &actor, &t.ByID)
		if t.Subject = feed.OfPost; kind == "comment" {
			t.Subject, t.CommentID = feed.OfComment, id
		} else {
			t.PostID = id
		}
		if t.By = feed.ByBackend; actor == "user" {
			t.By = feed.ByOperator
		}
		return t, err
	}, lastTakedowns, app, limit)
}

// userCounts counts each up to $4. $2 is the user and $3 their scope.
const userCounts = `SELECT (SELECT deleted_at FROM people WHERE app_id = $1 AND user_id = $2),
	(SELECT count(*) FROM (SELECT 1 FROM listings WHERE app_id = $1 AND scope = $3 AND tag = '' LIMIT $4) x),
	(SELECT count(*) FROM (SELECT 1 FROM comments WHERE app_id = $1 AND author = $2 AND deleted_at IS NULL LIMIT $4) x),
	(SELECT count(*) FROM (SELECT 1 FROM posts WHERE app_id = $1 AND author = $2 AND deleted_at IS NOT NULL AND taken_down LIMIT $4) x),
	(SELECT count(*) FROM (SELECT 1 FROM comments WHERE app_id = $1 AND author = $2 AND deleted_at IS NOT NULL AND taken_down LIMIT $4) x),
	(SELECT count(*) FROM (SELECT 1 FROM reports WHERE app_id = $1 AND reporter = $2 AND reporter <> '' LIMIT $4) x),
	(SELECT count(*) FROM (SELECT 1 FROM report_cases WHERE app_id = $1 AND author = $2 AND settled_at IS NULL LIMIT $4) x),
	(SELECT count(*) FROM (SELECT 1 FROM report_cases WHERE app_id = $1 AND author = $2 AND settled_at IS NOT NULL LIMIT $4) x),
	COALESCE((SELECT subscribers FROM people WHERE app_id = $1 AND user_id = $2), 0),
	COALESCE((SELECT subscriptions FROM people WHERE app_id = $1 AND user_id = $2), 0)`

// Counts implements console.Store.
func (s consoleStore) Counts(ctx context.Context, app, user string, most int) (console.Counts, error) {
	var c console.Counts
	err := s.db.Conn(ctx).QueryRowContext(ctx, userCounts, app, user, authorScope(user), most).Scan(moment{&c.DeletedAt}, &c.Posts, &c.Comments,
		&c.PostsTakenDown, &c.CommentsTakenDown, &c.Reports, &c.OpenCases, &c.SettledCases, &c.Subscribers, &c.Subscriptions)
	return c, err
}
