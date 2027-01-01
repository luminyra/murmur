//go:build integration

// Package e2e runs murmur against PostgreSQL and an embedded NATS server,
// with ward's signing key: users call with tokens as ward issues them, over
// gRPC, HTTP/JSON or behind a gateway, backends with the SDK, and the app's
// webhook is the SDK's receiver. Two apps, shop and blog, share the users.
package e2e

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/luminyra/cask/casktest"
	"github.com/luminyra/hail"
	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/murmur/event"
	"github.com/luminyra/murmur/internal/murmur"
	murmursdk "github.com/luminyra/murmur/sdk/go"
	"github.com/luminyra/seal"
	"github.com/luminyra/seal/safe"
	"github.com/nats-io/nats-server/v2/server"
	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const (
	issuer  = "https://ward.test"
	shop    = "shop"
	blog    = "blog"
	shopKey = "murmur_sk_shop0123456789abcdef0123456789ab"
	blogKey = "murmur_sk_blog0123456789abcdef0123456789ab"

	notFound = "MURMUR_NOT_FOUND"
)

var gatewaySecret = []byte("0123456789abcdef0123456789abcdef")

type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// natsServer is a NATS server with JetStream, on an address and with a store
// that stay the same when it is stopped and started again.
type natsServer struct {
	port int
	dir  string
	s    *server.Server
}

// newNATS returns a server for the test that has not started. Its port is
// below those that systems give to clients and to listeners on port 0: while
// nothing listens on it, one of those might take it.
func newNATS(t testing.TB) *natsServer {
	t.Helper()
	for range 100 {
		port := 20000 + rand.IntN(10000)
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			continue
		}
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		n := &natsServer{port: port, dir: t.TempDir()}
		t.Cleanup(n.stop)
		return n
	}
	t.Fatal("no free port")
	return nil
}

func (n *natsServer) url() string { return "nats://127.0.0.1:" + strconv.Itoa(n.port) }

func (n *natsServer) start(t testing.TB) {
	t.Helper()
	s, err := server.NewServer(&server.Options{Host: "127.0.0.1", Port: n.port, JetStream: true, StoreDir: n.dir, NoLog: true, NoSigs: true})
	if err != nil {
		t.Fatal(err)
	}
	go s.Start()
	if !s.ReadyForConnections(10 * time.Second) {
		t.Fatal("NATS did not start")
	}
	n.s = s
}

func (n *natsServer) stop() {
	if n.s != nil {
		n.s.Shutdown()
		n.s.WaitForShutdown()
		n.s = nil
	}
}

// told is an event as someone received it.
type told struct {
	id, typ, app string
	body         string
}

// ear collects events.
type ear struct {
	mu   sync.Mutex
	got  []told
	fail int // how many of the next to refuse
}

func (r *ear) add(id string, t event.Type, app string, data any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail > 0 {
		r.fail--
		return fmt.Errorf("down")
	}
	body, err := json.Marshal(data)
	r.got = append(r.got, told{id, string(t), app, string(body)})
	return err
}

func (r *ear) all() []told {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.got)
}

// events gives everything murmur tells to r.
func (r *ear) events() murmursdk.Events {
	post := func(_ context.Context, m event.Message[event.PostData]) error {
		return r.add(m.ID, m.Type, m.Data.AppID, m.Data)
	}
	comment := func(_ context.Context, m event.Message[event.CommentData]) error {
		return r.add(m.ID, m.Type, m.Data.AppID, m.Data)
	}
	appeal := func(_ context.Context, m event.Message[event.AppealData]) error {
		return r.add(m.ID, m.Type, m.Data.AppID, m.Data)
	}
	return murmursdk.Events{
		PostCreated: post, PostDeleted: post, CommentCreated: comment, CommentDeleted: comment,
		ReactionAdded: func(_ context.Context, m event.Message[event.ReactionData]) error {
			return r.add(m.ID, m.Type, m.Data.AppID, m.Data)
		},
		ReportCreated: func(_ context.Context, m event.Message[event.ReportData]) error {
			return r.add(m.ID, m.Type, m.Data.AppID, m.Data)
		},
		ReportSettled: func(_ context.Context, m event.Message[event.SettledData]) error {
			return r.add(m.ID, m.Type, m.Data.AppID, m.Data)
		},
		AppealCreated: appeal, AppealSettled: appeal,
	}
}

