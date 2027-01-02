//go:build integration

package e2e

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	adminv1 "github.com/luminyra/murmur/api/gen/go/murmur/admin/v1"
	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	murmursdk "github.com/luminyra/murmur/sdk/go"
	"github.com/luminyra/seal/pass"
	ward "github.com/luminyra/ward/sdk/go"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

const hup = syscall.SIGHUP

// signed returns the headers of a gateway that signed user of app.
func signed(t testing.TB, app, user string) map[string]string {
	t.Helper()
	signer, err := pass.NewSigner(pass.SignerConfig{Secret: gatewaySecret})
	if err != nil {
		t.Fatal(err)
	}
	h := pass.MapCarrier{}
	if err := signer.Write(h, pass.Identity{Subject: user, App: app, AuthMethod: "jwt"}); err != nil {
		t.Fatal(err)
	}
	return h
}

// Who may call what: users and machines by token or gateway, backends by
// key, also in the place of a user; over gRPC and HTTP/JSON alike.
func TestCallers(t *testing.T) {
	t.Parallel()
	e := start(t)
	const machine = "machine_0b6f0e7a-6c1d-4d6e-9c51-2f0a3b1c4d5e"
	post := e.post("ann", murmursdk.Everyone("text"))
	get := func(headers map[string]string) (int, string) {
		t.Helper()
		status, body := e.call(http.MethodGet, "/v1/feed/posts/"+post, headers, nil)
		details, _ := body["details"].([]any)
		for _, d := range details {
			if reason, ok := d.(map[string]any)["reason"].(string); ok {
				return status, reason
			}
		}
		return status, ""
	}
	backendAs := func(key, user string) map[string]string {
		return map[string]string{"Authorization": "Bearer " + key, "Murmur-User-Id": user}
	}
	tampered := signed(t, shop, "bo")
	tampered[pass.HeaderSubject] = "ann"
	for name, x := range map[string]struct {
		headers map[string]string
		status  int
		reason  string
	}{
		"a user":                      {bearer(e.token(shop, "bo")), 200, ""},
		"a user behind a gateway":     {signed(t, shop, "bo"), 200, ""},
		"a machine":                   {bearer(e.token(shop, machine)), 200, ""},
		"a machine, refused":          {bearer(e.token(blog, machine)), 403, "MURMUR_MACHINE_REFUSED"},
		"a machine behind a gateway":  {signed(t, blog, machine), 403, "MURMUR_MACHINE_REFUSED"},
		"a backend in a user's place": {backendAs(shopKey, "bo"), 200, ""},
		"another app's backend":       {backendAs(blogKey, "bo"), 404, notFound},
		"a backend as no one":         {bearer(shopKey), 400, "MURMUR_INVALID_ARGUMENT"},
		"a wrong key":                 {backendAs("murmur_sk_nope0123456789abcdef0123456789ab", "bo"), 401, "MURMUR_UNAUTHENTICATED"},
		"a changed identity":          {tampered, 401, ""},
		"an unserved app":             {bearer(e.token("other", "bo")), 401, ""},
		"no one":                      {nil, 401, ""},
	} {
		status, reason := get(x.headers)
		if status != x.status || x.reason != "" && reason != x.reason {
			t.Errorf("%s: %d %s, want %d %s", name, status, reason, x.status, x.reason)
		}
	}
	// A user's header does not make them someone else.
	h := bearer(e.token(shop, "bo"))
	h["Murmur-User-Id"] = "ann"
	if status, _ := e.call(http.MethodDelete, "/v1/feed/posts/"+post, h, nil); status != 403 {
		t.Errorf("bo with ann's header deletes her post: %d", status)
	}

	// No user, machine or gateway reaches BackendService.
	conn, err := grpc.NewClient(e.addrs["grpc"].String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	backend := murmurv1.NewBackendServiceClient(conn)
	md := metadata.MD{}
	maps.Copy(md, metadata.New(signed(t, shop, "ann")))
	for name, ctx := range map[string]context.Context{"a user": e.as("ann"), "a gateway": metadata.NewOutgoingContext(t.Context(), md)} {
		for call, fn := range map[string]func() error{
			"create": func() error {
				_, err := backend.CreatePost(ctx, &murmurv1.BackendServiceCreatePostRequest{})
				return err
			},
			"get": func() error {
				_, err := backend.GetPost(ctx, &murmurv1.BackendServiceGetPostRequest{Id: post})
				return err
			},
			"delete": func() error {
				_, err := backend.DeletePost(ctx, &murmurv1.BackendServiceDeletePostRequest{Id: post, Reason: "x"})
				return err
			},
			"comment": func() error {
				_, err := backend.AddComment(ctx, &murmurv1.BackendServiceAddCommentRequest{})
				return err
			},
			"get a comment": func() error {
				_, err := backend.GetComment(ctx, &murmurv1.BackendServiceGetCommentRequest{})
				return err
			},
			"delete a comment": func() error {
				_, err := backend.DeleteComment(ctx, &murmurv1.BackendServiceDeleteCommentRequest{})
				return err
			},
			"put":           func() error { _, err := backend.PutAudience(ctx, &murmurv1.PutAudienceRequest{}); return err },
			"audience":      func() error { _, err := backend.GetAudience(ctx, &murmurv1.GetAudienceRequest{}); return err },
			"no audience":   func() error { _, err := backend.DeleteAudience(ctx, &murmurv1.DeleteAudienceRequest{}); return err },
			"replace":       func() error { _, err := backend.ReplaceMembers(ctx, &murmurv1.ReplaceMembersRequest{}); return err },
			"memberships":   func() error { _, err := backend.SetMemberships(ctx, &murmurv1.SetMembershipsRequest{}); return err },
			"pairs":         func() error { _, err := backend.SetHiddenPairs(ctx, &murmurv1.SetHiddenPairsRequest{}); return err },
			"subscriptions": func() error { _, err := backend.SetSubscriptions(ctx, &murmurv1.SetSubscriptionsRequest{}); return err },
		} {
			e.expect(name+" calls "+call, fn(), "MURMUR_FORBIDDEN")
		}
	}

	// The whole of it over HTTP/JSON.
	ann, key := bearer(e.token(shop, "ann")), bearer(shopKey)
	do := func(want int, method, path string, headers map[string]string, body any) map[string]any {
		t.Helper()
		status, out := e.call(method, path, headers, body)
		if status != want {
			t.Errorf("%s %s: %d %v, want %d", method, path, status, out, want)
		}
		return out
	}
	made := do(200, http.MethodPost, "/v1/feed/posts", ann, map[string]any{"requestId": "h1", "content": map[string]any{"text": "by HTTP", "tags": []string{"Web"}}})
	id, _ := made["post"].(map[string]any)["id"].(string)
	do(200, http.MethodPut, "/v1/feed/posts/"+id+"/reactions/like", ann, map[string]any{})
	if out := do(200, http.MethodGet, "/v1/feed/posts?tags=web&pageSize=5", ann, nil); len(out["posts"].([]any)) != 1 {
		t.Errorf("listed %v", out)
	}
	if out := do(200, http.MethodGet, "/v1/feed/posts/"+id+"/reactions/like", ann, nil); fmt.Sprint(out["userIds"]) != "[ann]" {
		t.Errorf("reactions %v", out)
	}
	do(200, http.MethodDelete, "/v1/feed/posts/"+id+"/reactions/like", ann, nil)
	comment := do(200, http.MethodPost, "/v1/feed/posts/"+id+"/comments", ann, map[string]any{"requestId": "h1", "text": "me too"})
	commentID, _ := comment["comment"].(map[string]any)["id"].(string)
	do(200, http.MethodGet, "/v1/feed/posts/"+id+"/comments?topLevel=true", ann, nil)
	do(200, http.MethodPut, "/v1/feed/subscriptions/bo", ann, map[string]any{})
	do(200, http.MethodGet, "/v1/feed/subscriptions", ann, nil)
	do(200, http.MethodGet, "/v1/feed/subscribers", ann, nil)
	do(200, http.MethodGet, "/v1/feed/people/bo", ann, nil)
	do(200, http.MethodDelete, "/v1/feed/subscriptions/bo", ann, nil)
	do(200, http.MethodGet, "/v1/backend/comments/"+commentID, key, nil)
	do(200, http.MethodPost, "/v1/backend/comments/"+commentID+":delete", key, map[string]any{"reason": "spam"})
	do(400, http.MethodPost, "/v1/backend/posts/"+id+":delete", key, map[string]any{})
	do(200, http.MethodPost, "/v1/backend/posts/"+id+":delete", key, map[string]any{"reason": "spam"})
	do(404, http.MethodGet, "/v1/backend/posts/"+id, key, nil)
	do(200, http.MethodPost, "/v1/backend/audiences:put", key, map[string]any{"name": "contacts:u1", "owner": "u1", "posting": "POSTING_OWNER", "revision": "1"})
	do(200, http.MethodPost, "/v1/backend/audiences:replaceMembers", key, map[string]any{"audience": "contacts:u1", "userIds": []string{"u2"}, "revision": "1"})
	do(200, http.MethodPost, "/v1/backend/memberships:set", key, map[string]any{"memberships": []any{map[string]any{"audience": "contacts:u1", "userId": "u3", "member": true, "revision": "2"}}})
	if out := do(200, http.MethodGet, "/v1/backend/audiences:get?name=contacts:u1", key, nil); out["memberCount"] != "2" || out["owner"] != "u1" {
		t.Errorf("audience %v", out)
	}
	do(200, http.MethodPost, "/v1/backend/hiddenPairs:set", key, map[string]any{"pairs": []any{map[string]any{"userId": "u1", "peerId": "u4", "hidden": true, "revision": "1"}}})
	do(400, http.MethodPost, "/v1/backend/subscriptions:set", key, map[string]any{"subscriptions": []any{map[string]any{"subscriber": "u1", "author": "u4", "subscribed": true, "revision": "1"}}})
	do(200, http.MethodPost, "/v1/backend/audiences:delete", key, map[string]any{"name": "contacts:u1", "revision": "3"})
	do(404, http.MethodGet, "/v1/backend/audiences:get?name=contacts:u1", key, nil)

	// The SDK in a user's place.
	if _, err := e.shop.Feed.AddReaction(murmursdk.ForUser(t.Context(), "bo"), &murmurv1.AddReactionRequest{PostId: post, Reaction: "like"}); err != nil {
		t.Error(err)
	}
	if !ward.IsMachineID(machine) {
		t.Error("not a machine")
	}
}

// Word lists mask or refuse, and reload; limits hold over two replicas.
func TestSafety(t *testing.T) {
	t.Parallel()
	words := filepath.Join(t.TempDir(), "words.txt")
	if err := os.WriteFile(words, []byte("badword\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := openDesk(t, settings{app: fmt.Sprintf(`
filter = { mode = "mask", words = [%q], reload = "100ms" }
limits = { posts = { max = 5, window = "1h" }, comments = { max = 2, window = "1h" }, reactions = { max = 3, window = "1h" }, subscriptions = { max = 1, window = "1h" } }
`, words)})
	write := func(list string) {
		t.Helper()
		now, err := e.GetWordList(e.viewer, &adminv1.GetWordListRequest{AppId: shop})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.SaveWordList(e.setter, &adminv1.SaveWordListRequest{AppId: shop, Revision: now.GetRevision(), Mode: now.GetMode(), Words: list}); err != nil {
			t.Fatal(err)
		}
	}
	other := e.connect(e.run())
	resp, err := e.CreatePost(e.as("ann"), &murmurv1.CreatePostRequest{RequestId: "1", Content: &murmurv1.PostContent{
		Text: "a badword", Place: "badword", Refs: []*murmurv1.Ref{{Kind: "x", Id: "1", Title: "badword"}},
	}})
	if c := resp.GetPost().GetContent(); err != nil || c.GetText() != "a *******" || c.GetPlace() != "*******" || c.GetRefs()[0].GetTitle() != "*******" {
		t.Errorf("masked: %v, %v", resp, err)
	}
	post := resp.GetPost().GetId()
	_, err = e.CreatePost(e.as("bo"), &murmurv1.CreatePostRequest{RequestId: "1", Content: &murmurv1.PostContent{Text: "x", Tags: []string{"badword"}}})
	e.expect("a listed tag", err, "MURMUR_CONTENT_REJECTED")
	if c, _, err := e.shop.CommentAs(t.Context(), "official", murmursdk.Comment{PostID: post, RequestID: "1", Text: "badword"}); err != nil || c.GetText() != "*******" {
		t.Errorf("the backend's comment: %v, %v", c, err)
	}
	if p, _, err := e.blog.PostAs(t.Context(), "ann", "1", murmursdk.Everyone("a badword")); err != nil || p.GetContent().GetText() != "a badword" {
		t.Errorf("in an app without word lists: %v, %v", p, err)
	}
	write("otherword\n")
	// The replica that saved it has it at once.
	if p, _, err := e.shop.PostAs(t.Context(), "official", "1", murmursdk.Everyone("badword otherword")); err != nil || p.GetContent().GetText() != "badword *********" {
		t.Errorf("the new list: %v, %v", p, err)
	}

	replicas := []murmurv1.FeedServiceClient{e.env, other}
	limited := func(what string, max int, fn func(c murmurv1.FeedServiceClient, i int) error) {
		t.Helper()
		var got []string
		for i := range max + 2 {
			got = append(got, reason(fn(replicas[i%2], i)))
		}
		want := append(make([]string, max), "MURMUR_RATE_LIMITED", "MURMUR_RATE_LIMITED")
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q", what, got)
		}
	}
	limited("posts", 5, func(c murmurv1.FeedServiceClient, i int) error {
		_, err := c.CreatePost(e.as("cy"), &murmurv1.CreatePostRequest{RequestId: fmt.Sprint(i), Content: murmursdk.Everyone("x")})
		return err
	})
	// The retry of a request that was served does not count.
	if resp, err := other.CreatePost(e.as("cy"), &murmurv1.CreatePostRequest{RequestId: "0", Content: murmursdk.Everyone("x")}); err != nil || !resp.GetDuplicate() {
		t.Errorf("a retry: %v, %v", resp, err)
	}
	limited("comments", 2, func(c murmurv1.FeedServiceClient, i int) error {
		_, err := c.AddComment(e.as("cy"), &murmurv1.AddCommentRequest{PostId: post, RequestId: fmt.Sprint(i), Text: "x"})
		return err
	})
	limited("reactions", 3, func(c murmurv1.FeedServiceClient, _ int) error {
		_, err := c.AddReaction(e.as("cy"), &murmurv1.AddReactionRequest{PostId: post, Reaction: "like"})
		return err
	})
	limited("subscriptions", 1, func(c murmurv1.FeedServiceClient, _ int) error {
		_, err := c.Subscribe(e.as("cy"), &murmurv1.SubscribeRequest{UserId: "ann"})
		return err
	})
	if _, err := e.CreatePost(e.as("dee"), &murmurv1.CreatePostRequest{RequestId: "1", Content: murmursdk.Everyone("x")}); err != nil {
		t.Errorf("someone else: %v", err)
	}
	if _, _, err := e.shop.PostAs(t.Context(), "cy", "0", murmursdk.Everyone("x")); err != nil {
		t.Errorf("the backend: %v", err)
	}

	if metrics, err := e.metrics(); err != nil || !strings.Contains(metrics, `resil_policy="murmur.posts"`) {
		t.Errorf("the limits are not in the metrics: %v", err)
	}

	if err := os.WriteFile(words, []byte("otherword\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	reject := startWith(t, settings{app: fmt.Sprintf(`filter = { mode = "reject", words = [%q] }`+"\n"+noLimits, words)})
	_, err = reject.CreatePost(reject.as("ann"), &murmurv1.CreatePostRequest{RequestId: "1", Content: murmursdk.Everyone("o-t-h-e-r-w-o-r-d")})
	reject.expect("a listed word", err, "MURMUR_CONTENT_REJECTED")
	_, err = reject.AddComment(reject.as("ann"), &murmurv1.AddCommentRequest{PostId: reject.post("ann", murmursdk.Everyone("x")), RequestId: "1", Text: "otherword"})
	reject.expect("a listed word in a comment", err, "MURMUR_CONTENT_REJECTED")
}

// A murmur that starts late, or lost what it was told, is brought up to date
// by sending it everything again, whatever it has.
func TestResync(t *testing.T) {
	t.Parallel()
	e := startWith(t, settings{})
	// What the app knows, each with the version of its row; blog's backend
	// writes the subscriptions.
	audiences := map[string][]string{"friends:ann": {"bo", "dee"}, "team": {"ann", "cy"}}
	resync := func() {
		t.Helper()
		for name, members := range audiences {
			if _, err := e.blog.PutAudience(t.Context(), name, murmursdk.Settings{Posting: murmursdk.PostingMembers}, 20); err != nil {
				t.Fatal(err)
			}
			if _, err := e.blog.ReplaceMembers(t.Context(), name, 20, members); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := e.blog.DeleteAudience(t.Context(), "gone", 20); err != nil {
			t.Fatal(err)
		}
		if _, err := e.blog.SetHiddenPairs(t.Context(), murmursdk.HiddenPair{UserID: "ann", PeerID: "cy", Hidden: true, Revision: 9}, murmursdk.HiddenPair{UserID: "ann", PeerID: "bo", Revision: 12}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.blog.SetSubscriptions(t.Context(), murmursdk.Subscription{Subscriber: "bo", Author: "ann", Subscribed: true, Revision: 3},
			murmursdk.Subscription{Subscriber: "dee", Author: "ann", Revision: 8}); err != nil {
			t.Fatal(err)
		}
	}
	// What it was told before the events were lost.
	if _, err := e.blog.ReplaceMembers(t.Context(), "friends:ann", 5, []string{"bo", "eve"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.blog.ReplaceMembers(t.Context(), "gone", 5, []string{"dee"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.blog.SetHiddenPairs(t.Context(), murmursdk.HiddenPair{UserID: "ann", PeerID: "bo", Hidden: true, Revision: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.blog.SetSubscriptions(t.Context(), murmursdk.Subscription{Subscriber: "dee", Author: "ann", Subscribed: true, Revision: 1}); err != nil {
		t.Fatal(err)
	}
	for i, c := range []*murmurv1.PostContent{murmursdk.Everyone("1"), murmursdk.ToAudiences("2", "friends:ann"), murmursdk.ToAudiences("3", "gone")} {
		if _, _, err := e.blog.PostAs(t.Context(), "ann", fmt.Sprint(i), c); err != nil {
			t.Fatal(err)
		}
	}
	sees := func() string {
		t.Helper()
		var b bytes.Buffer
		for _, who := range []string{"bo", "cy", "dee", "eve"} {
			fmt.Fprintf(&b, "%s %d %d; ", who, len(e.list(e.in(blog, who), 9, &murmurv1.ListPostsRequest{})), len(e.list(e.in(blog, who), 9, &murmurv1.ListPostsRequest{Following: true})))
		}
		return strings.TrimSpace(b.String())
	}
	if got := sees(); got != "bo 0 0; cy 1 0; dee 2 2; eve 2 0;" {
		t.Errorf("before: %s", got)
	}
	const want = "bo 2 2; cy 0 0; dee 2 0; eve 1 0;"
	for range 2 {
		resync()
		if got := sees(); got != want {
			t.Errorf("after: %s, want %s", got, want)
		}
	}
	// What was on its way all the while comes late, and changes nothing.
	o, err := e.blog.SetMemberships(t.Context(), murmursdk.Membership{Audience: "friends:ann", UserID: "eve", Member: true, Revision: 6}, murmursdk.Membership{Audience: "gone", UserID: "eve", Member: true, Revision: 6})
	if err != nil || !slices.Equal(o, []murmursdk.Outcome{murmursdk.Stale, murmursdk.Stale}) {
		t.Errorf("late: %v, %v", o, err)
	}
	if got := sees(); got != want {
		t.Errorf("after the late ones: %s", got)
	}
}
