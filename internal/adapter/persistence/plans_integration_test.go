//go:build integration

package persistence

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/luminyra/cask"
	"github.com/luminyra/cask/casktest"
	"github.com/luminyra/murmur/internal/adapter/persistence/migrations"
	"github.com/luminyra/murmur/internal/application/console"
	"github.com/luminyra/murmur/internal/application/feeds"
)

const databaseURL = "MURMUR_TEST_DATABASE_URL"

// seed makes 120,000 posts of 2,000 people in the app shop over 120,000
// minutes, 1 in 10 for the author's own audience and 1 in 10 for that of a
// team, each with one common and one rare tag; and the same posts again in
// the app blog. In shop, u1 subscribes to 200 people, is a member of 105
// audiences, is hidden from 20 people and has kept 1,000 posts. Post 1 has
// 20,000 reactions, and the first 1,000 posts share 100,000 comments.
var seed = []string{
	`CREATE TEMP TABLE apps AS SELECT unnest(ARRAY['shop', 'blog']) app`,
	`INSERT INTO audiences (app_id, name, key, posting, revision, members_revision) SELECT app, 'friends:u' || a, 1000 + a, 1, 1, 1 FROM apps, generate_series(0, 1999) a`,
	`INSERT INTO audiences (app_id, name, key, posting, revision, members_revision) SELECT app, 'team:' || a, 1 + a, 3, 1, 1 FROM apps, generate_series(0, 99) a`,
	`INSERT INTO posts (app_id, id, author, by_backend, request_id, text, tags, visibility, audiences, audience_keys, created_at)
		SELECT app, 'pst_' || lpad(i::text, 8, '0'), 'u' || a, false, 'r' || i, repeat('text ', 40),
			jsonb_build_array('common' || i % 5, 'rare' || i % 3000), CASE WHEN i % 10 < 2 THEN 2 ELSE 1 END,
			CASE i % 10 WHEN 0 THEN jsonb_build_array('friends:u' || a) WHEN 1 THEN jsonb_build_array('team:' || (i / 10 % 100)) ELSE '[]' END,
			CASE i % 10 WHEN 0 THEN ARRAY[1000 + a] WHEN 1 THEN ARRAY[1 + i / 10 % 100] ELSE '{}' END,
			timestamptz '2026-01-01' + i * interval '1 minute' FROM apps, generate_series(1, 120000) i, LATERAL (SELECT i * 7919 % 2000 AS a) x`,
	`INSERT INTO listings (app_id, scope, tag, created_at, post_id, author, visibility, audience_keys)
		SELECT p.app_id, s.scope, t.tag, p.created_at, p.id, p.author, p.visibility, p.audience_keys FROM posts p,
			LATERAL (SELECT 'u:' || p.author AS scope UNION ALL SELECT '*' WHERE p.visibility = 1 UNION ALL SELECT 'a:' || k FROM unnest(p.audience_keys) k) s,
			LATERAL (SELECT '' AS tag UNION ALL SELECT jsonb_array_elements_text(p.tags)) t`,
	`INSERT INTO memberships (app_id, audience_key, user_id, member, revision)
		SELECT app, 1000 + (a + d) % 2000, 'u' || a, true, 1 FROM apps, generate_series(0, 1999) a, generate_series(1, 1999) d WHERE d <= 50 OR d >= 1950`,
	`INSERT INTO memberships (app_id, audience_key, user_id, member, revision)
		SELECT app, 1 + (a + d * 20) % 100, 'u' || a, true, 1 FROM apps, generate_series(0, 1999) a, generate_series(0, 4) d`,
	`INSERT INTO hidden_pairs (app_id, user_id, peer_id, hidden, revision)
		SELECT app, 'u' || a, 'u' || (a + d) % 2000, true, 1 FROM apps, generate_series(0, 1999) a, generate_series(1, 1999) d
		WHERE d BETWEEN 100 AND 109 OR d BETWEEN 1891 AND 1900`,
	`INSERT INTO subscriptions (app_id, subscriber, author, active, revision, created_at)
		SELECT app, 'u' || a, 'u' || (a + d * 3) % 2000, true, 1, timestamptz '2026-01-01' + d * interval '1 hour' FROM apps, generate_series(0, 1999) a, generate_series(1, 200) d`,
	`INSERT INTO reactions (app_id, post_id, reaction, user_id, active, private, created_at, post_created_at)
		SELECT app_id, id, 'like', 'u' || (length(id) + d), true, false, created_at, created_at FROM posts, generate_series(1, 3) d`,
	`INSERT INTO reactions (app_id, post_id, reaction, user_id, active, private, created_at, post_created_at)
		SELECT app, 'pst_00000001', 'like', 'v' || i, true, false, timestamptz '2026-01-01' + i * interval '1 second', timestamptz '2026-01-01 00:01' FROM apps, generate_series(1, 20000) i`,
	`INSERT INTO reactions (app_id, post_id, reaction, user_id, active, private, created_at, post_created_at)
		SELECT p.app_id, p.id, 'keep', 'u' || a, true, true, p.created_at, p.created_at FROM generate_series(0, 49) a, posts p WHERE p.app_id = 'shop' AND substr(p.id, 5)::int % 117 = a`,
	`INSERT INTO reaction_counts (app_id, post_id, reaction, count) SELECT app_id, post_id, reaction, count(*) FROM reactions WHERE NOT private GROUP BY 1, 2, 3`,
	`INSERT INTO comments (app_id, id, post_id, post_author, author, by_backend, request_id, text, reply_to, created_at)
		SELECT app, 'cmt_' || lpad(i::text, 8, '0'), 'pst_' || lpad((i % 1000 + 1)::text, 8, '0'), 'u1', 'u' || i % 2000, false, 'r' || i, 'text',
			CASE WHEN i / 1000 % 4 = 0 THEN 'cmt_' || lpad((i % 1000 + 1)::text, 8, '0') ELSE '' END, timestamptz '2026-01-01' + i * interval '1 second'
		FROM apps, generate_series(1, 100000) i`,
	// Of the first 40,000 posts and comments every tenth is deleted, and half
	// of those taken down. In shop, 20,000 cases are open and 20,000 settled,
	// 1,000 of each about u1, who made 5,000 reports.
	`UPDATE posts SET deleted_at = created_at, deleted_by = CASE substr(id, 5)::int % 20 WHEN 0 THEN 'operator' ELSE 'author' END, taken_down = substr(id, 5)::int % 20 = 0 WHERE id < 'pst_00040000' AND substr(id, 5)::int % 10 = 0`,
	`UPDATE comments SET deleted_at = created_at, deleted_by = CASE substr(id, 5)::int % 20 WHEN 0 THEN 'backend' ELSE 'author' END, taken_down = substr(id, 5)::int % 20 = 0 WHERE id < 'cmt_00040000' AND substr(id, 5)::int % 10 = 0`,
	`INSERT INTO report_cases (app_id, id, subject, subject_id, post_id, author, content, visibility, made_at, report_count, kinds, first_at, last_at, settled_at, resolution)
		SELECT app, 'cas_' || lpad(i::text, 8, '0'), 1, 'pst_' || lpad(i::text, 8, '0'), 'pst_' || lpad(i::text, 8, '0'), 'u' || CASE WHEN i % 20 = 0 THEN 1 ELSE i END, '{"text": "text"}', 1, at, 2, '{"spam": 2}', at, at,
			CASE WHEN i % 2 = 0 THEN at END, CASE WHEN i % 2 = 0 THEN 'dismissed' ELSE '' END
		FROM apps, generate_series(1, 40000) i, LATERAL (SELECT timestamptz '2026-03-01' + i * interval '1 minute' AS at) x`,
	`INSERT INTO reports (app_id, id, case_id, reporter, kind, created_at)
		SELECT app, 'rpt_' || i || '_' || d, 'cas_' || lpad(i::text, 8, '0'), CASE WHEN d = 1 AND i % 8 = 0 THEN 'u1' ELSE 'v' || (i + d) % 3000 END, 'spam', timestamptz '2026-03-01' + i * interval '1 minute'
		FROM apps, generate_series(1, 40000) i, generate_series(1, 2) d`,
	`INSERT INTO daily_counts (app_id, day, slot, posts, comments) SELECT app, date '2026-01-01' + d, s, 1, 1 FROM apps, generate_series(0, 60) d, generate_series(0, 15) s`,
	`INSERT INTO murmur_audit (id, stream, occurred_at, recorded_at, actor_kind, actor_id, action, resource_type, resource_id, outcome)
		SELECT gen_random_uuid(), app, timestamptz '2026-01-01' + i * interval '1 minute', now(), 'user', 'op', CASE WHEN i % 1000 = 0 THEN 'post.delete' ELSE 'post.read' END, 'post', 'p' || i, 'success'
		FROM apps, generate_series(1, 50000) i`,
	"ANALYZE",
}

