//go:build integration

package e2e

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/luminyra/hail"
	adminv1 "github.com/luminyra/murmur/api/gen/go/murmur/admin/v1"
	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/murmur/internal/murmur"
	murmursdk "github.com/luminyra/murmur/sdk/go"
	"github.com/luminyra/seal/safe"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	invalid = "MURMUR_INVALID_ARGUMENT"
	changed = "MURMUR_SETTINGS_CHANGED"
	stopped = "MURMUR_APP_UNUSABLE"
)

// posts is an endpoint that keeps what is posted to it.
type posts struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []string
}

func startPosts(t *testing.T) *posts {
	p := &posts{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.bodies = append(p.bodies, string(b))
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *posts) has(text string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.ContainsFunc(p.bodies, func(b string) bool { return strings.Contains(b, text) })
}

// sql changes the database by hand, as murmur never does, and has every replica
// read the settings again.
func (d *desk) sql(stmt string, args ...any) {
	d.t.Helper()
	for _, x := range []struct {
		stmt string
		args []any
	}{{stmt, args}, {"UPDATE settings_revision SET revision = revision + 1", nil}} {
		if _, err := d.db.ExecContext(d.t.Context(), x.stmt, x.args...); err != nil {
			d.t.Fatal(err)
		}
	}
}

func (d *desk) app(id string) *adminv1.AppSettings {
	d.t.Helper()
	return must[*adminv1.AppSettings](d.t)(d.GetApp(d.viewer, &adminv1.GetAppRequest{AppId: id}))
}

// update saves the settings of an app as they are, but for what change does.
func (d *desk) update(id string, change func(*adminv1.UpdateAppRequest)) (*adminv1.AppSettings, error) {
	d.t.Helper()
	now := d.app(id)
	r := &adminv1.UpdateAppRequest{AppId: id, Revision: now.GetRevision(), Enabled: now.GetApp().GetEnabled(), Rules: now.GetRules()}
	change(r)
	return d.UpdateApp(d.setter, r)
}

// An app of ward is added, called at once and on another replica, changed, turned
// off and deleted, and no answer but one has its key.
func TestAppSettings(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{})
	for id, want := range map[string]string{"": invalid, "a/b": invalid, "nobody": invalid, consoleApp: invalid, shop: "MURMUR_APP_EXISTS"} {
		_, err := d.CreateApp(d.setter, &adminv1.CreateAppRequest{AppId: id})
		d.expect("add "+id, err, want)
	}
	d.atWard.stop(true)
	_, err := d.CreateApp(d.setter, &adminv1.CreateAppRequest{AppId: "news"})
	d.expect("add while ward is down", err, "MURMUR_WARD_UNAVAILABLE")
	d.atWard.stop(false)
	news := must[*adminv1.AppSettings](t)(d.CreateApp(d.setter, &adminv1.CreateAppRequest{AppId: "news"}))
	if a := news.GetApp(); a.GetName() != "News" || a.GetIconUrl() != "https://ward.test/news/128.png" || !a.GetEnabled() || news.GetRules().GetLimits().GetPosts().GetMax() != 30 {
		t.Errorf("added: %v", news)
	}

	_, err = d.CreateAppKey(d.setter, &adminv1.CreateAppKeyRequest{AppId: "news", Name: " "})
	d.expect("a key without a name", err, invalid)
	key := must[*adminv1.CreateAppKeyResponse](t)(d.CreateAppKey(d.setter, &adminv1.CreateAppKeyRequest{AppId: "news", Name: "backend"}))
	if !strings.HasPrefix(key.GetSecret(), "murmur_sk_") || key.GetKey().GetHint() != "••••"+key.GetSecret()[len(key.GetSecret())-4:] || key.GetKey().GetCreatedBy() != "sam" {
		t.Errorf("a new key: %v", key.GetKey())
	}
	if n := d.count("SELECT count(*) FROM app_keys k, murmur_audit a WHERE strpos(k::text || a::text, $1) > 0", key.GetSecret()); n != 0 {
		t.Error("the key is in the database")
	}
	keys := must[*adminv1.ListAppKeysResponse](t)(d.ListAppKeys(d.viewer, &adminv1.ListAppKeysRequest{AppId: "news"}))
	if len(keys.GetKeys()) != 1 || strings.Contains(keys.String(), key.GetSecret()) {
		t.Errorf("keys: %v", keys)
	}
	post := func(c *murmursdk.Client, id string) string {
		_, _, err := c.PostAs(t.Context(), "ann", id, murmursdk.Everyone("text"))
		return reason(err)
	}
	backend := d.backend(key.GetSecret())
	if got := post(backend, "1"); got != "" {
		t.Errorf("with a new key: %s", got)
	}
	if _, err := d.env.ListPosts(d.in("news", "bo"), &murmurv1.ListPostsRequest{}); err != nil {
		t.Errorf("a user of the new app: %v", err)
	}

	// Another replica follows.
	first := d.addrs
	d.addrs = d.run()
	second := d.backend(key.GetSecret())
	d.addrs = first
	if got := post(second, "2"); got != "" {
		t.Errorf("on another replica: %s", got)
	}
	must[*adminv1.RevokeAppKeyResponse](t)(d.RevokeAppKey(d.setter, &adminv1.RevokeAppKeyRequest{AppId: "news", KeyId: key.GetKey().GetKeyId()}))
	_, err = d.RevokeAppKey(d.setter, &adminv1.RevokeAppKeyRequest{AppId: "news", KeyId: key.GetKey().GetKeyId()})
	d.expect("revoke again", err, notFound)
	if got := post(backend, "3"); got != "MURMUR_UNAUTHENTICATED" {
		t.Errorf("a revoked key: %s", got)
	}
	d.eventually("the revoked key to be refused by the other replica", func() bool { return post(second, "4") == "MURMUR_UNAUTHENTICATED" })

	// Its rules. Who read them before another's change starts again.
	rules := &adminv1.AppRules{
		Machines: true, UserSubscriptions: true, AttachmentPrefix: "{author}/", ReportsEnabled: true, ReportKinds: []string{"spam"},
		Reactions: []*adminv1.ReactionKind{{Name: "like"}, {Name: "save", Private: true}}, Limits: &adminv1.Limits{Posts: &adminv1.Rate{Max: 1, WindowSeconds: 3600}},
	}
	request := &adminv1.UpdateAppRequest{AppId: "news", Revision: news.GetRevision(), Enabled: true, Rules: rules}
	saved := must[*adminv1.AppSettings](t)(d.UpdateApp(d.setter, request))
	if got := saved.GetRules(); !got.GetMachines() || got.GetLimits().GetPosts().GetMax() != 1 || got.GetLimits().GetComments().GetMax() != 60 || saved.GetRevision() <= news.GetRevision() {
		t.Errorf("saved: %v", saved)
	}
	_, err = d.UpdateApp(d.setter, request)
	d.expect("an earlier revision", err, changed)
	if again := must[*adminv1.AppSettings](t)(d.update("news", func(*adminv1.UpdateAppRequest) {})); again.GetRevision() != saved.GetRevision() {
		t.Error("saving the same made a change")
	}
	if b, most := saved.GetRules().GetBounds(), saved.GetHighest(); b.GetPostText() != 10_000 || b.GetAttachments() != 20 || b.Subscriptions != nil ||
		most.GetCommentText() != 2_000 || most.GetTags() != 10 || most.GetSubscriptions() != 2_000 {
		t.Errorf("bounds that were left out: %v, at most %v", b, most)
	}
	lower := must[*adminv1.AppSettings](t)(d.update("news", func(r *adminv1.UpdateAppRequest) {
		r.Rules.Bounds = &adminv1.Bounds{PostText: new(int32(5)), Attachments: new(int32(0)), Subscriptions: new(int32(3))}
	}))
	if b := lower.GetRules().GetBounds(); b.GetPostText() != 5 || b.Attachments == nil || b.GetAttachments() != 0 || b.GetTags() != 10 || b.GetSubscriptions() != 3 {
		t.Errorf("lower bounds: %v", b)
	}
	user := d.in("news", "bo")
	for i, want := range []string{"", "MURMUR_RATE_LIMITED"} {
		_, err := d.CreatePost(user, &murmurv1.CreatePostRequest{RequestId: fmt.Sprint(i), Content: murmursdk.Everyone("x")})
		d.expect("post under the new limit", err, want)
	}
	for name, change := range map[string]func(*adminv1.AppRules){
		"a prefix": func(r *adminv1.AppRules) { r.AttachmentPrefix = "{user}/" }, "a reaction": func(r *adminv1.AppRules) { r.Reactions[0].Name = "Like" },
		"a reaction twice": func(r *adminv1.AppRules) { r.Reactions[1].Name = "like" }, "no kinds": func(r *adminv1.AppRules) { r.ReportKinds = nil },
		"a kind twice": func(r *adminv1.AppRules) { r.ReportKinds = []string{"a", "a"} }, "a kind": func(r *adminv1.AppRules) { r.ReportKinds = []string{"A b"} },
		"a limit":           func(r *adminv1.AppRules) { r.Limits.Reports = &adminv1.Rate{Max: -1} },
		"a window":          func(r *adminv1.AppRules) { r.Limits.Posts = &adminv1.Rate{Max: 1} },
		"a long window":     func(r *adminv1.AppRules) { r.Limits.Posts = &adminv1.Rate{Max: 1, WindowSeconds: 1 << 60} },
		"a bound":           func(r *adminv1.AppRules) { r.Bounds.PostText = new(int32(10_001)) },
		"no text":           func(r *adminv1.AppRules) { r.Bounds.CommentText = new(int32(0)) },
		"subscriptions":     func(r *adminv1.AppRules) { r.Bounds.Subscriptions = new(int32(2_001)) },
		"many reactions":    func(r *adminv1.AppRules) { r.Reactions = slices.Repeat(r.Reactions, 6) },
		"many report kinds": func(r *adminv1.AppRules) { r.ReportKinds = slices.Repeat(r.ReportKinds, 31) },
	} {
		_, err := d.update("news", func(r *adminv1.UpdateAppRequest) { change(r.Rules) })
		d.expect(name, err, invalid)
	}

	// The key at ward must be of the app.
	for _, bad := range []string{"nope", "sk_shop"} {
		_, err = d.SetWardKey(d.setter, &adminv1.SetWardKeyRequest{AppId: "news", Key: bad})
		d.expect("the ward key "+bad, err, invalid)
	}
	if a := must[*adminv1.AppSettings](t)(d.SetWardKey(d.setter, &adminv1.SetWardKeyRequest{AppId: "news", Key: "sk_news"})); a.GetWardKeyHint() != "••••" || a.GetWardKeyProblem() != "" {
		t.Errorf("the ward key: %v", a)
	}

	// Turned off, nobody of it gets in, and what there is of it can be read.
	must[*adminv1.AppSettings](t)(d.update(shop, func(r *adminv1.UpdateAppRequest) { r.Enabled = false }))
	if got := post(d.shop, "9"); got != "MURMUR_UNKNOWN_APP" {
		t.Errorf("the backend of an app that is off: %s", got)
	}
	_, err = d.env.ListPosts(d.as("ann"), &murmurv1.ListPostsRequest{})
	d.expect("a user of an app that is off", err, "MURMUR_UNKNOWN_APP")
	if code := status.Code(err); code != codes.PermissionDenied {
		t.Errorf("a user of an app that is off: %v", code)
	}
	must[*adminv1.ListPostsResponse](t)(d.ListPosts(d.viewer, &adminv1.ListPostsRequest{AppId: shop}))
	must[*adminv1.AppSettings](t)(d.update(shop, func(r *adminv1.UpdateAppRequest) { r.Enabled = true }))
	if got := post(d.shop, "9"); got != "" {
		t.Errorf("turned on again: %s", got)
	}

	// One that was used stays. Another goes, and comes back at a later revision.
	_, err = d.DeleteApp(d.setter, &adminv1.DeleteAppRequest{AppId: "news"})
	d.expect("delete an app that was used", err, "MURMUR_APP_IN_USE")
	before := d.app(blog)
	must[*adminv1.DeleteAppResponse](t)(d.DeleteApp(d.setter, &adminv1.DeleteAppRequest{AppId: blog}))
	_, err = d.GetApp(d.viewer, &adminv1.GetAppRequest{AppId: blog})
	d.expect("a deleted app", err, notFound)
	if after := must[*adminv1.AppSettings](t)(d.CreateApp(d.setter, &adminv1.CreateAppRequest{AppId: blog})); after.GetRevision() <= before.GetRevision() {
		t.Error("an app that was added again goes back in revisions")
	}
	_, err = d.UpdateApp(d.setter, &adminv1.UpdateAppRequest{AppId: blog, Revision: before.GetRevision(), Rules: before.GetRules()})
	d.expect("a page from before it was deleted", err, changed)

	// The log has who, what and the names of what was changed, and no value.
	var attrs string
	if err := d.db.QueryRowContext(t.Context(), "SELECT attrs::text FROM murmur_audit WHERE action = 'app.update' AND actor_id = 'sam' ORDER BY occurred_at LIMIT 1").Scan(&attrs); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(attrs, "attachment_prefix") || strings.Contains(attrs, "{author}") {
		t.Errorf("audit: %s", attrs)
	}
	if n := d.count("SELECT count(*) FROM murmur_audit WHERE strpos(attrs::text, 'sk_') > 0"); n != 0 {
		t.Error("the audit log has a key")
	}
}

