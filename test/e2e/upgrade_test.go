//go:build integration

package e2e

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/luminyra/cask"
	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/murmur/internal/adapter/persistence/migrations"
	murmursdk "github.com/luminyra/murmur/sdk/go"
)

// The upgrade runs on the released migration in testdata, before the same
// import and server start as a fresh installation.
func TestUpgradeV010(t *testing.T) {
	t.Parallel()
	words := filepath.Join(t.TempDir(), "words.txt")
	if err := os.WriteFile(words, []byte("badword\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := startWith(t, settings{
		app:          fmt.Sprintf(`filter = { mode = "reject", words = [%q] }`, words),
		beforeImport: upgradeV010,
	})

	// Imports restore the old rules and keys without publishing old reactions.
	p := must[*murmurv1.Post](t)(e.shop.Post(t.Context(), "pst_live"))
	if p.GetContent().GetText() != "old post" || p.GetCommentCount() != 1 || len(p.GetReactions()) != 2 || p.GetReactions()[0].GetCount() != 0 {
		t.Fatalf("backend read after import: %v", p)
	}
	_, err := e.CreatePost(e.as("ann"), &murmurv1.CreatePostRequest{RequestId: "new", Content: murmursdk.Everyone("badword")})
	e.expect("imported filter", err, "MURMUR_CONTENT_REJECTED")
	_, err = e.CreatePost(e.as("ann"), &murmurv1.CreatePostRequest{RequestId: "removed", Content: murmursdk.Everyone("retry")})
	e.expect("deleted post", err, notFound)
	_, err = e.AddComment(e.as("bo"), &murmurv1.AddCommentRequest{PostId: "pst_live", RequestId: "removed", Text: "retry"})
	e.expect("deleted comment", err, notFound)

	likes := func() []string {
		t.Helper()
		r, err := e.ListReactions(e.as("ann"), &murmurv1.ListReactionsRequest{PostId: "pst_live", Reaction: "like"})
		if err != nil {
			t.Fatal(err)
		}
		return r.GetUserIds()
	}
	bo := e.as("bo")
	mine := must[*murmurv1.Post](t)(e.GetPost(bo, &murmurv1.GetPostRequest{Id: "pst_live"}))
	if len(mine.GetReactions()) != 2 || !mine.GetReactions()[0].GetMine() || !mine.GetReactions()[1].GetMine() {
		t.Fatalf("owner lost a reaction: %v", mine)
	}
	like := &murmurv1.AddReactionRequest{PostId: "pst_live", Reaction: "like"}
	if r, err := e.AddReaction(bo, like); err != nil || r.GetCount() != 0 || len(likes()) != 0 {
		t.Fatalf("retry exposed an old reaction: %v, %v", r, err)
	}
	if r, err := e.RemoveReaction(bo, &murmurv1.RemoveReactionRequest{PostId: "pst_live", Reaction: "like"}); err != nil || r.GetCount() != 0 {
		t.Fatalf("remove a private reaction: %v, %v", r, err)
	}
	if r, err := e.AddReaction(bo, like); err != nil || r.GetCount() != 1 || !slices.Equal(likes(), []string{"bo"}) {
		t.Fatalf("new public reaction: %v, %v", r, err)
	}
	e.comment("ann", "pst_live", "cmt_live")
	_, err = e.DeleteComment(bo, &murmurv1.DeleteCommentRequest{PostId: "pst_live", Id: "cmt_live"})
	e.expect("delete an old comment", err, "")
	if p, err := e.shop.Post(t.Context(), "pst_live"); err != nil || p.GetCommentCount() != 1 {
		t.Fatalf("comment counter: %v, %v", p, err)
	}
}