var (
	scans     = regexp.MustCompile(`Seq Scan on (listings|posts|comments|reactions|reaction_counts|memberships|hidden_pairs|subscriptions|audiences|report_cases|reports|murmur_audit)( |$)`)
	buffers   = regexp.MustCompile(`Buffers: shared hit=([0-9]+)(?: read=([0-9]+))?`)
	planning  = regexp.MustCompile(`Planning Time: ([0-9.]+) ms`)
	execution = regexp.MustCompile(`Execution Time: ([0-9.]+) ms`)
)

// mostPages is the most pages of 8 kB that one page of a list may look at,
// most of them many times: a plan without a scan may still read too much.
const mostPages = 40_000

// No list reads a whole table, whether PostgreSQL plans for the arguments
// or, after a statement ran a few times, for any.
func TestPlans(t *testing.T) {
	t.Parallel()
	db := casktest.Open(t, databaseURL, migrations.FS)
	conn, err := db.Pool().Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range seed {
		if _, err := conn.ExecContext(t.Context(), stmt); err != nil {
			t.Fatalf("%v\n%s", err, stmt)
		}
	}
	_ = conn.Close()
	deep := feeds.Position{At: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), ID: "pst_"}
	me := feeds.User{App: "shop", ID: "u1"}
	names := []string{"like", "keep"}
	type page struct {
		filter feeds.PostFilter
		key    int64
		after  feeds.Position
	}
	ten := []string{"common1", "common2", "rare1", "rare2", "rare3", "rare4", "rare5", "rare6", "rare7", "rare8"}
	for name, p := range map[string]page{
		"everything":           {},
		"everything, deep":     {after: deep},
		"common tag":           {filter: feeds.PostFilter{Tags: []string{"common1"}}},
		"common tag, deep":     {filter: feeds.PostFilter{Tags: []string{"common1"}}, after: deep},
		"rare tag":             {filter: feeds.PostFilter{Tags: []string{"rare7"}}},
		"ten tags":             {filter: feeds.PostFilter{Tags: ten}},
		"author":               {filter: feeds.PostFilter{Author: "u4"}},
		"author, tag":          {filter: feeds.PostFilter{Author: "u4", Tags: []string{"common1"}}},
		"author, hidden":       {filter: feeds.PostFilter{Author: "u101"}},
		"audience":             {filter: feeds.PostFilter{Audience: "team:1"}, key: 2},
		"audience, deep":       {filter: feeds.PostFilter{Audience: "team:1"}, key: 2, after: deep},
		"audience, tag":        {filter: feeds.PostFilter{Audience: "team:1", Tags: []string{"common1"}}, key: 2},
		"audience, not in it":  {filter: feeds.PostFilter{Audience: "team:2"}, key: 3},
		"following":            {filter: feeds.PostFilter{Following: true}},
		"following, deep":      {filter: feeds.PostFilter{Following: true}, after: deep},
		"following, tag":       {filter: feeds.PostFilter{Following: true, Tags: []string{"rare7"}}},
		"private reaction":     {filter: feeds.PostFilter{Reaction: "keep"}},
		"private reaction, at": {filter: feeds.PostFilter{Reaction: "keep"}, after: deep},
		"private, tag":         {filter: feeds.PostFilter{Reaction: "keep", Tags: []string{"common2"}}},
	} {
		stmt, args := postsPage(me, p.filter, p.key, names, p.after, 21)
		explain(t, db, name, stmt, args)
	}
	explain(t, db, "one post", "SELECT "+postColumns+", "+seen+" FROM posts p WHERE p.app_id = $1 AND p.id = $4 AND p.deleted_at IS NULL AND "+visible("p"),
		[]any{"shop", "u1", names, "pst_00000005"})
	first := "pst_00000001"
	for name, f := range map[string]feeds.CommentFilter{"comments": {}, "top comments": {Top: true}, "replies": {ReplyTo: "cmt_00000001"}} {
		args := params{"shop", "u1", first, time.Time{}, "", 21}
		explain(t, db, name, commentsPage(f, &args), args)
	}
	at, id := from(feeds.Position{})
	explain(t, db, "who reacted", reactorsPage, []any{"shop", "u1", first, "like", at, id, 21})
	explain(t, db, "subscriptions", subscribedPage(false), []any{"shop", "u1", at, id, 21})
	explain(t, db, "subscribers", subscribedPage(true), []any{"shop", "u1", at, id, 21})
	explain(t, db, "a person", person, []any{"shop", "u1", "u4", authorScope("u4")})
	explainConsole(t, db, deep)
}