// A reaction that was set while its kind was private stays known to its user
// alone when the kind becomes public, until they set it anew.
func TestPrivateReactionMadePublic(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{})
	post := d.post("ann", murmursdk.Everyone("text"))
	kind := func(private bool) {
		t.Helper()
		must[*adminv1.AppSettings](t)(d.update(shop, func(r *adminv1.UpdateAppRequest) {
			for _, x := range r.Rules.Reactions {
				if x.Name == "keep" {
					x.Private = private
				}
			}
		}))
	}
	set := func(who string) int64 {
		t.Helper()
		return must[*murmurv1.ReactionSummary](t)(d.AddReaction(d.as(who), &murmurv1.AddReactionRequest{PostId: post, Reaction: "keep"})).GetCount()
	}
	takeBack := func(who string) int64 {
		t.Helper()
		return must[*murmurv1.ReactionSummary](t)(d.RemoveReaction(d.as(who), &murmurv1.RemoveReactionRequest{PostId: post, Reaction: "keep"})).GetCount()
	}
	// seen checks who is listed, for a user and for the backend, the count, and
	// whether bo sees theirs.
	seen := func(what string, want ...string) {
		t.Helper()
		who := must[*murmurv1.ListReactionsResponse](t)(d.env.ListReactions(d.as("ann"), &murmurv1.ListReactionsRequest{PostId: post, Reaction: "keep"})).GetUserIds()
		slices.Sort(who)
		if !slices.Equal(who, want) {
			t.Errorf("%s: %v, want %v", what, who, want)
		}
		for _, r := range must[*murmurv1.Post](t)(d.env.GetPost(d.as("bo"), &murmurv1.GetPostRequest{Id: post})).GetReactions() {
			if r.GetReaction() == "keep" && (r.GetCount() != int64(len(want)) || !r.GetMine()) {
				t.Errorf("%s: bo sees %v, want %d", what, r, len(want))
			}
		}
		for _, r := range must[*adminv1.Post](t)(d.GetPost(d.viewer, &adminv1.GetPostRequest{AppId: shop, Id: post})).GetReactions() {
			if r.GetReaction() == "keep" && r.GetCount() != int64(len(want)) {
				t.Errorf("%s: an operator sees %v, want %d", what, r, len(want))
			}
		}
	}
	set("bo")
	set("cy")
	set("di")
	takeBack("di")
	kind(false)
	seen("made public")
	if n := set("bo"); n != 0 {
		t.Errorf("setting what is set again made it public: %d", n)
	}
	if n := set("ed"); n != 1 {
		t.Errorf("one that is set now: %d", n)
	}
	seen("set since", "ed")
	if n := set("di"); n != 2 { // di took theirs back before.
		t.Errorf("one that is set anew: %d", n)
	}
	if n := takeBack("cy"); n != 2 {
		t.Errorf("a private one that is taken back: %d", n)
	}
	if n := set("cy"); n != 3 {
		t.Errorf("and set anew: %d", n)
	}
	seen("set anew", "cy", "di", "ed")
	d.eventually("the events of what is public", func() bool {
		told := 0
		for _, x := range d.hook.all() {
			if x.typ == "reaction.added" && strings.Contains(x.body, post) {
				told++
				if strings.Contains(x.body, `"bo"`) {
					t.Error("an event tells of bo")
				}
			}
		}
		return told == 3
	})
	// What was set while it was public is hidden with the kind, and back with it.
	kind(true)
	_, err := d.ListReactions(d.as("ann"), &murmurv1.ListReactionsRequest{PostId: post, Reaction: "keep"})
	d.expect("a private kind", err, "MURMUR_PRIVATE_REACTION")
	kind(false)
	seen("public again", "cy", "di", "ed")
}