// upgradeV010 checks both rollback and the exact migration that a new
// binary verifies. A failed script leaves its connection in an aborted
// transaction until rollback.
func upgradeV010(e *env) {
	t := e.t
	db := must[*cask.DB](t)(cask.New(e.db, cask.Config{Dialect: cask.Postgres}))
	old := os.DirFS("testdata/v0.1.0")
	if err := db.Migrate(t.Context(), old); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(t.Context(), migrations.FS); !errors.Is(err, cask.ErrChecksum) {
		t.Fatalf("current migration on v0.1.0: %v", err)
	}
	script := must[[]byte](t)(os.ReadFile("../../scripts/upgrade-v0.1.0.sql"))
	conn := must[*sql.Conn](t)(e.db.Conn(t.Context()))
	defer func() { _ = conn.Close() }()
	exec := func(query string) {
		t.Helper()
		if _, err := conn.ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	reject := func(message string) {
		t.Helper()
		if _, err := conn.ExecContext(t.Context(), string(script)); err == nil || !strings.Contains(err.Error(), message) {
			t.Fatalf("expected %q, got %v", message, err)
		}
		exec("ROLLBACK")
	}
	exec(legacyFeed)
	exec("SET TIME ZONE 'Asia/Singapore'")
	defer exec("RESET TIME ZONE")
	exec("UPDATE cask_migrations SET checksum = reverse(checksum)")
	reject("expected the completed murmur v0.1.0 schema")
	exec("UPDATE cask_migrations SET checksum = reverse(checksum)")

	// A conflict at the last index must undo even the counter changes.
	exec("CREATE INDEX murmur_audit_takedowns ON murmur_audit (action)")
	reject("murmur_audit_takedowns")
	exec("DROP INDEX murmur_audit_takedowns")
	check := func(want int, query string) {
		t.Helper()
		if got := e.count(query); got != want {
			t.Errorf("%s: got %d, want %d", query, got, want)
		}
	}
	check(3, "SELECT count(*) FROM reaction_counts")
	if err := db.Migrate(t.Context(), old); err != nil {
		t.Fatalf("failed upgrade changed the old baseline: %v", err)
	}
	// A preexisting temporary table must not shadow a service table.
	exec("CREATE TEMP TABLE reaction_counts (id int)")
	exec(string(script))
	exec("DROP TABLE pg_temp.reaction_counts")
	reject("expected the completed murmur v0.1.0 schema")
	if err := db.Migrate(t.Context(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	check(3, "SELECT count(*) FROM reactions WHERE private AND active")
	check(1, "SELECT count(*) FROM reactions WHERE private AND NOT active")
	check(0, "SELECT count(*) FROM reaction_counts")
	check(1, "SELECT count(*) FROM daily_counts WHERE app_id='shop' AND day='2026-01-01' AND posts=2 AND comments=0")
	check(1, "SELECT count(*) FROM daily_counts WHERE app_id='shop' AND day='2026-01-02' AND posts=0 AND comments=2")
	check(1, "SELECT count(*) FROM daily_counts WHERE app_id='blog' AND day='2026-01-01' AND posts=1 AND comments=0")
	check(1, "SELECT count(*) FROM posts WHERE app_id='shop' AND deleted_at IS NOT NULL AND taken_down AND deleted_by='backend' AND delete_reason='spam'")
	check(1, "SELECT count(*) FROM posts WHERE app_id='blog' AND deleted_at IS NOT NULL AND NOT taken_down AND deleted_by=''")
	check(1, "SELECT count(*) FROM comments WHERE deleted_at IS NOT NULL AND taken_down AND deleted_by='backend' AND delete_reason='abuse'")
	check(2, "SELECT count(*) FROM murmur_audit")
}

const legacyFeed = `
INSERT INTO posts (app_id, id, author, by_backend, request_id, text, visibility, comment_count, created_at, deleted_at) VALUES
    ('shop', 'pst_live', 'ann', false, 'first', 'old post', 1, 1, '2026-01-01 23:30Z', NULL),
    ('shop', 'pst_removed', 'ann', false, 'removed', '', 1, 0, '2026-01-01 23:31Z', now()),
    ('blog', 'pst_removed', 'ann', false, 'removed', '', 1, 0, '2026-01-01 23:31Z', now());
INSERT INTO listings (app_id, scope, tag, created_at, post_id, author, visibility)
    SELECT app_id, scope, '', created_at, id, author, visibility FROM posts, unnest(ARRAY['*','u:ann']) scope WHERE deleted_at IS NULL;
INSERT INTO comments (app_id, id, post_id, post_author, author, by_backend, request_id, text, created_at, deleted_at) VALUES
    ('shop', 'cmt_live', 'pst_live', 'ann', 'bo', false, 'first', 'old comment', '2026-01-02 01:00Z', NULL),
    ('shop', 'cmt_removed', 'pst_live', 'ann', 'bo', false, 'removed', '', '2026-01-02 01:01Z', now());
INSERT INTO murmur_audit (id, stream, occurred_at, recorded_at, actor_kind, actor_id, action, resource_type, resource_id, outcome, reason) VALUES
    (gen_random_uuid(), 'shop', now(), now(), 'service', 'shop', 'post.delete', 'post', 'pst_removed', 'success', 'spam'),
    (gen_random_uuid(), 'shop', now(), now(), 'service', 'shop', 'comment.delete', 'comment', 'cmt_removed', 'success', 'abuse');
INSERT INTO reactions (app_id, post_id, reaction, user_id, active, created_at, post_created_at)
    SELECT app_id, id, kind, who, active, now(), created_at FROM posts,
    (VALUES ('like','bo',true), ('like','cy',false), ('keep','bo',true), ('retired','cy',true)) r(kind,who,active)
    WHERE id = 'pst_live';
INSERT INTO reaction_counts (app_id, post_id, reaction, count)
    SELECT app_id, post_id, reaction, count(*) FROM reactions WHERE active GROUP BY 1,2,3;
`