// explainConsole is TestPlans of what the operators' console reads.
func explainConsole(t *testing.T, db *cask.DB, deep feeds.Position) {
	t.Helper()
	since, until := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 2, 3, 0, 0, 0, 0, time.UTC)
	for name, f := range map[string]console.Filter{
		"all": {State: console.Live}, "days": {State: console.Live, Since: since, Until: until}, "author": {State: console.Live, Author: "u4"},
		"audience": {State: console.Live, Audience: "team:1"}, "both": {State: console.Live, Author: "u4", Audience: "team:1"},
		"deleted": {State: console.Deleted}, "taken down": {State: console.TakenDown}, "taken down of": {State: console.TakenDown, Author: "u1"},
		"deleted for": {State: console.Deleted, Audience: "team:1", Since: since},
	} {
		for from, after := range map[string]feeds.Position{"": {}, ", deep": deep} {
			stmt, args := postSpots("shop", f, 2, after, 21)
			explain(t, db, "posts, "+name+from, stmt, args)
			stmt, args = commentSpots("shop", f, 2, after, 21)
			explain(t, db, "comments, "+name+from, stmt, args)
		}
	}
	var posts, comments []string
	for i := range 100 {
		posts, comments = append(posts, fmt.Sprintf("pst_%08d", i*50)), append(comments, fmt.Sprintf("cmt_%08d", i*50))
	}
	explain(t, db, "console, 100 posts", consolePosts, []any{"shop", posts})
	explain(t, db, "console, 100 comments", consoleComments+" AND c.id = ANY ($2) ORDER BY c.created_at DESC, c.id DESC", []any{"shop", comments})
	explain(t, db, "console, comments on", consoleComments+commentsOn, []any{"shop", "pst_00000001", time.Time{}, "", 21})
	for name, f := range map[string]console.CaseFilter{"open": {}, "settled": {Settled: true}, "open of": {Author: "u1"}, "settled of": {Settled: true, Author: "u1"}} {
		stmt, args := casesPage("shop", f, feeds.Position{}, 21)
		explain(t, db, "cases, "+name, stmt, args)
	}
	at, id := from(feeds.Position{})
	explain(t, db, "a case", caseViews+" AND c.id = $2", []any{"shop", "cas_00000003"})
	explain(t, db, "a case's reports", caseReportsPage, []any{"shop", "cas_00000003", at, id, 21})
	explain(t, db, "a user's reports", reportsByPage, []any{"shop", "u1", at, id, 21})
	explain(t, db, "open cases", openCount, []any{"shop", console.CountedTo})
	explain(t, db, "takedowns", lastTakedowns, []any{"shop", 10})
	explain(t, db, "a user's counts", userCounts, []any{"shop", "u1", authorScope("u1"), console.CountedTo})
}