// The webhook of an app moves, is turned off and deleted while murmur runs, and
// its secrets are never shown.
func TestWebhookSettings(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{})
	hook := func() *adminv1.WebhookSettings {
		t.Helper()
		return must[*adminv1.WebhookSettings](t)(d.GetWebhook(d.viewer, &adminv1.GetWebhookRequest{AppId: shop}))
	}
	was := hook()
	if !was.GetEnabled() || was.GetSettings()["events"] != "post.*, comment.*, reaction.added, report.*, appeal.*" || !strings.HasPrefix(was.GetSecretHints()["url"], "http://127.0.0.1:") || len(was.GetSecretHints()) != 2 {
		t.Errorf("imported: %v", was)
	}
	there, secret := startPosts(t), hail.NewSecret().Encode()
	save := func(change *adminv1.SaveWebhookRequest) (*adminv1.WebhookSettings, error) {
		change.AppId = shop
		if change.Revision == 0 {
			change.Revision = hook().GetRevision()
		}
		return d.SaveWebhook(d.setter, change)
	}
	for name, c := range map[string]struct {
		change *adminv1.SaveWebhookRequest
		want   string
	}{
		"an internal address":  {&adminv1.SaveWebhookRequest{Secrets: map[string]string{"url": "http://169.254.169.254/latest", "secret": secret}}, "MURMUR_INTERNAL_ADDRESS"},
		"an IPv6 one":          {&adminv1.SaveWebhookRequest{Secrets: map[string]string{"url": "http://[fd00::1]/", "secret": secret}}, "MURMUR_INTERNAL_ADDRESS"},
		"an odd one":           {&adminv1.SaveWebhookRequest{Secrets: map[string]string{"url": "http://10.1/", "secret": secret}}, "MURMUR_INTERNAL_ADDRESS"},
		"no address":           {&adminv1.SaveWebhookRequest{Secrets: map[string]string{"url": "shop", "secret": secret}}, invalid},
		"no secret":            {&adminv1.SaveWebhookRequest{Secrets: map[string]string{"url": there.URL}}, invalid},
		"a short secret":       {&adminv1.SaveWebhookRequest{Secrets: map[string]string{"url": there.URL, "secret": "whsec_eA=="}}, invalid},
		"an unknown event":     {&adminv1.SaveWebhookRequest{Settings: map[string]string{"events": "user.created"}, KeepSecrets: []string{"url", "secret"}}, invalid},
		"an unknown setting":   {&adminv1.SaveWebhookRequest{Settings: map[string]string{"x": "y"}, KeepSecrets: []string{"url", "secret"}}, invalid},
		"a secret in the open": {&adminv1.SaveWebhookRequest{Settings: map[string]string{"url": there.URL}, KeepSecrets: []string{"secret"}}, invalid},
		"too much":             {&adminv1.SaveWebhookRequest{Settings: map[string]string{"events": strings.Repeat("post.*,", 4000)}, KeepSecrets: []string{"url", "secret"}}, invalid},
	} {
		_, err := save(c.change)
		d.expect(name, err, c.want)
		if err != nil && strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the error has the secret", name)
		}
	}

	moved := must[*adminv1.WebhookSettings](t)(save(&adminv1.SaveWebhookRequest{Enabled: true, Secrets: map[string]string{"url": there.URL + "/a-path-of-ours-k3y9", "secret": secret}, Settings: map[string]string{"events": "post.created"}}))
	if moved.GetSecretHints()["secret"] != "••••"+secret[len(secret)-4:] || strings.Contains(moved.String(), "a-path") {
		t.Errorf("saved: %v", moved)
	}
	_, err := save(&adminv1.SaveWebhookRequest{Revision: was.GetRevision(), Enabled: true, KeepSecrets: []string{"url", "secret"}})
	d.expect("an earlier revision", err, changed)
	id := d.post("ann", murmursdk.Everyone("x"))
	d.eventually("the new endpoint", func() bool { return there.has(id) })

	// Turned off, what happens is not sent, nor after it is turned on again.
	must[*adminv1.WebhookSettings](t)(save(&adminv1.SaveWebhookRequest{KeepSecrets: []string{"url", "secret"}}))
	unsent := d.post("ann", murmursdk.Everyone("x"))
	on := must[*adminv1.WebhookSettings](t)(save(&adminv1.SaveWebhookRequest{Enabled: true, KeepSecrets: []string{"url", "secret"}}))
	id = d.post("ann", murmursdk.Everyone("x"))
	d.eventually("the endpoint that is on again", func() bool { return there.has(id) })
	if there.has(unsent) {
		t.Error("an event of when it was off was sent")
	}

	must[*adminv1.DeleteWebhookResponse](t)(d.DeleteWebhook(d.setter, &adminv1.DeleteWebhookRequest{AppId: shop}))
	_, err = d.DeleteWebhook(d.setter, &adminv1.DeleteWebhookRequest{AppId: shop})
	d.expect("delete it again", err, notFound)
	if w := hook(); w.GetRevision() != 0 || len(w.GetSecretHints()) != 0 {
		t.Errorf("deleted: %v", w)
	}
	again := must[*adminv1.WebhookSettings](t)(d.SaveWebhook(d.setter, &adminv1.SaveWebhookRequest{AppId: shop, Secrets: map[string]string{"url": there.URL, "secret": secret}}))
	if again.GetRevision() <= on.GetRevision() {
		t.Error("a webhook that was set up again goes back in revisions")
	}
}