// env is a running murmur with its dependencies.
type env struct {
	t      testing.TB
	signer *seal.Signer
	hook   *ear
	hooks  hail.Secret // signs ward's webhooks
	db     *sql.DB
	js     jetstream.JetStream
	config string // the path of the configuration
	atWard *fakeWard
	log    *logBuffer
	addrs  map[string]net.Addr
	sweep  time.Duration // the AppSweep of what run starts
	shop   *murmursdk.Client
	blog   *murmursdk.Client
	murmurv1.FeedServiceClient
}

// settings change what a test runs with: more is added to the configuration at
// its end, and app to the table of the app shop, and moved to the apps, of the
// file that murmur import reads.
type settings struct {
	app, moved, more string
	beforeImport     func(*env)
}

// fakeWard serves what murmur asks ward for over HTTP: its keys, the names of
// its apps, and whether a secret key, sk_<app>, is one of an app's.
type fakeWard struct {
	*httptest.Server
	mu   sync.Mutex
	apps map[string]string // their names by ID.
	down bool
}

// delete has ward know an app no longer.
func (w *fakeWard) delete(app string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.apps, app)
}

func newWard(t testing.TB, keys http.Handler) *fakeWard {
	t.Helper()
	w := &fakeWard{apps: map[string]string{shop: "Shop", blog: "", "news": "News", consoleApp: "Console", keptApp: "Kept"}}
	mux := http.NewServeMux()
	mux.Handle("GET /.well-known/jwks.json", keys)
	mux.HandleFunc("GET /oauth2/apps", func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.down {
			http.Error(rw, "down", http.StatusBadGateway)
			return
		}
		found := []map[string]string{}
		for _, id := range r.URL.Query()["app_id"] {
			if name, ok := w.apps[id]; ok {
				found = append(found, map[string]string{"app_id": id, "name": name, "icon_url": "https://ward.test/" + id + "/128.png"})
			}
		}
		_ = json.NewEncoder(rw).Encode(map[string]any{"apps": found})
	})
	mux.HandleFunc("POST /oauth2/revoke", func(rw http.ResponseWriter, r *http.Request) {
		if app := r.PostFormValue("client_id"); r.PostFormValue("client_secret") != "sk_"+app {
			rw.WriteHeader(http.StatusUnauthorized)
			_, _ = rw.Write([]byte(`{"error":"invalid_client"}`))
		}
	})
	w.Server = httptest.NewServer(mux)
	t.Cleanup(w.Close)
	return w
}

// stop has ward answer nothing about apps, or answer again.
func (w *fakeWard) stop(down bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.down = down
}

func start(t testing.TB) *env {
	t.Helper()
	return startWith(t, settings{})
}

func startWith(t testing.TB, with settings) *env {
	t.Helper()
	nats := newNATS(t)
	nats.start(t)
	return startOn(t, nats, with)
}