// explain runs stmt with a plan of each kind, and fails when it scans a
// table.
func explain(t *testing.T, db *cask.DB, name, stmt string, args []any) {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Pool().Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "PREPARE page AS "+stmt); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, stmt)
	}
	defer func() { _, _ = conn.ExecContext(ctx, "DEALLOCATE page; RESET plan_cache_mode") }()
	values := make([]string, len(args))
	for i, a := range args {
		values[i] = literal(a)
	}
	var took []string
	for _, mode := range []string{"force_custom_plan", "force_generic_plan"} {
		if _, err := conn.ExecContext(ctx, "SET plan_cache_mode = "+mode); err != nil {
			t.Fatal(err)
		}
		var plan string
		for range 2 { // the second finds the pages in memory
			if plan, err = lines(ctx, conn, "EXPLAIN (ANALYZE, BUFFERS) EXECUTE page("+strings.Join(values, ", ")+")"); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if scans.MatchString(plan) {
			t.Errorf("%s, %s:\n%s", name, mode, plan)
		}
		// The first line of buffers is that of the whole statement.
		read := 0
		for _, n := range buffers.FindStringSubmatch(plan)[1:] {
			i, _ := strconv.Atoi(n)
			read += i
		}
		if read > mostPages {
			t.Errorf("%s, %s, reads %d pages:\n%s", name, mode, read, plan)
		}
		took = append(took, fmt.Sprintf("%s ms after planning %s ms, %d pages",
			execution.FindStringSubmatch(plan)[1], planning.FindStringSubmatch(plan)[1], read))
		if os.Getenv("MURMUR_TEST_PLANS") != "" {
			t.Logf("%s, %s:\n%s", name, mode, plan)
		}
	}
	t.Logf("%-22s custom %s, generic %s", name, took[0], took[1])
}

func lines(ctx context.Context, conn *sql.Conn, stmt string) (string, error) {
	found, err := conn.QueryContext(ctx, stmt)
	if err != nil {
		return "", err
	}
	defer func() { _ = found.Close() }()
	var b strings.Builder
	for found.Next() {
		var line string
		if err := found.Scan(&line); err != nil {
			return "", err
		}
		b.WriteString(line + "\n")
	}
	return b.String(), found.Err()
}

func literal(v any) string {
	switch v := v.(type) {
	case time.Time:
		return "'" + v.Format(time.RFC3339Nano) + "'"
	case string:
		return "'" + v + "'"
	case []string:
		return "'{" + strings.Join(v, ",") + "}'"
	}
	return fmt.Sprint(v)
}