// Word lists are checked when they are saved.
func TestWordListSettings(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{})
	const off, reject = adminv1.WordListMode_WORD_LIST_MODE_OFF, adminv1.WordListMode_WORD_LIST_MODE_REJECT
	now := must[*adminv1.WordList](t)(d.GetWordList(d.viewer, &adminv1.GetWordListRequest{AppId: shop}))
	if now.GetRevision() != 0 || now.GetMode() != off {
		t.Errorf("none: %v", now)
	}
	for name, r := range map[string]*adminv1.SaveWordListRequest{
		"no mode": {Words: "x"}, "no words": {Mode: reject, Words: "# nothing\n"}, "a section": {Mode: reject, Words: "word\n[ads\n"},
		"a NUL": {Mode: reject, Words: "a\x00b"}, "too long": {Mode: reject, Words: strings.Repeat("words\n", 200_000)},
	} {
		r.AppId = shop
		_, err := d.SaveWordList(d.setter, r)
		d.expect(name, err, invalid)
	}
	saved := must[*adminv1.WordList](t)(d.SaveWordList(d.setter, &adminv1.SaveWordListRequest{AppId: shop, Mode: reject, Words: "badword\n"}))
	_, err := d.CreatePost(d.as("ann"), &murmurv1.CreatePostRequest{RequestId: "1", Content: murmursdk.Everyone("a badword")})
	d.expect("a listed word", err, "MURMUR_CONTENT_REJECTED")
	_, err = d.SaveWordList(d.setter, &adminv1.SaveWordListRequest{AppId: shop, Mode: off})
	d.expect("an earlier revision", err, changed)
	must[*adminv1.WordList](t)(d.SaveWordList(d.setter, &adminv1.SaveWordListRequest{AppId: shop, Revision: saved.GetRevision(), Mode: off, Words: "badword\n"}))
	d.post("ann", murmursdk.Everyone("a badword"))
}

