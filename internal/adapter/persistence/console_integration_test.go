//go:build integration

package persistence_test

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/luminyra/cask/casktest"
	"github.com/luminyra/murmur/internal/adapter/persistence"
	"github.com/luminyra/murmur/internal/adapter/persistence/migrations"
	"github.com/luminyra/murmur/internal/application/console"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// A database of a murmur without a console gets what is known of its past:
// who took down what, and the counts of the last days.
func TestMigrateConsole(t *testing.T) {
	first, err := fs.ReadFile(migrations.FS, "0001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	db := casktest.Open(t, "MURMUR_TEST_DATABASE_URL", fstest.MapFS{"0001_init.sql": {Data: first}})
	for _, stmt := range []string{
		`INSERT INTO posts (app_id, id, author, by_backend, request_id, text, visibility, created_at, deleted_at)
			SELECT 'shop', 'p' || i, 'ann', false, 'r' || i, '', 1, now() - interval '1 day' * i * 10, CASE WHEN i < 3 THEN now() END FROM generate_series(1, 4) i`,
		`INSERT INTO comments (app_id, id, post_id, post_author, author, by_backend, request_id, text, created_at, deleted_at)
			VALUES ('shop', 'c1', 'p3', 'ann', 'bo', false, 'r', '', now() - interval '10 days', now())`,
		`INSERT INTO murmur_audit (id, stream, occurred_at, recorded_at, actor_kind, actor_id, action, resource_type, resource_id, outcome, reason) VALUES
			(gen_random_uuid(), 'shop', now(), now(), 'service', 'shop', 'post.delete', 'post', 'p1', 'success', 'spam'),
			(gen_random_uuid(), 'blog', now(), now(), 'service', 'blog', 'post.delete', 'post', 'p2', 'success', 'spam'),
			(gen_random_uuid(), 'shop', now(), now(), 'service', 'shop', 'comment.delete', 'comment', 'c1', 'success', 'rude')`,
	} {
		if _, err := db.Pool().ExecContext(t.Context(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Migrate(t.Context(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	c := persistence.New(db).Console()
	posts, err := c.Posts(t.Context(), app, []string{"p1", "p2", "p3"})
	if err != nil || len(posts) != 3 {
		t.Fatal(posts, err)
	}
	if a, b, k := posts[0].Deletion, posts[1].Deletion, posts[2].Deletion; a.State() != console.TakenDown || a.By != feed.ByBackend || a.Reason != "spam" || b.State() != console.Deleted || b.By != "" || k.State() != console.Live {
		t.Errorf("deletions: %+v, %+v, %+v", a, b, k)
	}
	if m, err := c.Comments(t.Context(), app, []string{"c1"}); err != nil || m[0].Deletion.Reason != "rude" {
		t.Errorf("comment: %+v, %v", m, err)
	}
	days, err := c.Days(t.Context(), app, time.Now().AddDate(0, 0, -40))
	var made, said int64
	for _, d := range days {
		made, said = made+d.Posts, said+d.Comments
	}
	// The fourth post is older than what is counted.
	if err != nil || made != 3 || said != 1 {
		t.Errorf("days: %+v, %v", days, err)
	}
}

// A page of something rare looks at so many rows and no more, and the pages
// after it find the rest.
func TestRarePages(t *testing.T) {
	db, _ := open(t)
	if _, err := db.Pool().ExecContext(t.Context(), `INSERT INTO posts (app_id, id, author, by_backend, request_id, text, visibility, audience_keys, created_at)
		SELECT 'shop', 'p' || lpad(i::text, 5, '0'), 'ann', false, 'r' || i, '', 2, CASE WHEN i IN (1, 2, 11000) THEN ARRAY[7::bigint] ELSE '{}' END, timestamptz '2026-01-01' + i * interval '1 second'
		FROM generate_series(1, 12000) i`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().ExecContext(t.Context(), `INSERT INTO comments (app_id, id, post_id, post_author, author, by_backend, request_id, text, created_at)
		SELECT 'shop', 'c' || substr(id, 2), id, 'ann', 'bo', false, id, '', created_at FROM posts`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool().ExecContext(t.Context(), "INSERT INTO audiences (app_id, name, key, revision) VALUES ('shop', 'rare', 7, 1)"); err != nil {
		t.Fatal(err)
	}
	s := &console.Service{Store: persistence.New(db).Console(), Apps: []console.App{{ID: app}}, Audit: noAudit{}}
	var got []string
	page, pages := feeds.Page{Size: 2}, 0
	for {
		l, err := s.Comments(t.Context(), console.Reader{}, app, console.Filter{Audience: "rare", State: console.Live}, page)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range l.Items {
			got = append(got, c.ID)
		}
		pages++
		if page.Token = l.Next; l.Next == "" {
			break
		}
	}
	if !slices.Equal(got, []string{"c11000", "c00002", "c00001"}) || pages != 3 {
		t.Errorf("%v in %d pages", got, pages)
	}
}

type noAudit struct{ console.Auditor }

// Settled cases go with their reports after retention.reports, and the open
// ones stay; of a race between a report and a deletion one comes first.
func TestReportsKept(t *testing.T) {
	db, s := open(t)
	now := time.Now()
	s.Now = func() time.Time { return now }
	s.Apps = map[string]feeds.App{app: {ReportKinds: []string{"spam"}}}
	count := func(what string) int {
		t.Helper()
		n, err := db.Get[int](t.Context(), "SELECT count(*) FROM "+what)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	post := func(i int) string {
		t.Helper()
		p, _, err := s.CreatePost(t.Context(), feeds.User{App: app, ID: "ann"}, fmt.Sprint(i), feed.Content{Text: "x", Visibility: feed.Everyone})
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	for i := range 4 {
		id := post(i)
		for j := range 5 {
			if _, err := s.Report(t.Context(), feeds.AddReport{App: app, ID: fmt.Sprint("u", j), PostID: id, Kind: "spam"}); err != nil {
				t.Fatal(err)
			}
		}
		if i > 0 {
			if err := s.TakeDownPost(t.Context(), app, id, "root", "spam"); err != nil {
				t.Fatal(err)
			}
		}
	}
	keep := feeds.Keep{Tombstones: time.Hour, Parts: time.Hour, Reports: 24 * time.Hour}
	now = now.Add(23 * time.Hour)
	if err := s.Sweep(t.Context(), 3, keep); err != nil || count("report_cases") != 4 || count("reports") != 20 {
		t.Errorf("before: %d cases, %d reports, %v", count("report_cases"), count("reports"), err)
	}
	now = now.Add(2 * time.Hour)
	if err := s.Sweep(t.Context(), 3, keep); err != nil || count("report_cases") != 1 || count("reports") != 5 {
		t.Errorf("after: %d cases, %d reports, %v", count("report_cases"), count("reports"), err)
	}
	now = now.AddDate(0, 0, 40)
	if err := s.Sweep(t.Context(), 3, keep); err != nil || count("daily_counts") != 0 || count("report_cases") != 1 {
		t.Errorf("days: %d, %v", count("daily_counts"), err)
	}

	for i := range 20 {
		id := post(100 + i)
		done := make(chan error, 2)
		go func() {
			_, err := s.Report(context.Background(), feeds.AddReport{App: app, ID: "bo", PostID: id, Kind: "spam"})
			if errors.Is(err, feed.ErrNotFound) {
				err = nil
			}
			done <- err
		}()
		go func() { done <- s.TakeDownPost(context.Background(), app, id, "root", "spam") }()
		if err := errors.Join(<-done, <-done); err != nil {
			t.Fatal(err)
		}
	}
	if n := count("report_cases WHERE settled_at IS NULL"); n != 1 {
		t.Errorf("%d open cases of what was taken down", n-1)
	}
}
