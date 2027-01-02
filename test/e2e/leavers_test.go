//go:build integration

package e2e

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/luminyra/murmur/internal/murmur"
	murmursdk "github.com/luminyra/murmur/sdk/go"
)

// wardOf answers as ward's HTTP side does: key is of app, and only here is
// still there.
func wardOf(t *testing.T, app, key, here string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /oauth2/revoke", func(w http.ResponseWriter, r *http.Request) {
		if r.PostFormValue("client_id") != app || r.PostFormValue("client_secret") != key {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
		}
	})
	mux.HandleFunc("GET /v1/{kind}/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") != here {
			w.WriteHeader(http.StatusNotFound)
			reason := map[string]string{"users": "USER_NOT_FOUND", "machines": "MACHINE_NOT_FOUND"}[r.PathValue("kind")]
			_, _ = fmt.Fprintf(w, `{"details":[{"reason":%q,"domain":"ward.luminyra.dev"}]}`, reason)
		}
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// atWard returns the path of the configuration in from, with ward's keys, and
// so ward, at url.
func atWard(t *testing.T, from, url string) string {
	t.Helper()
	raw, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	text := regexp.MustCompile(`(?m)^jwks_url = .*$`).ReplaceAllLiteralString(string(raw), `jwks_url = "`+url+`/.well-known/jwks.json"`)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func wardID(n int) string { return fmt.Sprintf("0193c3b0-0000-7000-8000-%012d", n) }

// ward deleted a user and a machine without murmur hearing of it, and an
// operator has murmur delete what they left.
func TestDeleteUsers(t *testing.T) {
	t.Parallel()
	here, gone, agent, silent := wardID(1), wardID(2), "machine_"+wardID(3), wardID(4)
	ward := wardOf(t, shop, "sk_1", here)
	e := startWith(t, settings{moved: "[ward.secret_keys]\nshop = \"sk_1\"\n"})
	post := e.post(here, murmursdk.Everyone("text"))
	e.post(gone, murmursdk.Everyone("text"))
	e.comment(gone, post, "")
	e.post(agent, murmursdk.Everyone("text"))
	e.post("old-name", murmursdk.Everyone("text"))
	e.members("team", 1, here, silent)
	if _, _, err := e.blog.PostAs(t.Context(), gone, "1", murmursdk.Everyone("text")); err != nil {
		t.Fatal(err)
	}
	config := atWard(t, e.config, ward.URL)
	run := func(args ...string) (string, error) {
		var out strings.Builder
		err := murmur.DeleteUsers(t.Context(), append(args, "-config", config), murmur.Options{
			Log: e.log, Lookup: func(string) (string, bool) { return "", false },
		}, &out)
		return out.String(), err
	}
	posts := func(app string) int {
		return e.count("SELECT count(*) FROM posts WHERE app_id = $1 AND deleted_at IS NULL", app)
	}

	out, err := run(shop)
	if err != nil || !strings.Contains(out, "would delete 1 post, 1 comment") || !strings.Contains(out, "would delete 1 membership") ||
		!strings.Contains(out, "Total: 3 to delete, 1 still at ward, 1 not IDs of ward's.") || posts(shop) != 4 {
		t.Fatalf("looking: %v, %d posts\n%s", err, posts(shop), out)
	}
	if out, err = run(shop, gone, "-yes"); err != nil || !strings.Contains(out, "Total: 1 deleted") {
		t.Fatalf("one: %v\n%s", err, out)
	}
	// Who was handled is not listed again, whatever is left of them yet.
	if out, err = run(shop, "-yes"); err != nil || strings.Contains(out, gone) || !strings.Contains(out, "Total: 2 deleted, 1 still at ward") {
		t.Fatalf("the rest: %v\n%s", err, out)
	}
	e.eventually("what they left to go", func() bool {
		return posts(shop) == 2 && e.count("SELECT count(*) FROM comments WHERE deleted_at IS NULL") == 0 && e.count("SELECT count(*) FROM memberships WHERE user_id = $1", silent) == 0
	})
	if posts("blog") != 1 {
		t.Error("another app's post went")
	}
	for _, args := range [][]string{{"blog"}, {"nobodys"}, {}} {
		if out, err := run(args...); err == nil {
			t.Errorf("%v: accepted\n%s", args, out)
		}
	}
}