func TestRetryAfterWordListChange(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{})
	publish := func(id string) (*murmurv1.CreatePostResponse, error) {
		return d.CreatePost(d.as("ann"), &murmurv1.CreatePostRequest{RequestId: id, Content: murmursdk.Everyone("a badword")})
	}
	post := must[*murmurv1.CreatePostResponse](t)(publish("first")).GetPost().GetId()
	comment := func(id string) (*murmurv1.AddCommentResponse, error) {
		return d.AddComment(d.as("bo"), &murmurv1.AddCommentRequest{PostId: post, RequestId: id, Text: "another badword"})
	}
	id := must[*murmurv1.AddCommentResponse](t)(comment("first")).GetComment().GetId()
	must[*adminv1.WordList](t)(d.SaveWordList(d.setter, &adminv1.SaveWordListRequest{AppId: shop, Mode: adminv1.WordListMode_WORD_LIST_MODE_REJECT, Words: "badword"}))

	_, err := publish("new")
	d.expect("a new post", err, "MURMUR_CONTENT_REJECTED")
	_, err = comment("new")
	d.expect("a new comment", err, "MURMUR_CONTENT_REJECTED")
	if p, err := publish("first"); err != nil || !p.GetDuplicate() || p.GetPost().GetId() != post {
		t.Errorf("the original post: %v, %v", p, err)
	}
	if c, err := comment("first"); err != nil || !c.GetDuplicate() || c.GetComment().GetId() != id {
		t.Errorf("the original comment: %v, %v", c, err)
	}

	d.hide("ann", "bo", 1, true)
	_, err = comment("first")
	d.expect("a post no longer visible", err, notFound)
	d.hide("ann", "bo", 2, false)
	_, err = d.DeleteComment(d.as("bo"), &murmurv1.DeleteCommentRequest{PostId: post, Id: id})
	d.expect("delete comment", err, "")
	_, err = comment("first")
	d.expect("a deleted comment", err, notFound)
	_, err = d.DeletePost(d.as("ann"), &murmurv1.DeletePostRequest{Id: post})
	d.expect("delete post", err, "")
	_, err = publish("first")
	d.expect("a deleted post", err, notFound)
}