// startOn is startWith on a NATS server that need not have started.
func startOn(t testing.TB, nats *natsServer, with settings) *env {
	t.Helper()
	natsURL := nats.url()
	key, err := seal.GenerateKey("EdDSA")
	if err != nil {
		t.Fatal(err)
	}
	ring, err := seal.NewKeyRing(key)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := seal.NewSigner(seal.SignerConfig{Issuer: issuer, Keys: ring, Type: "at+jwt"})
	if err != nil {
		t.Fatal(err)
	}

	e := &env{t: t, atWard: newWard(t, ring.Handler(time.Minute)), signer: signer, hook: &ear{}, hooks: hail.NewSecret(), log: &logBuffer{}}
	hookSecret := hail.NewSecret()
	handler, err := murmursdk.Webhook{Secrets: []string{hookSecret.Encode()}, Events: e.hook.events()}.Handler()
	if err != nil {
		t.Fatal(err)
	}
	hooks := httptest.NewServer(handler)
	t.Cleanup(hooks.Close)

	databaseURL := casktest.URL(t, "MURMUR_TEST_DATABASE_URL")
	if e.db, err = sql.Open("pgx", databaseURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.db.Close() })
	nc, err := natsgo.Connect(natsURL, natsgo.RetryOnFailedConnect(true), natsgo.MaxReconnects(-1), natsgo.ReconnectWait(100*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	if e.js, err = jetstream.New(nc); err != nil {
		t.Fatal(err)
	}
	limits := noLimits // Tests that are not of the limits do more than a user does.
	if strings.Contains(with.app, "limits") {
		limits = ""
	}
	moved := fmt.Sprintf(`
[[apps]]
id = "shop"
name = "Shop"
keys = [%q]
machines = true
subscriptions = "users"
attachment_prefix = "{author}/"
reactions = [{ name = "like" }, { name = "keep", private = true }]
webhook = { enabled = true, url = %q, secrets = [%q], events = ["post.*", "comment.*", "reaction.added", "report.*", "appeal.*"] }
%s
%s

[[apps]]
id = "blog"
keys = [%q]
reactions = [{ name = "like" }, { name = "keep", private = true }]
%s

%s`, shopKey, hooks.URL, hookSecret.Encode(), limits, with.app, blogKey, noLimits, with.moved)
	config := fmt.Sprintf(`
[secrets]
key = %q

[auth]
issuer = %q
jwks_url = "%s/.well-known/jwks.json"
gateway_secrets = [%q]

[ward]
events = { enabled = true }
webhook = { secrets = [%q] }

[database]
url = %q

[nats]
url = %q

[events]
enabled = true
interval = "50ms"

[webhooks]
allow_networks = ["127.0.0.1/32"]

[cleanup]
interval = "200ms"
batch = 3

[http]
addr = "127.0.0.1:0"

[grpc]
addr = "127.0.0.1:0"

[internal]
addr = "127.0.0.1:0"

[log]
level = "debug"

[lifecycle]
shutdown_timeout = "10s"

%s`, safe.GenerateKey(), issuer, e.atWard.URL, base64.StdEncoding.EncodeToString(gatewaySecret), e.hooks.Encode(), databaseURL, natsURL, with.more)
	dir := t.TempDir()
	e.config = filepath.Join(dir, "murmur.toml")
	old := filepath.Join(dir, "old.toml")
	for path, text := range map[string]string{e.config: config, old: moved} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if with.beforeImport != nil {
		with.beforeImport(e)
	}
	var said strings.Builder
	if err := murmur.Import(t.Context(), []string{old, "-yes", "-config", e.config}, e.options(), &said); err != nil {
		t.Fatalf("import: %v\n%s", err, said.String())
	}
	e.addrs = e.run()
	e.FeedServiceClient = e.connect(e.addrs)
	e.shop, e.blog = e.backend(shopKey), e.backend(blogKey)
	return e
}

const noLimits = `limits = { posts = { max = 0 }, comments = { max = 0 }, reactions = { max = 0 }, subscriptions = { max = 0 } }`

func (e *env) options() murmur.Options {
	return murmur.Options{Version: "test", Log: e.log, Lookup: func(string) (string, bool) { return "", false }, LimitTimeout: 10 * time.Second}
}

// run starts a replica of murmur and returns its addresses.
func (e *env) run() map[string]net.Addr {
	t := e.t
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	started, done := make(chan map[string]net.Addr, 1), make(chan error, 1)
	go func() {
		o := e.options()
		o.Started, o.AppSweep = func(a map[string]net.Addr) { started <- a }, e.sweep
		done <- murmur.Run(ctx, []string{"-config", e.config}, o)
	}()
	select {
	case addrs := <-started:
		t.Cleanup(func() {
			http.DefaultClient.CloseIdleConnections()
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("murmur stopped with %v", err)
				}
			case <-time.After(30 * time.Second):
				t.Error("murmur did not stop")
			}
			if t.Failed() && os.Getenv("MURMUR_TEST_LOG") != "" {
				t.Log(e.log)
			}
		})
		return addrs
	case err := <-done:
		cancel()
		t.Fatalf("murmur did not start: %v\n%s", err, e.log)
	case <-time.After(30 * time.Second):
		cancel()
		t.Fatalf("murmur did not start in time\n%s", e.log)
	}
	return nil
}

func (e *env) connect(addrs map[string]net.Addr) murmurv1.FeedServiceClient {
	e.t.Helper()
	conn, err := grpc.NewClient(addrs["grpc"].String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = conn.Close() })
	return murmurv1.NewFeedServiceClient(conn)
}

func (e *env) backend(key string) *murmursdk.Client {
	e.t.Helper()
	c, err := murmursdk.Dial(murmursdk.ClientConfig{Address: e.addrs["grpc"].String(), Key: key, Insecure: true})
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = c.Close() })
	return c
}

// token is an access token of user in app, as ward issues it.
func (e *env) token(app, user string) string {
	e.t.Helper()
	tok, err := e.signer.Sign(context.Background(), seal.Token{Subject: user, Audience: []string{app}, TTL: time.Hour, Extra: map[string]any{"sid": "s-" + user}})
	if err != nil {
		e.t.Fatal(err)
	}
	return tok
}

