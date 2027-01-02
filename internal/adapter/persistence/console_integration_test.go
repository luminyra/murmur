//go:build integration

package persistence_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/luminyra/murmur/internal/adapter/persistence"
	"github.com/luminyra/murmur/internal/application/console"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// A page of something rare looks at so many rows and no more, and the pages
// after it find the rest.
func TestRarePages(t *testing.T) {
	t.Parallel()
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
	s := &console.Service{Store: persistence.New(db).Console(), Apps: served{app: {}}, Audit: noAudit{}}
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
	t.Parallel()
	db, s := open(t)
	now := time.Now()
	s.Now = func() time.Time { return now }
	s.Apps = served{app: {ReportKinds: []string{"spam"}}}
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