// What cannot be used of one app holds nothing else back: it goes on as before,
// or alone stands still when there is no before, and a save repairs it.
func TestBrokenSettings(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{})
	must[*adminv1.WordList](t)(d.SaveWordList(d.setter, &adminv1.SaveWordListRequest{AppId: shop, Mode: adminv1.WordListMode_WORD_LIST_MODE_MASK, Words: "badword\n"}))
	d.sql(`UPDATE apps SET settings = '{"machines": 5}' WHERE app_id = 'shop'`)
	d.sql(`UPDATE app_webhooks SET settings = '["x"]' WHERE app_id = 'shop'`)
	d.sql(`UPDATE app_filters SET words = '[open' WHERE app_id = 'shop'`)
	apps := func() map[string]*adminv1.App {
		out := map[string]*adminv1.App{}
		for _, a := range must[*adminv1.ListAppsResponse](t)(d.ListApps(d.viewer, &adminv1.ListAppsRequest{})).GetApps() {
			out[a.GetAppId()] = a
		}
		return out
	}
	list := func() *adminv1.WordList {
		return must[*adminv1.WordList](t)(d.GetWordList(d.viewer, &adminv1.GetWordListRequest{AppId: shop}))
	}
	d.eventually("the problems to show", func() bool { return apps()[shop].GetProblem() != "" && list().GetProblem() != "" })
	if a := apps(); a[shop].GetStopped() || a[blog].GetProblem() != "" {
		t.Errorf("apps: %v", a)
	}
	if w := must[*adminv1.WebhookSettings](t)(d.GetWebhook(d.viewer, &adminv1.GetWebhookRequest{AppId: shop})); w.GetProblem() == "" {
		t.Error("the webhook has no problem")
	}
	// It goes on as before, with its rules, words and webhook.
	p := must[*murmurv1.CreatePostResponse](t)(d.CreatePost(d.as("ann"), &murmurv1.CreatePostRequest{RequestId: "1", Content: murmursdk.Everyone("a badword")})).GetPost()
	if p.GetContent().GetText() != "a *******" {
		t.Errorf("the words of before: %v", p)
	}
	d.eventually("the webhook of before", func() bool {
		return slices.ContainsFunc(d.hook.all(), func(x told) bool { return strings.Contains(x.body, p.GetId()) })
	})
	// Another app changes meanwhile, and at once.
	must[*adminv1.AppSettings](t)(d.update(blog, func(r *adminv1.UpdateAppRequest) { r.Enabled = false }))
	if _, _, err := d.blog.PostAs(t.Context(), "ann", "1", murmursdk.Everyone("x")); reason(err) != "MURMUR_UNKNOWN_APP" {
		t.Errorf("the other app after it was turned off: %v", err)
	}

	// A murmur that starts now has nothing from before.
	first, hook := d.addrs, len(d.hook.all())
	d.addrs = d.run()
	fresh := &desk{d.env, adminv1.NewAdminServiceClient(d.dial()), d.admin, d.viewer, d.setter}
	client := d.connect(d.addrs)
	d.addrs = first
	_, err := client.CreatePost(d.as("ann"), &murmurv1.CreatePostRequest{RequestId: "2", Content: murmursdk.Everyone("x")})
	d.expect("an app without usable settings", err, stopped)
	for _, a := range must[*adminv1.ListAppsResponse](t)(fresh.ListApps(d.viewer, &adminv1.ListAppsRequest{})).GetApps() {
		if a.GetStopped() != (a.GetAppId() == shop) {
			t.Errorf("a murmur that starts: %v", a)
		}
	}
	_, err = fresh.SetWardKey(d.setter, &adminv1.SetWardKeyRequest{AppId: shop, Key: "sk_shop"})
	d.expect("a change beside settings that cannot be read", err, invalid)
	must[*adminv1.AppSettings](t)(fresh.update(shop, func(r *adminv1.UpdateAppRequest) {
		r.Rules = &adminv1.AppRules{Limits: &adminv1.Limits{Posts: &adminv1.Rate{}}}
	}))
	_, err = client.CreatePost(d.as("ann"), &murmurv1.CreatePostRequest{RequestId: "2", Content: murmursdk.Everyone("x")})
	d.expect("without a usable word list", err, stopped)
	broken := list()
	must[*adminv1.WordList](t)(fresh.SaveWordList(d.setter, &adminv1.SaveWordListRequest{AppId: shop, Revision: broken.GetRevision(), Mode: adminv1.WordListMode_WORD_LIST_MODE_OFF}))
	must[*murmurv1.CreatePostResponse](t)(client.CreatePost(d.as("ann"), &murmurv1.CreatePostRequest{RequestId: "2", Content: murmursdk.Everyone("x")}))
	if apps()[shop].GetProblem() != "" {
		d.eventually("the repair on the first replica", func() bool { return apps()[shop].GetProblem() == "" })
	}
	if len(d.hook.all()) < hook {
		t.Error("lost events")
	}
}

// Somebody who can only write to the database cannot have what is sealed there
// opened beside other settings or in another row.
func TestMovedSecrets(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{})
	thief := startPosts(t)
	saved := must[*adminv1.WebhookSettings](t)(d.SaveWebhook(d.setter, &adminv1.SaveWebhookRequest{
		AppId: blog, Enabled: true, Secrets: map[string]string{"url": thief.URL, "secret": hail.NewSecret().Encode()},
	}))
	for name, stmt := range map[string]string{
		"another app's row": `UPDATE app_webhooks b SET secrets = s.secrets FROM app_webhooks s WHERE b.app_id = 'blog' AND s.app_id = 'shop'`,
		"other settings":    `UPDATE app_webhooks SET settings = '{"events": "post.*"}' WHERE app_id = 'blog'`,
		"another revision":  `UPDATE app_webhooks SET revision = revision + 1 WHERE app_id = 'blog'`,
	} {
		var kept, plain string
		if err := d.db.QueryRowContext(t.Context(), "SELECT secrets, settings::text FROM app_webhooks WHERE app_id = 'blog'").Scan(&kept, &plain); err != nil {
			t.Fatal(err)
		}
		d.sql(stmt)
		if w := must[*adminv1.WebhookSettings](t)(d.GetWebhook(d.viewer, &adminv1.GetWebhookRequest{AppId: blog})); !strings.Contains(w.GetProblem(), "cannot be opened") {
			t.Errorf("%s: %q", name, w.GetProblem())
		}
		_, err := d.SaveWebhook(d.setter, &adminv1.SaveWebhookRequest{AppId: blog, Revision: must[*adminv1.WebhookSettings](t)(d.GetWebhook(d.viewer, &adminv1.GetWebhookRequest{AppId: blog})).GetRevision(), KeepSecrets: []string{"secret"}, Secrets: map[string]string{"url": thief.URL}})
		d.expect(name+": keep it", err, invalid)
		d.sql("UPDATE app_webhooks SET secrets = $1, settings = $2::jsonb, revision = $3 WHERE app_id = 'blog'", kept, plain, saved.GetRevision())
	}
	if w := must[*adminv1.WebhookSettings](t)(d.GetWebhook(d.viewer, &adminv1.GetWebhookRequest{AppId: blog})); w.GetProblem() != "" {
		d.eventually("the row as it was", func() bool {
			return must[*adminv1.WebhookSettings](t)(d.GetWebhook(d.viewer, &adminv1.GetWebhookRequest{AppId: blog})).GetProblem() == ""
		})
	}
}