func (e *env) in(app, user string) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+e.token(app, user))
}

// as makes the calls of the context those of user in the app shop.
func (e *env) as(user string) context.Context { return e.in(shop, user) }

// post publishes a post of user in shop and returns its ID.
func (e *env) post(user string, c *murmurv1.PostContent) string {
	e.t.Helper()
	resp, err := e.CreatePost(e.as(user), &murmurv1.CreatePostRequest{RequestId: fmt.Sprint(time.Now().UnixNano()), Content: c})
	if err != nil {
		e.t.Fatal(err)
	}
	return resp.GetPost().GetId()
}

func (e *env) comment(user, post, replyTo string) string {
	e.t.Helper()
	resp, err := e.AddComment(e.as(user), &murmurv1.AddCommentRequest{RequestId: fmt.Sprint(time.Now().UnixNano()), PostId: post, ReplyTo: replyTo, Text: "a comment"})
	if err != nil {
		e.t.Fatal(err)
	}
	return resp.GetComment().GetId()
}

// list returns the IDs of the posts of a whole list, read in pages of size.
func (e *env) list(ctx context.Context, size int32, req *murmurv1.ListPostsRequest) []string {
	e.t.Helper()
	req = &murmurv1.ListPostsRequest{PageSize: size, Following: req.GetFollowing(), Author: req.GetAuthor(), Audience: req.GetAudience(), Reaction: req.GetReaction(), Tags: req.GetTags()}
	var out []string
	for {
		resp, err := e.ListPosts(ctx, req)
		if err != nil {
			e.t.Fatal(err)
		}
		if len(resp.GetPosts()) > int(size) {
			e.t.Fatalf("a page of %d, asked for %d", len(resp.GetPosts()), size)
		}
		for _, p := range resp.GetPosts() {
			out = append(out, p.GetId())
		}
		if req.PageToken = resp.GetNextPageToken(); req.PageToken == "" {
			return out
		}
	}
}

// members makes users the members of an audience of shop.
func (e *env) members(audience string, revision int64, users ...string) {
	e.t.Helper()
	if o, err := e.shop.ReplaceMembers(e.t.Context(), audience, revision, users); err != nil || o != murmursdk.Applied {
		e.t.Fatalf("members of %s: %v, %v", audience, o, err)
	}
}

func (e *env) hide(a, b string, revision int64, hidden bool) {
	e.t.Helper()
	if o, err := e.shop.SetHiddenPairs(e.t.Context(), murmursdk.HiddenPair{UserID: a, PeerID: b, Hidden: hidden, Revision: revision}); err != nil || o[0] != murmursdk.Applied {
		e.t.Fatalf("hide %s and %s: %v, %v", a, b, o, err)
	}
}

// count runs a SELECT count(*).
func (e *env) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRowContext(e.t.Context(), query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// reason returns the MURMUR_ reason of err, "" for none, or err's own text.
func reason(err error) string {
	if err == nil {
		return ""
	}
	for _, d := range status.Convert(err).Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok && info.GetDomain() == "murmur.luminyra.dev" {
			return info.GetReason()
		}
	}
	return err.Error()
}

// refused checks that a call with a token from before its user was deleted
// fails: the token is refused, or its user, whichever murmur heard of first.
func (e *env) refused(what string, err error) {
	e.t.Helper()
	if got := reason(err); got != "MURMUR_USER_DELETED" && status.Code(err) != codes.Unauthenticated {
		e.t.Errorf("%s: %q", what, got)
	}
}

func (e *env) expect(what string, err error, want string) {
	e.t.Helper()
	if got := reason(err); got != want {
		e.t.Errorf("%s: %q, want %q", what, got, want)
	}
}

// call makes an HTTP call with headers, and returns the status and the
// decoded answer.
func (e *env) call(method, path string, headers map[string]string, body any) (int, map[string]any) {
	e.t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			e.t.Fatal(err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(e.t.Context(), method, "http://"+e.addrs["http"].String()+path, reader)
	if err != nil {
		e.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out := map[string]any{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		e.t.Fatalf("%s %s: %d, %v", method, path, resp.StatusCode, err)
	}
	return resp.StatusCode, out
}

func (e *env) eventually(what string, ok func() bool) {
	e.t.Helper()
	// murmur subscribes and publishes again within half a minute of an outage.
	for deadline := time.Now().Add(45 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out: %s", what)
		}
	}
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}