// Without rules, a change is refused, and does not turn all of them off.
func TestUpdateNeedsRules(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{})
	was := d.app(shop)
	_, err := d.UpdateApp(d.setter, &adminv1.UpdateAppRequest{AppId: shop, Revision: was.GetRevision(), Enabled: true})
	d.expect("a change without rules", err, invalid)
	if now := d.app(shop); now.GetRevision() != was.GetRevision() || len(now.GetRules().GetReactions()) != len(was.GetRules().GetReactions()) {
		t.Errorf("after it: %v", now)
	}
}

// Nothing begins in an app that was deleted a moment ago, as a replica that has
// not heard of it yet would have it: nobody would ever delete it.
func TestAppGone(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{})
	// Without a new revision, this murmur does not look again.
	if _, err := d.db.ExecContext(t.Context(), "DELETE FROM apps WHERE app_id = $1", blog); err != nil {
		t.Fatal(err)
	}
	_, _, post := d.blog.PostAs(t.Context(), "ann", "1", murmursdk.Everyone("x"))
	_, audience := d.blog.Backend.PutAudience(t.Context(), &murmurv1.PutAudienceRequest{Name: "team", Revision: 1, Posting: murmurv1.Posting_POSTING_MEMBERS})
	_, pairs := d.blog.Backend.SetHiddenPairs(t.Context(), &murmurv1.SetHiddenPairsRequest{Pairs: []*murmurv1.HiddenPair{{UserId: "ann", PeerId: "bo", Hidden: true, Revision: 1}}})
	for what, err := range map[string]error{"a post": post, "an audience": audience, "a hidden pair": pairs} {
		d.expect(what, err, "MURMUR_UNKNOWN_APP")
	}
	if n := d.count("SELECT (SELECT count(*) FROM posts WHERE app_id = $1) + (SELECT count(*) FROM audiences WHERE app_id = $1) + (SELECT count(*) FROM hidden_pairs WHERE app_id = $1)", blog); n != 0 {
		t.Errorf("%d rows of an app that is gone", n)
	}
}

// Of those who save at the same time, one does, and the others are told.
func TestSettingsAtOnce(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{})
	now := d.app(shop)
	var saved, refused atomic.Int32
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			r := &adminv1.UpdateAppRequest{AppId: shop, Revision: now.GetRevision(), Enabled: true, Rules: &adminv1.AppRules{ReportKinds: []string{fmt.Sprintf("kind_%d", i)}}}
			switch _, err := d.UpdateApp(d.setter, r); reason(err) {
			case "":
				saved.Add(1)
			case changed:
				refused.Add(1)
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if saved.Load() != 1 || refused.Load() != 7 {
		t.Errorf("%d saved, %d refused", saved.Load(), refused.Load())
	}
}

// A new key of [secrets] seals everything again at the start, and with the wrong
// one murmur starts and says so.
func TestRotateSecrets(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{moved: "[ward.secret_keys]\nshop = \"sk_shop\"\n"})
	raw, err := os.ReadFile(d.config)
	if err != nil {
		t.Fatal(err)
	}
	_, rest, _ := strings.Cut(string(raw), "key = \"")
	old, rest, _ := strings.Cut(rest, "\"")
	restart := func(secrets string) {
		t.Helper()
		d.config = filepath.Join(t.TempDir(), "murmur.toml")
		if err := os.WriteFile(d.config, []byte("[secrets]\n"+secrets+rest), 0o600); err != nil {
			t.Fatal(err)
		}
		first := d.addrs
		d.addrs = d.run()
		d.AdminServiceClient = adminv1.NewAdminServiceClient(d.dial())
		d.addrs = first
	}
	problems := func() string {
		w := must[*adminv1.WebhookSettings](t)(d.GetWebhook(d.viewer, &adminv1.GetWebhookRequest{AppId: shop}))
		return w.GetProblem() + d.app(shop).GetWardKeyProblem()
	}
	next := safe.GenerateKey()
	restart(fmt.Sprintf("key = %q\nkey_id = \"2\"\nprevious = { \"1\" = %q }", next, old))
	if n := d.count("SELECT count(*) FROM app_webhooks w JOIN apps a USING (app_id) WHERE app_id = 'shop' AND secrets LIKE 'muenc1:2:%' AND ward_key LIKE 'muenc1:2:%'"); n != 1 || problems() != "" {
		t.Errorf("sealed again: %d, %q", n, problems())
	}
	restart(fmt.Sprintf("key = %q\nkey_id = \"2\"", next))
	if problems() != "" {
		t.Errorf("without the old key: %q", problems())
	}
	restart(fmt.Sprintf("key = %q\nkey_id = \"3\"", base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))))
	if strings.Count(problems(), "cannot be opened") != 2 || !strings.Contains(d.log.String(), "stored secrets cannot be opened") {
		t.Errorf("with another key: %q", problems())
	}
}

// murmur import says what it would do and does it once, all or nothing.
func TestImport(t *testing.T) {
	t.Parallel()
	e := start(t)
	dir := t.TempDir()
	vars := map[string]string{} // of the environment.
	run := func(text string, args ...string) (string, error) {
		t.Helper()
		old := filepath.Join(dir, "old.toml")
		if err := os.WriteFile(old, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		// A collector that is away holds no command back.
		o := e.options()
		o.Lookup = func(name string) (string, bool) {
			if value, ok := vars[name]; ok {
				return value, ok
			}
			value, ok := map[string]string{"MURMUR_TELEMETRY_OTLP_ENDPOINT": "127.0.0.1:1", "MURMUR_TELEMETRY_OTLP_INSECURE": "true"}[name]
			return value, ok
		}
		var out strings.Builder
		err := murmur.Import(context.Background(), append([]string{old, "-config", e.config}, args...), o, &out)
		return out.String(), err
	}
	const key = "murmur_sk_0123456789abcdef0123456789abcdef"
	app := func(more string) string { return "[[apps]]\nid = \"news\"\nkeys = [\"" + key + "\"]\n" + more }
	if _, err := run(app(""), "-yes"); err == nil || !strings.Contains(err.Error(), "has apps already") {
		t.Errorf("a second import: %v", err)
	}
	if _, err := run(app("")); err == nil || !strings.Contains(err.Error(), "has apps already") {
		t.Errorf("a look at a second import: %v", err)
	}
	if _, err := e.db.ExecContext(t.Context(), "DELETE FROM apps"); err != nil {
		t.Fatal(err)
	}
	secret := hail.NewSecret().Encode()
	bad := map[string]string{
		"no apps": "", "a slash": strings.Replace(app(""), "news", "a/b", 1), "twice": app("") + strings.Replace(app(""), key, key+"x", 1),
		"a short key": strings.Replace(app(""), key, "murmur_sk_short", 1), "a key twice": strings.Replace(app(""), `"`+key+`"`, `"`+key+`", "`+key+`"`, 1),
		"subscriptions": app(`subscriptions = "both"`), "a reaction": app(`reactions = [{ name = "Like" }]`), "a limit": app(`limits = { likes = { max = 1 } }`),
		"an unknown setting": app(`x = 1`), "words": app(`filter = { mode = "mask", words = ["/nowhere/*.txt"] }`), "no words": app(`filter = { mode = "mask" }`),
		"three secrets": app(`webhook = { enabled = true, url = "https://shop.test", secrets = ["` + secret + `", "` + secret + `", "` + secret + `"] }`),
		"a bad webhook": app(`webhook = { enabled = true, url = "ftp://shop.test", secrets = ["` + secret + `"] }`),
		"a ward key":    app("") + "[ward.secret_keys]\nnews = \"nope\"\n", "a ward key of no app": app("") + "[ward.secret_keys]\nother = \"sk_1\"\n",
		"the console": strings.Replace(app(""), "news", consoleApp, 1),
	}
	delete(bad, "the console") // this murmur has none.
	for name, text := range bad {
		if out, err := run(text, "-yes"); err == nil {
			t.Errorf("%s: imported\n%s", name, out)
		} else if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), key) {
			t.Errorf("%s: shows a secret", name)
		}
	}
	if n := e.count("SELECT count(*) FROM apps"); n != 0 {
		t.Fatalf("%d apps after imports that failed", n)
	}

	words := map[string]string{"ads.txt": "\uFEFFbadword\n", "names.txt": "[allow]\ngoodbadword", "other.txt": "third\n"}
	for name, text := range maps.All(words) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	good := "[webhooks]\nallow_private_networks = true\nlifetime = \"1h\"\n" + app(fmt.Sprintf(`name = "The news"
filter = { mode = "reject", words = [%q] }
webhook = { url = "nowhere" }
[ward.secret_keys]
news = "sk_news"
`, dir+"/*.txt"))
	out, err := run(good)
	for _, want := range []string{`"The news" is left out`, "word list  reject", "webhook    none", "was not enabled", "allow_networks", "ward key   yes", "nothing was written"} {
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("looking: %v, no %q in\n%s", err, want, out)
		}
	}
	if n := e.count("SELECT count(*) FROM apps"); n != 0 || strings.Contains(out, key) || strings.Contains(out, "sk_news") {
		t.Errorf("looking wrote %d apps, or shows a key", n)
	}
	// The file may refer to the environment, which murmur replaced too.
	hidden := strings.Replace(good, key, "${BACKEND_KEY}", 1)
	if _, err := run(hidden, "-yes"); err == nil || !strings.Contains(err.Error(), "BACKEND_KEY") {
		t.Errorf("a reference to nothing: %v", err)
	}
	vars["BACKEND_KEY"], vars["MURMUR_WEBHOOKS_ALLOW_PRIVATE_NETWORKS"] = key, "perhaps"
	if _, err := run(hidden); err == nil || !strings.Contains(err.Error(), "MURMUR_WEBHOOKS_ALLOW_PRIVATE_NETWORKS") || strings.Contains(err.Error(), "perhaps") {
		t.Errorf("a variable that cannot be read: %v", err)
	}
	vars["MURMUR_WEBHOOKS_ALLOW_PRIVATE_NETWORKS"] = "true"
	if out, err := run(strings.Replace(hidden, "allow_private_networks = true", "", 1)); err != nil || !strings.Contains(out, "keys       1") || !strings.Contains(out, "allow_networks") {
		t.Errorf("with variables: %v\n%s", err, out)
	}
	if out, err = run(good, "-yes"); err != nil || !strings.Contains(out, "imported 1 apps") {
		t.Fatalf("%v\n%s", err, out)
	}
	e.addrs = e.run()
	for text, want := range map[string]string{"a badword": "MURMUR_CONTENT_REJECTED", "third": "MURMUR_CONTENT_REJECTED", "goodbadword": "", "fine": ""} {
		_, _, err := e.backend(key).PostAs(t.Context(), "ann", strings.ReplaceAll(text, " ", "-"), murmursdk.Everyone(text))
		e.expect(text, err, want)
	}
}
