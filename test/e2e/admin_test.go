//go:build integration

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	adminv1 "github.com/luminyra/murmur/api/gen/go/murmur/admin/v1"
	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/murmur/event"
	murmursdk "github.com/luminyra/murmur/sdk/go"
	"github.com/luminyra/seal"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	consoleApp    = "console"
	consoleOrigin = "https://console.test"
	withConsole   = `
[console]
app = "console"
cors_origins = ["https://console.test"]
`
	withReports = noLimits + "\n" + `reports = { enabled = true, kinds = ["spam", "abuse", "other"] }`

	live, deletedState, takenDown = adminv1.State_STATE_LIVE, adminv1.State_STATE_DELETED, adminv1.State_STATE_TAKEN_DOWN
	shown, untilOpened            = adminv1.Withheld_WITHHELD_UNSPECIFIED, adminv1.Withheld_WITHHELD_UNTIL_OPENED
	notReported, wasDeleted       = adminv1.Withheld_WITHHELD_NOT_REPORTED, adminv1.Withheld_WITHHELD_DELETED
	needsAdmin                    = adminv1.Withheld_WITHHELD_NEEDS_ADMIN
	dismissed, resolvedDown       = adminv1.Resolution_RESOLUTION_DISMISSED, adminv1.Resolution_RESOLUTION_TAKEN_DOWN
)

func (e *env) dial() *grpc.ClientConn {
	e.t.Helper()
	conn, err := grpc.NewClient(e.addrs["grpc"].String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { _ = conn.Close() })
	return conn
}

// operator is an access token of the console's app, as ward issues it.
func (e *env) operator(user string, roles ...string) string {
	e.t.Helper()
	tok, err := e.signer.Sign(context.Background(), seal.Token{Subject: user, Audience: []string{consoleApp}, TTL: time.Hour, Extra: map[string]any{
		"sid": "s-" + user, "roles": roles, "preferred_username": "name-of-" + user,
	}})
	if err != nil {
		e.t.Fatal(err)
	}
	return tok
}

// desk is the console with an admin, root, and a viewer, eve.
type desk struct {
	*env
	adminv1.AdminServiceClient
	admin, viewer context.Context
	// setter may change the settings, and nothing else.
	setter context.Context
}

func openDesk(t *testing.T, with settings) *desk {
	t.Helper()
	with.more = withConsole + with.more
	e := startWith(t, with)
	as := func(token string) context.Context {
		return metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+token)
	}
	return &desk{e, adminv1.NewAdminServiceClient(e.dial()), as(e.operator("root", "murmur.admin")), as(e.operator("eve", "murmur.viewer")), as(e.operator("sam", "murmur.settings"))}
}

func must[T any](t testing.TB) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// records counts the audit events of an action about a resource.
func (d *desk) records(actor, action, id string) int {
	d.t.Helper()
	return d.count("SELECT count(*) FROM murmur_audit WHERE stream = 'shop' AND actor_id = $1 AND action = $2 AND resource_id = $3", actor, action, id)
}

func (d *desk) report(user, post, comment, kind string) (string, bool, error) {
	d.t.Helper()
	if comment != "" {
		r, err := d.ReportComment(d.as(user), &murmurv1.ReportCommentRequest{PostId: post, Id: comment, Kind: kind, Note: "note of " + user})
		return r.GetReport().GetId(), r.GetDuplicate(), err
	}
	r, err := d.ReportPost(d.as(user), &murmurv1.ReportPostRequest{PostId: post, Kind: kind, Note: "note of " + user})
	return r.GetReport().GetId(), r.GetDuplicate(), err
}

// told returns the events of a type that the app's webhook got about id.
func (d *desk) told(typ event.Type, id string) []told {
	var out []told
	for _, x := range d.hook.all() {
		if x.typ == string(typ) && strings.Contains(x.body, id) {
			out = append(out, x)
		}
	}
	return out
}

// Every method of AdminService as everyone who might try it, and the other
// services with an operator's token.
func TestAdminAccess(t *testing.T) {
	t.Parallel()
	e := startWith(t, settings{more: withConsole})
	conn := e.dial()
	code := func(headers map[string]string, method string) codes.Code {
		// An empty request suits every method: what it lacks comes after the
		// caller is let in.
		return status.Code(conn.Invoke(metadata.NewOutgoingContext(t.Context(), metadata.New(headers)), method, &emptypb.Empty{}, &emptypb.Empty{}))
	}
	admin, viewer := bearer(e.operator("root", "murmur.admin")), bearer(e.operator("eve", "murmur.viewer"))
	setter := bearer(e.operator("sam", "murmur.settings"))
	changes := []string{"TakeDownPost", "TakeDownComment", "SettleCase", "SettleAppeal"}
	sets := []string{"CreateApp", "UpdateApp", "SetWardKey", "DeleteApp", "CreateAppKey", "RevokeAppKey", "SaveWebhook", "DeleteWebhook", "SaveWordList"}
	seen := 0
	for _, m := range adminv1.AdminService_ServiceDesc.Methods {
		method := "/" + adminv1.AdminService_ServiceDesc.ServiceName + "/" + m.MethodName
		for who, headers := range map[string]map[string]string{
			"no one": nil, "a backend": bearer(shopKey), "a user": bearer(e.token(shop, "root")), "nonsense": bearer("x.y.z"),
			"a gateway's user": signed(t, shop, "root"), "a gateway's operator": signed(t, consoleApp, "root"),
		} {
			if got := code(headers, method); got != codes.Unauthenticated {
				t.Errorf("%s as %s: %s", m.MethodName, who, got)
			}
		}
		for who, token := range map[string]string{
			"no role": e.operator("mallory"), "another role": e.operator("mallory", "admin", "bell.admin"),
			"a machine": e.operator("machine_0b6f0e7a-6c1d-4d6e-9c51-2f0a3b1c4d5e", "murmur.admin"),
		} {
			if got := code(bearer(token), method); got != codes.PermissionDenied {
				t.Errorf("%s with %s: %s", m.MethodName, who, got)
			}
		}
		denied := code(viewer, method) == codes.PermissionDenied
		if denied != slices.Contains(append(changes, sets...), m.MethodName) {
			t.Errorf("%s as a viewer: denied %v", m.MethodName, denied)
		}
		if denied {
			seen++
		}
		for who, x := range map[string]struct {
			headers map[string]string
			not     []string
		}{"an admin": {admin, sets}, "one who changes settings": {setter, changes}} {
			got := code(x.headers, method)
			if slices.Contains(x.not, m.MethodName) {
				if got != codes.PermissionDenied {
					t.Errorf("%s as %s: %s", m.MethodName, who, got)
				}
			} else if !slices.Contains([]codes.Code{codes.OK, codes.NotFound, codes.InvalidArgument}, got) {
				t.Errorf("%s as %s: %s", m.MethodName, who, got)
			}
		}
	}
	if seen != len(changes)+len(sets) {
		t.Errorf("%d methods change something, not %d", seen, len(changes)+len(sets))
	}
	for _, method := range []string{"/murmur.v1.FeedService/ListPosts", "/murmur.v1.BackendService/GetPost"} {
		if got := code(admin, method); got != codes.Unauthenticated {
			t.Errorf("%s as an operator: %s", method, got)
		}
	}

	if c, me := e.call(http.MethodGet, "/v1/admin/operator", viewer, nil); c != 200 || me["userId"] != "eve" || me["name"] != "name-of-eve" || me["admin"] == true {
		t.Errorf("operator: %d %v", c, me)
	}
	if c, out := e.call(http.MethodGet, "/v1/admin/apps", viewer, nil); c != 200 || len(out["apps"].([]any)) != 2 || out["apps"].([]any)[0].(map[string]any)["name"] != "blog" || out["apps"].([]any)[1].(map[string]any)["name"] != "Shop" {
		t.Errorf("apps: %d %v", c, out)
	}

	// Only pages of the configured origin may call it, and only it.
	send := func(method, path string, headers map[string]string, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, "http://"+e.addrs["http"].String()+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin")
	}
	preflight := func(origin, path string) (int, string) {
		return send(http.MethodOptions, path, map[string]string{
			"Origin": origin, "Access-Control-Request-Method": "POST", "Access-Control-Request-Headers": "authorization,content-type",
		}, "")
	}
	const takeDown = "/v1/admin/apps/shop/posts/x:takeDown"
	if c, allowed := preflight(consoleOrigin, takeDown); c != 204 || allowed != consoleOrigin {
		t.Errorf("preflight: %d %q", c, allowed)
	}
	for _, x := range [][2]string{{"https://evil.test", takeDown}, {consoleOrigin, "/v1/feed/posts"}} {
		if c, allowed := preflight(x[0], x[1]); c < 400 || allowed != "" {
			t.Errorf("preflight of %v: %d %q", x, c, allowed)
		}
	}
	for origin, want := range map[string]int{consoleOrigin: http.StatusNotFound, "https://evil.test": http.StatusForbidden} {
		if c, _ := send(http.MethodPost, takeDown, map[string]string{
			"Origin": origin, "Sec-Fetch-Site": "cross-site", "Content-Type": "application/json", "Authorization": admin["Authorization"],
		}, `{"reason": "x"}`); c != want {
			t.Errorf("a change from %s: %d, want %d", origin, c, want)
		}
	}
}

// Without console.app there is no AdminService, and without reports nobody
// reports.
func TestAdminOff(t *testing.T) {
	t.Parallel()
	e := start(t)
	token := e.operator("root", "murmur.admin")
	ctx := metadata.AppendToOutgoingContext(t.Context(), "authorization", "Bearer "+token)
	if _, err := adminv1.NewAdminServiceClient(e.dial()).GetOperator(ctx, &adminv1.GetOperatorRequest{}); err == nil {
		t.Error("served without a console")
	}
	if c, _ := e.call(http.MethodGet, "/v1/admin/operator", bearer(token), nil); c != http.StatusNotFound {
		t.Errorf("HTTP: %d", c)
	}
	if c := e.mcpStatus(token); c != http.StatusNotFound {
		t.Errorf("MCP: %d", c)
	}
	_, err := e.ReportPost(e.as("bo"), &murmurv1.ReportPostRequest{PostId: e.post("ann", murmursdk.Everyone("x")), Kind: "spam"})
	e.expect("a report where they are off", err, "MURMUR_REPORTS_OFF")
}

// Lists by author, audience, day and state, in pages; what they withhold;
// and what opening something leaves in the audit log.
func TestAdminPosts(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{app: withReports})
	d.members("team", 1, "ann", "bo")
	must[murmursdk.Outcome](t)(d.shop.PutAudience(t.Context(), "team", murmursdk.Settings{Posting: murmursdk.PostingMembers}, 1))
	long := strings.Repeat("ß", 300)
	public := d.post("ann", &murmurv1.PostContent{Text: long, Attachments: []*murmurv1.Attachment{{Key: "ann/1.webp", ContentType: "image/webp"}}})
	private := d.post("ann", &murmurv1.PostContent{
		Text: secretText, Place: secretText, Tags: []string{secretText}, Refs: []*murmurv1.Ref{{Kind: "event", Id: "7", Title: secretText}},
		Attributes: map[string]string{"k": secretText}, Attachments: []*murmurv1.Attachment{{Key: "ann/" + secretText, ContentType: "image/webp"}},
		Visibility: forAudiences, Audiences: []string{"team"},
	})
	own := d.post("bo", &murmurv1.PostContent{Text: secretText, Visibility: murmurv1.Visibility_VISIBILITY_AUTHOR})
	gone := d.post("bo", murmursdk.Everyone("gone"))
	down := d.post("bo", murmursdk.Everyone("down"))
	onPublic := d.comment("bo", public, "")
	onPrivate := d.comment("bo", private, "")
	reply := d.comment("ann", private, onPrivate)
	goneComment := d.comment("bo", public, "")
	for _, r := range []string{"like", "keep"} {
		must[*murmurv1.ReactionSummary](t)(d.AddReaction(d.as("bo"), &murmurv1.AddReactionRequest{PostId: public, Reaction: r}))
	}
	must[*murmurv1.DeletePostResponse](t)(d.DeletePost(d.as("bo"), &murmurv1.DeletePostRequest{Id: gone}))
	must[*murmurv1.DeleteCommentResponse](t)(d.DeleteComment(d.as("ann"), &murmurv1.DeleteCommentRequest{PostId: public, Id: goneComment}))
	if err := d.shop.DeletePost(t.Context(), down, "rule 1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.blog.PostAs(t.Context(), "ann", "1", murmursdk.Everyone("elsewhere")); err != nil {
		t.Fatal(err)
	}

	posts := func(size int32, r *adminv1.ListPostsRequest) []string {
		t.Helper()
		r.AppId, r.PageSize, r.PageToken = shop, size, ""
		var ids []string
		for {
			page := must[*adminv1.ListPostsResponse](t)(d.ListPosts(d.viewer, r))
			if len(page.GetPosts()) > int(size) {
				t.Fatalf("a page of %d", len(page.GetPosts()))
			}
			for _, p := range page.GetPosts() {
				ids = append(ids, p.GetId())
			}
			if r.PageToken = page.GetNextPageToken(); r.PageToken == "" {
				return ids
			}
		}
	}
	comments := func(size int32, r *adminv1.ListCommentsRequest) []string {
		t.Helper()
		r.AppId, r.PageSize, r.PageToken = shop, size, ""
		var ids []string
		for {
			page := must[*adminv1.ListCommentsResponse](t)(d.ListComments(d.viewer, r))
			for _, c := range page.GetComments() {
				ids = append(ids, c.GetId())
			}
			if r.PageToken = page.GetNextPageToken(); r.PageToken == "" {
				return ids
			}
		}
	}
	today := timestamppb.New(time.Now().UTC().Truncate(24 * time.Hour))
	tomorrow := timestamppb.New(today.AsTime().Add(48 * time.Hour))
	for size := range int32(4) {
		size++
		for name, x := range map[string]struct {
			r    *adminv1.ListPostsRequest
			want []string
		}{
			"all":                  {&adminv1.ListPostsRequest{}, []string{own, private, public}},
			"an author's":          {&adminv1.ListPostsRequest{Author: "ann"}, []string{private, public}},
			"an audience's":        {&adminv1.ListPostsRequest{Audience: "team"}, []string{private}},
			"an author's for it":   {&adminv1.ListPostsRequest{Audience: "team", Author: "ann"}, []string{private}},
			"another's for it":     {&adminv1.ListPostsRequest{Audience: "team", Author: "bo"}, nil},
			"no audience":          {&adminv1.ListPostsRequest{Audience: "none"}, nil},
			"deleted":              {&adminv1.ListPostsRequest{State: deletedState}, []string{gone}},
			"taken down":           {&adminv1.ListPostsRequest{State: takenDown}, []string{down}},
			"taken down of ann":    {&adminv1.ListPostsRequest{State: takenDown, Author: "ann"}, nil},
			"taken down of bo":     {&adminv1.ListPostsRequest{State: takenDown, Author: "bo"}, []string{down}},
			"taken down for it":    {&adminv1.ListPostsRequest{State: takenDown, Audience: "team"}, nil},
			"since":                {&adminv1.ListPostsRequest{Since: tomorrow}, nil},
			"until":                {&adminv1.ListPostsRequest{Until: today}, nil},
			"between, an author's": {&adminv1.ListPostsRequest{Since: today, Until: tomorrow, Author: "ann"}, []string{private, public}},
		} {
			if got := posts(size, x.r); !slices.Equal(got, x.want) {
				t.Errorf("posts, %s, by %d: %v, want %v", name, size, got, x.want)
			}
		}
		for name, x := range map[string]struct {
			r    *adminv1.ListCommentsRequest
			want []string
		}{
			"all":           {&adminv1.ListCommentsRequest{}, []string{reply, onPrivate, onPublic}},
			"an author's":   {&adminv1.ListCommentsRequest{Author: "bo"}, []string{onPrivate, onPublic}},
			"an audience's": {&adminv1.ListCommentsRequest{Audience: "team"}, []string{reply, onPrivate}},
			"both":          {&adminv1.ListCommentsRequest{Audience: "team", Author: "ann"}, []string{reply}},
			"deleted":       {&adminv1.ListCommentsRequest{State: deletedState}, []string{goneComment}},
			"deleted of":    {&adminv1.ListCommentsRequest{State: deletedState, Author: "ann"}, nil},
			"taken down":    {&adminv1.ListCommentsRequest{State: takenDown}, nil},
			"until":         {&adminv1.ListCommentsRequest{Until: today}, nil},
		} {
			if got := comments(size, x.r); !slices.Equal(got, x.want) {
				t.Errorf("comments, %s, by %d: %v, want %v", name, size, got, x.want)
			}
		}
	}

	// A list shows the start of what is for everyone, and nothing of the rest.
	readers := map[string]struct {
		ctx context.Context
		why adminv1.Withheld
	}{"root": {d.admin, untilOpened}, "eve": {d.viewer, needsAdmin}}
	for who, reader := range readers {
		page := must[*adminv1.ListPostsResponse](t)(d.ListPosts(reader.ctx, &adminv1.ListPostsRequest{AppId: shop}))
		if strings.Contains(page.String(), secretText) {
			t.Errorf("a list shows %s what is not for everyone: %v", who, page)
		}
		for _, p := range page.GetPosts() {
			c := p.GetContent()
			switch p.GetId() {
			case public:
				if p.GetWithheld() != shown || !p.GetTextCut() || c.GetText() != strings.Repeat("ß", 280) || p.GetCommentCount() != 1 || p.GetState() != live ||
					len(p.GetReactions()) != 1 || p.GetReactions()[0].GetCount() != 1 {
					t.Errorf("a public post: %v", p)
				}
			case private:
				if p.GetWithheld() != reader.why || c.GetAttachments()[0].GetContentType() != "image/webp" || c.GetRefs()[0].GetId() != "7" || !slices.Equal(c.GetAudiences(), []string{"team"}) {
					t.Errorf("a post for an audience: %v", p)
				}
			}
		}
		list := must[*adminv1.ListCommentsResponse](t)(d.ListComments(reader.ctx, &adminv1.ListCommentsRequest{AppId: shop, Audience: "team"}))
		if c := list.GetComments()[0]; c.GetText() != "" || c.GetWithheld() != reader.why || c.GetVisibility() != forAudiences || c.GetReplyTo() != onPrivate || c.GetPostAuthor() != "ann" {
			t.Errorf("a comment on it: %v", c)
		}
	}
	if n := d.count("SELECT count(*) FROM murmur_audit WHERE action LIKE '%.read%'"); n != 0 {
		t.Errorf("lists left %d records", n)
	}

	// Opening shows it to an admin, and is recorded unless it is for
	// everyone. A viewer opens only what is for everyone; of the rest they get
	// what the list has, and nothing is recorded.
	open := func(ctx context.Context, id string) *adminv1.Post {
		t.Helper()
		return must[*adminv1.Post](t)(d.GetPost(ctx, &adminv1.GetPostRequest{AppId: shop, Id: id}))
	}
	for who, reader := range readers {
		if p := open(reader.ctx, public); p.GetContent().GetText() != long || p.GetTextCut() || p.GetContent().GetAttachments()[0].GetKey() != "ann/1.webp" || d.records(who, "post.read", public) != 0 {
			t.Errorf("%s opened a public post: %v", who, p)
		}
		if p := open(reader.ctx, down); p.GetWithheld() != wasDeleted || p.GetState() != takenDown || p.GetDeletion().GetActor() != adminv1.Actor_ACTOR_BACKEND || p.GetDeletion().GetReason() != "rule 1" {
			t.Errorf("%s opened what was taken down: %v", who, p)
		}
		if p := open(reader.ctx, gone); p.GetState() != deletedState || p.GetDeletion().GetActor() != adminv1.Actor_ACTOR_AUTHOR || p.GetDeletion().GetTime() == nil {
			t.Errorf("%s opened what was deleted: %v", who, p)
		}
		for id, private := range map[string]bool{onPublic: false, onPrivate: true} {
			c := must[*adminv1.Comment](t)(d.GetComment(reader.ctx, &adminv1.GetCommentRequest{AppId: shop, Id: id}))
			text, why, records := "a comment", shown, 0
			if private && who == "eve" {
				text, why = "", needsAdmin
			} else if private {
				records = 1
			}
			if c.GetText() != text || c.GetWithheld() != why || c.GetPostAuthor() != "ann" || d.records(who, "comment.read", id) != records {
				t.Errorf("%s opened a comment: %v", who, c)
			}
		}
		for id, want := range map[string]int{public: 1, private: 2, gone: 0} {
			r, n := &adminv1.ListPostCommentsRequest{AppId: shop, PostId: id, PageSize: 1}, 0
			text, why, records := "a comment", shown, 0
			if id == private && who == "eve" {
				text, why = "", needsAdmin
			} else if id == private {
				records = 2 // one of each page
			}
			for {
				l := must[*adminv1.ListPostCommentsResponse](t)(d.ListPostComments(reader.ctx, r))
				for _, c := range l.GetComments() {
					if n++; c.GetText() != text || c.GetWithheld() != why {
						t.Errorf("a comment on %s for %s: %v", id, who, c)
					}
				}
				if r.PageToken = l.GetNextPageToken(); r.PageToken == "" {
					break
				}
			}
			if got := d.records(who, "post.read_comments", id); got != records || n != want {
				t.Errorf("%s: %d comments, %d records", who, n, got)
			}
		}
	}
	for _, id := range []string{private, own} {
		if p := open(d.admin, id); p.GetContent().GetText() != secretText || p.GetWithheld() != shown || d.records("root", "post.read", id) != 1 {
			t.Errorf("an admin opened a private post: %v", p)
		}
		p := open(d.viewer, id)
		if p.GetWithheld() != needsAdmin || strings.Contains(p.String(), secretText) || p.GetAuthor() == "" || p.GetContent().GetVisibility() == 0 {
			t.Errorf("a viewer opened a private post: %v", p)
		}
	}
	if n := d.count("SELECT count(*) FROM murmur_audit WHERE actor_id = 'eve'"); n != 0 {
		t.Errorf("%d records of a viewer", n)
	}
	if n := d.count("SELECT count(*) FROM murmur_audit WHERE attrs::text LIKE '%' || $1 || '%'", secretText); n != 0 {
		t.Error("the audit log has what someone wrote")
	}

	for what, err := range map[string]error{
		"another app's post": func() error {
			_, err := d.GetPost(d.viewer, &adminv1.GetPostRequest{AppId: blog, Id: public})
			return err
		}(),
		"an unserved app": func() error {
			_, err := d.ListPosts(d.viewer, &adminv1.ListPostsRequest{AppId: "none"})
			return err
		}(),
		"no such comment": func() error {
			_, err := d.GetComment(d.viewer, &adminv1.GetCommentRequest{AppId: shop, Id: "none"})
			return err
		}(),
	} {
		d.expect(what, err, notFound)
	}
	_, err := d.ListPosts(d.viewer, &adminv1.ListPostsRequest{AppId: shop, PageToken: "x"})
	d.expect("a wrong token", err, "MURMUR_INVALID_PAGE_TOKEN")
	_, err = d.ListPosts(d.viewer, &adminv1.ListPostsRequest{AppId: shop, Since: tomorrow, Until: today})
	d.expect("days the wrong way", err, "MURMUR_INVALID_ARGUMENT")
	_, err = d.ListComments(d.viewer, &adminv1.ListCommentsRequest{AppId: shop, State: 9})
	d.expect("no such state", err, "MURMUR_INVALID_ARGUMENT")
}

// With read_posts = "reported", operators read what was reported alone.
func TestReadReported(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{app: withReports, more: `read_posts = "reported"`})
	if l := must[*adminv1.ListAppsResponse](t)(d.ListApps(d.viewer, &adminv1.ListAppsRequest{})); !l.GetReportedOnly() || len(l.GetApps()[1].GetReportKinds()) != 3 || l.GetApps()[0].GetReportsEnabled() {
		t.Errorf("apps: %v", l)
	}
	post := d.post("ann", murmursdk.Everyone(secretText))
	first, second := d.comment("bo", post, ""), d.comment("cy", post, "")
	read := func(want adminv1.Withheld) {
		t.Helper()
		p := must[*adminv1.Post](t)(d.GetPost(d.admin, &adminv1.GetPostRequest{AppId: shop, Id: post}))
		l := must[*adminv1.ListPostsResponse](t)(d.ListPosts(d.admin, &adminv1.ListPostsRequest{AppId: shop}))
		listed := slices.IndexFunc(l.GetPosts(), func(x *adminv1.Post) bool { return x.GetId() == post })
		for _, x := range []*adminv1.Post{p, l.GetPosts()[listed]} {
			if x.GetWithheld() != want || (x.GetContent().GetText() == secretText) != (want == shown) || x.GetAuthor() != "ann" || x.GetCommentCount() != 2 {
				t.Errorf("want %s: %v", want, x)
			}
		}
	}
	read(notReported)
	if _, _, err := d.report("cy", post, first, "abuse"); err != nil {
		t.Fatal(err)
	}
	read(notReported) // the comment was, not the post
	l := must[*adminv1.ListPostCommentsResponse](t)(d.ListPostComments(d.admin, &adminv1.ListPostCommentsRequest{AppId: shop, PostId: post}))
	if c := l.GetComments(); c[0].GetId() != first || c[0].GetText() != "a comment" || c[1].GetId() != second || c[1].GetText() != "" || c[1].GetWithheld() != notReported {
		t.Errorf("comments: %v", l)
	}
	if _, _, err := d.report("cy", post, "", "abuse"); err != nil {
		t.Fatal(err)
	}
	read(shown)
	// A private one still needs an admin, whose look at what is not shown is
	// recorded too; the viewer's is not.
	d.members("team", 1, "ann", "bo")
	private := must[*murmurv1.BackendServiceCreatePostResponse](t)(d.shop.Backend.CreatePost(t.Context(), &murmurv1.BackendServiceCreatePostRequest{
		Author: "ann", RequestId: "private", Content: murmursdk.ToAudiences(secretText, "team"),
	})).GetPost().GetId()
	for i, want := range []map[string]adminv1.Withheld{{"root": notReported, "eve": notReported}, {"root": shown, "eve": needsAdmin}} {
		if i == 1 {
			if _, _, err := d.report("bo", private, "", "abuse"); err != nil {
				t.Fatal(err)
			}
		}
		for who, ctx := range map[string]context.Context{"root": d.admin, "eve": d.viewer} {
			p := must[*adminv1.Post](t)(d.GetPost(ctx, &adminv1.GetPostRequest{AppId: shop, Id: private}))
			if p.GetWithheld() != want[who] || (p.GetContent().GetText() == "") != (want[who] != shown) {
				t.Errorf("a private post, reported %d times, for %s: %v", i, who, p)
			}
		}
	}
	if a, b := d.records("root", "post.read", private), d.records("eve", "post.read", private); a != 2 || b != 0 {
		t.Errorf("%d and %d records", a, b)
	}
	// Settling it does not take it from sight.
	c := must[*adminv1.ListCasesResponse](t)(d.ListCases(d.admin, &adminv1.ListCasesRequest{AppId: shop})).GetCases()[1]
	must[*adminv1.Case](t)(d.SettleCase(d.admin, &adminv1.SettleCaseRequest{AppId: shop, Id: c.GetId(), Resolution: dismissed}))
	read(shown)
}

// An operator takes down as the backend does, events and all, under their
// own name.
func TestAdminTakeDown(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{app: withReports})
	post, kept := d.post("ann", murmursdk.Everyone("text")), d.post("ann", murmursdk.Everyone("text"))
	comment := d.comment("bo", kept, "")
	if _, _, err := d.report("cy", post, "", "spam"); err != nil {
		t.Fatal(err)
	}
	for _, reason := range []string{"", " ", strings.Repeat("x", 501)} {
		_, err := d.TakeDownPost(d.admin, &adminv1.TakeDownPostRequest{AppId: shop, Id: post, Reason: reason})
		d.expect("a bad reason", err, "MURMUR_INVALID_ARGUMENT")
	}
	_, err := d.TakeDownPost(d.viewer, &adminv1.TakeDownPostRequest{AppId: shop, Id: post, Reason: "x"})
	d.expect("a viewer", err, "MURMUR_FORBIDDEN")
	_, err = d.TakeDownPost(d.admin, &adminv1.TakeDownPostRequest{AppId: blog, Id: post, Reason: "x"})
	d.expect("in another app", err, notFound)
	for range 2 {
		p := must[*adminv1.Post](t)(d.TakeDownPost(d.admin, &adminv1.TakeDownPostRequest{AppId: shop, Id: post, Reason: "rule 3"}))
		if p.GetState() != takenDown || p.GetDeletion().GetActor() != adminv1.Actor_ACTOR_OPERATOR || p.GetDeletion().GetReason() != "rule 3" || p.GetOpenCaseId() != "" {
			t.Errorf("taken down: %v", p)
		}
		c := must[*adminv1.Comment](t)(d.TakeDownComment(d.admin, &adminv1.TakeDownCommentRequest{AppId: shop, Id: comment, Reason: "rule 4"}))
		if c.GetState() != takenDown || c.GetDeletion().GetActor() != adminv1.Actor_ACTOR_OPERATOR {
			t.Errorf("taken down: %v", c)
		}
	}
	_, err = d.env.GetPost(d.as("ann"), &murmurv1.GetPostRequest{Id: post})
	d.expect("its author reads it", err, notFound)
	if p := must[*murmurv1.Post](t)(d.env.GetPost(d.as("ann"), &murmurv1.GetPostRequest{Id: kept})); p.GetCommentCount() != 0 {
		t.Errorf("the count of comments: %v", p)
	}
	if a, b := d.records("root", "post.delete", post), d.records("root", "comment.delete", comment); a != 1 || b != 1 {
		t.Errorf("%d and %d records", a, b)
	}
	if n := d.count("SELECT count(*) FROM murmur_audit WHERE actor_kind = 'user' AND client_ip <> '' AND reason = 'rule 3'"); n != 2 { // the post and its case
		t.Errorf("%d records of rule 3", n)
	}
	d.eventually("the events", func() bool {
		return len(d.told(event.PostDeleted, post)) == 1 && len(d.told(event.CommentDeleted, comment)) == 1 && len(d.told(event.ReportSettled, post)) == 1
	})
	var p event.PostData
	if err := json.Unmarshal([]byte(d.told(event.PostDeleted, post)[0].body), &p); err != nil || p.DeletedBy != event.ByBackend || !p.Operator || p.Reason != "rule 3" || p.AuthorID != "ann" {
		t.Errorf("post.deleted: %+v, %v", p, err)
	}
	var c event.CommentData
	if err := json.Unmarshal([]byte(d.told(event.CommentDeleted, comment)[0].body), &c); err != nil || c.DeletedBy != event.ByBackend || !c.Operator {
		t.Errorf("comment.deleted: %+v, %v", c, err)
	}
}

// Users report what they see, once while it is open; operators find the
// reports by what they are about, and settle all of them at once.
func TestReports(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{app: withReports})
	d.members("team", 1, "ann", "bo", "cy")
	must[murmursdk.Outcome](t)(d.shop.PutAudience(t.Context(), "team", murmursdk.Settings{Posting: murmursdk.PostingMembers}, 1))
	d.hide("ann", "hal", 1, true)
	public := d.post("ann", murmursdk.Everyone("public text"))
	private := d.post("ann", &murmurv1.PostContent{Text: secretText, Visibility: forAudiences, Audiences: []string{"team"}})
	comment := d.comment("bo", private, "")

	id, duplicate, err := d.report("bo", public, "", "spam")
	if err != nil || duplicate || !strings.HasPrefix(id, "rpt_") {
		t.Fatal(id, duplicate, err)
	}
	if again, duplicate, err := d.report("bo", public, "", "abuse"); err != nil || !duplicate || again != id {
		t.Errorf("again: %s %v %v", again, duplicate, err)
	}
	for what, x := range map[string]struct{ user, post, comment, kind, want string }{
		"a kind that is none":       {"cy", public, "", "boring", "MURMUR_INVALID_ARGUMENT"},
		"who is not in it":          {"dee", private, "", "spam", notFound},
		"a comment out of sight":    {"dee", private, comment, "spam", notFound},
		"who is hidden from ann":    {"hal", public, "", "spam", notFound},
		"a comment of another post": {"cy", public, comment, "spam", notFound},
		"nothing":                   {"cy", "none", "", "spam", notFound},
	} {
		_, _, err := d.report(x.user, x.post, x.comment, x.kind)
		d.expect(what, err, x.want)
	}
	_, err = d.ReportPost(d.as("cy"), &murmurv1.ReportPostRequest{PostId: public, Kind: "spam", Note: strings.Repeat("x", 501)})
	d.expect("a long note", err, "MURMUR_INVALID_ARGUMENT")
	_, err = d.ReportComment(d.as("cy"), &murmurv1.ReportCommentRequest{PostId: public, Kind: "spam"})
	d.expect("a comment without an ID", err, "MURMUR_INVALID_ARGUMENT")

	// Any number at once make one case, and one report of each.
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			if _, _, err := d.report(fmt.Sprint("u", i%10), public, "", []string{"spam", "abuse"}[i%2]); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for _, x := range [][2]string{{"cy", ""}, {"ann", comment}} {
		if _, _, err := d.report(x[0], private, x[1], "abuse"); err != nil {
			t.Fatal(err)
		}
	}
	cases := func(r *adminv1.ListCasesRequest) []*adminv1.Case {
		t.Helper()
		r.AppId, r.PageSize = shop, 1
		var out []*adminv1.Case
		for {
			l := must[*adminv1.ListCasesResponse](t)(d.ListCases(d.viewer, r))
			out = append(out, l.GetCases()...)
			if r.PageToken = l.GetNextPageToken(); r.PageToken == "" {
				return out
			}
		}
	}
	open := cases(&adminv1.ListCasesRequest{})
	if len(open) != 3 {
		t.Fatalf("%d open cases: %v", len(open), open)
	}
	ofComment, ofPrivate, ofPublic := open[0], open[1], open[2]
	if c := ofPublic; c.GetPostId() != public || c.GetReportCount() != 11 || len(c.GetKinds()) != 2 || c.GetKinds()[0].GetKind() != "spam" || c.GetKinds()[0].GetCount() != 6 ||
		c.GetContent().GetText() != "public text" || c.GetAuthor() != "ann" || c.GetSubject() != adminv1.Subject_SUBJECT_POST || c.GetSettlement() != nil || c.GetSubjectState() != live {
		t.Errorf("the public post: %v", c)
	}
	if c := ofPrivate; c.GetWithheld() != needsAdmin || c.GetContent().GetText() != "" || c.GetReportCount() != 1 {
		t.Errorf("the post for the team: %v", c)
	}
	if c := ofComment; c.GetSubject() != adminv1.Subject_SUBJECT_COMMENT || c.GetCommentId() != comment || c.GetPostId() != private || c.GetAuthor() != "bo" {
		t.Errorf("the comment: %v", c)
	}
	if got := cases(&adminv1.ListCasesRequest{Author: "bo"}); len(got) != 1 || got[0].GetId() != ofComment.GetId() {
		t.Errorf("about bo: %v", got)
	}
	if p := must[*adminv1.Post](t)(d.GetPost(d.viewer, &adminv1.GetPostRequest{AppId: shop, Id: public})); p.GetOpenCaseId() != ofPublic.GetId() || p.GetOpenReportCount() != 11 {
		t.Errorf("the post says %v", p)
	}
	reports := map[string]string{}
	r := &adminv1.ListCaseReportsRequest{AppId: shop, CaseId: ofPublic.GetId(), PageSize: 4}
	for {
		l := must[*adminv1.ListCaseReportsResponse](t)(d.ListCaseReports(d.viewer, r))
		for _, x := range l.GetReports() {
			reports[x.GetReporter()] = x.GetNote()
		}
		if r.PageToken = l.GetNextPageToken(); r.PageToken == "" {
			break
		}
	}
	if len(reports) != 11 || reports["bo"] != "note of bo" {
		t.Errorf("reports: %v", reports)
	}

	// The copy outlives the post, and opening one that was not for everyone
	// is recorded.
	must[*murmurv1.DeletePostResponse](t)(d.DeletePost(d.as("ann"), &murmurv1.DeletePostRequest{Id: private}))
	c := must[*adminv1.Case](t)(d.GetCase(d.admin, &adminv1.GetCaseRequest{AppId: shop, Id: ofPrivate.GetId()}))
	if c.GetContent().GetText() != secretText || c.GetWithheld() != shown || c.GetSubjectState() != deletedState || d.records("root", "case.read", c.GetId()) != 1 {
		t.Errorf("opened: %v", c)
	}
	if l := must[*adminv1.ListCasesResponse](t)(d.ListCases(d.admin, &adminv1.ListCasesRequest{AppId: shop})); l.GetCases()[1].GetWithheld() != untilOpened {
		t.Errorf("an admin's list: %v", l)
	}
	c = must[*adminv1.Case](t)(d.GetCase(d.viewer, &adminv1.GetCaseRequest{AppId: shop, Id: ofPrivate.GetId()}))
	if c.GetContent().GetText() != "" || c.GetWithheld() != needsAdmin || c.GetReportCount() != 1 || c.GetAuthor() != "ann" {
		t.Errorf("a viewer opened: %v", c)
	}
	for who, ctx := range map[string]context.Context{"root": d.admin, "eve": d.viewer} {
		c := must[*adminv1.Case](t)(d.GetCase(ctx, &adminv1.GetCaseRequest{AppId: shop, Id: ofPublic.GetId()}))
		if c.GetContent().GetText() != "public text" || d.records(who, "case.read", ofPublic.GetId()) != 0 {
			t.Errorf("%s opened a case of a public post: %v", who, c)
		}
	}

	// So are the notes, which may quote what they are about: once for each
	// call. cy reported the private post and, like bo, nothing else private.
	ofCase := func(ctx context.Context, id string) []*adminv1.Report {
		t.Helper()
		return must[*adminv1.ListCaseReportsResponse](t)(d.ListCaseReports(ctx, &adminv1.ListCaseReportsRequest{AppId: shop, CaseId: id})).GetReports()
	}
	byUser := func(ctx context.Context, user string) []*adminv1.Report {
		t.Helper()
		return must[*adminv1.ListUserReportsResponse](t)(d.ListUserReports(ctx, &adminv1.ListUserReportsRequest{AppId: shop, UserId: user})).GetReports()
	}
	if _, _, err := d.report("cy", public, "", "spam"); err != nil {
		t.Fatal(err)
	}
	for what, got := range map[string][]*adminv1.Report{
		"of the post": ofCase(d.viewer, ofPrivate.GetId()), "of the comment": ofCase(d.viewer, ofComment.GetId()), "by cy": byUser(d.viewer, "cy")[1:],
	} {
		if len(got) != 1 || got[0].GetNote() != "" || got[0].GetNoteWithheld() != needsAdmin || got[0].GetKind() != "abuse" || got[0].GetReporter() == "" {
			t.Errorf("reports %s for a viewer: %v", what, got)
		}
	}
	if n := d.count("SELECT count(*) FROM murmur_audit WHERE actor_id = 'eve'"); n != 0 {
		t.Errorf("%d records of a viewer", n)
	}
	for _, id := range []string{ofPrivate.GetId(), ofComment.GetId()} {
		if got := ofCase(d.admin, id); len(got) != 1 || !strings.HasPrefix(got[0].GetNote(), "note of ") || got[0].GetNoteWithheld() != shown || d.records("root", "case.read_reports", id) != 1 {
			t.Errorf("reports for an admin: %v", got)
		}
	}
	for calls := range 2 {
		got := byUser(d.admin, "cy")
		if len(got) != 2 || got[0].GetNote() != "note of cy" || got[1].GetNote() != "note of cy" || d.records("root", "user.read_reports", "cy") != calls+1 {
			t.Errorf("reports by cy for an admin: %v", got)
		}
	}
	// Those about what is for everyone are open to both, and leave nothing.
	for who, ctx := range map[string]context.Context{"root": d.admin, "eve": d.viewer} {
		for _, r := range append(ofCase(ctx, ofPublic.GetId()), byUser(ctx, "bo")...) {
			if r.GetNote() != "note of "+r.GetReporter() || r.GetNoteWithheld() != shown {
				t.Errorf("a report of a public post for %s: %v", who, r)
			}
		}
		if d.records(who, "case.read_reports", ofPublic.GetId())+d.records(who, "user.read_reports", "bo") != 0 {
			t.Errorf("%s reading public notes is recorded", who)
		}
	}
	// The activity of a user holds none that is not for everyone, not even for
	// an admin, and records nothing.
	for ctx, why := range map[context.Context]adminv1.Withheld{d.admin: untilOpened, d.viewer: needsAdmin} {
		got := must[*adminv1.UserActivity](t)(d.GetUserActivity(ctx, &adminv1.GetUserActivityRequest{AppId: shop, UserId: "cy"})).GetReports()
		if len(got) != 2 || got[0].GetNote() != "note of cy" || got[1].GetNote() != "" || got[1].GetNoteWithheld() != why {
			t.Errorf("activity of cy: %v", got)
		}
	}
	if n := d.records("root", "user.read_reports", "cy"); n != 2 {
		t.Errorf("%d records after the activity", n)
	}
	if n := d.count("SELECT count(*) FROM murmur_audit WHERE attrs::text LIKE '%note of%'"); n != 0 {
		t.Error("the audit log has a note")
	}

	settle := func(ctx context.Context, id string, to adminv1.Resolution, reason string) (*adminv1.Case, error) {
		return d.SettleCase(ctx, &adminv1.SettleCaseRequest{AppId: shop, Id: id, Resolution: to, Reason: reason})
	}
	_, err = settle(d.viewer, ofPublic.GetId(), dismissed, "")
	d.expect("a viewer settles", err, "MURMUR_FORBIDDEN")
	_, err = settle(d.admin, ofPublic.GetId(), resolvedDown, "")
	d.expect("without a reason", err, "MURMUR_INVALID_ARGUMENT")
	_, err = settle(d.admin, ofPublic.GetId(), 0, "x")
	d.expect("without a resolution", err, "MURMUR_INVALID_ARGUMENT")
	_, err = settle(d.admin, "none", dismissed, "")
	d.expect("no such case", err, notFound)
	for range 2 {
		c := must[*adminv1.Case](t)(settle(d.admin, ofPublic.GetId(), dismissed, "is fine"))
		if s := c.GetSettlement(); s.GetResolution() != dismissed || s.GetActorId() != "root" || s.GetActor() != adminv1.Actor_ACTOR_OPERATOR || s.GetReason() != "is fine" || c.GetSubjectState() != live {
			t.Errorf("dismissed: %v", c)
		}
	}
	_, err = settle(d.admin, ofPublic.GetId(), resolvedDown, "after all")
	d.expect("another way", err, "MURMUR_CASE_SETTLED")
	if n := d.records("root", "case.settle", ofPublic.GetId()); n != 1 {
		t.Errorf("%d records of the settling", n)
	}
	// It can be reported again, in another case, which taking it down settles.
	if again, duplicate, err := d.report("bo", public, "", "abuse"); err != nil || duplicate || again == id {
		t.Errorf("reported anew: %s %v %v", again, duplicate, err)
	}
	anew := cases(&adminv1.ListCasesRequest{Author: "ann"})[0]
	if anew.GetId() == ofPublic.GetId() || anew.GetPostId() != public {
		t.Fatalf("the new case: %v", anew)
	}
	if c := must[*adminv1.Case](t)(settle(d.admin, anew.GetId(), resolvedDown, "rule 3")); c.GetSubjectState() != takenDown || c.GetSettlement().GetResolution() != resolvedDown {
		t.Errorf("taken down: %v", c)
	}
	_, err = d.env.GetPost(d.as("ann"), &murmurv1.GetPostRequest{Id: public})
	d.expect("what was taken down", err, notFound)
	if a, b := d.records("root", "post.delete", public), d.records("root", "case.settle", anew.GetId()); a != 1 || b != 1 {
		t.Errorf("%d and %d records", a, b)
	}
	// What its author deleted before is settled all the same.
	must[*adminv1.Case](t)(settle(d.admin, ofPrivate.GetId(), resolvedDown, "rule 3"))
	must[*adminv1.Case](t)(settle(d.admin, ofComment.GetId(), resolvedDown, "rule 3"))
	if d.records("root", "post.delete", private) != 0 {
		t.Error("a deleted post was taken down")
	}
	// So does the backend's own deletion settle.
	last := d.post("ann", murmursdk.Everyone("text"))
	if _, _, err := d.report("bo", last, "", "spam"); err != nil {
		t.Fatal(err)
	}
	if err := d.shop.DeletePost(t.Context(), last, "by the app"); err != nil {
		t.Fatal(err)
	}
	settled := cases(&adminv1.ListCasesRequest{Settled: true})
	if len(cases(&adminv1.ListCasesRequest{})) != 0 || len(settled) != 5 {
		t.Fatalf("settled: %v", settled)
	}
	if s := settled[0]; s.GetPostId() != last || s.GetSettlement().GetActor() != adminv1.Actor_ACTOR_BACKEND || s.GetSettlement().GetActorId() != shop || s.GetSettlement().GetReason() != "by the app" {
		t.Errorf("the last settled: %v", s)
	}

	d.eventually("the events", func() bool {
		return len(d.told(event.ReportSettled, "")) == 5 && len(d.told(event.ReportCreated, "")) == 16
	})
	var made event.ReportData
	if err := json.Unmarshal([]byte(d.told(event.ReportCreated, id)[0].body), &made); err != nil || made.CaseID != ofPublic.GetId() || made.UserID != "bo" || made.AuthorID != "ann" || made.Kind != "spam" || made.PostID != public {
		t.Errorf("report.created: %+v, %v", made, err)
	}
	var done event.SettledData
	if err := json.Unmarshal([]byte(d.told(event.ReportSettled, ofPublic.GetId())[0].body), &done); err != nil || done.Resolution != event.Dismissed || !done.Operator || done.ReportCount != 12 || done.Reason != "is fine" || done.UserID != "ann" {
		t.Errorf("report.settled: %+v, %v", done, err)
	}
	for _, x := range d.hook.all() {
		if strings.Contains(x.body, "note of") || strings.Contains(x.body, secretText) {
			t.Errorf("an event has what someone wrote: %s", x.body)
		}
	}
	if strings.Contains(d.log.String(), "note of") {
		t.Error("the log has a note")
	}
}

// Reports are limited as everything else is; the same one again is not
// counted.
func TestReportLimit(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{app: `limits = { posts = { max = 0 }, reports = { max = 2, window = "1h" } }
reports = { enabled = true, kinds = ["spam"] }`})
	var got []string
	first := d.post("ann", murmursdk.Everyone("x"))
	for _, post := range []string{first, first, first, d.post("ann", murmursdk.Everyone("x")), d.post("ann", murmursdk.Everyone("x")), first} {
		_, _, err := d.report("bo", post, "", "spam")
		got = append(got, reason(err))
	}
	if want := []string{"", "", "", "", "MURMUR_RATE_LIMITED", ""}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// Of a user whom ward deleted, nothing is left in the reports: the cases
// about them go, and what they reported stays without them.
func TestReportsOfDeletedUser(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{app: withReports})
	theirs, other := d.post("gone", murmursdk.Everyone(secretText)), d.post("ann", murmursdk.Everyone("text"))
	comment := d.comment("gone", other, "")
	settled := d.post("gone", murmursdk.Everyone(secretText))
	for _, x := range [][3]string{{"bo", theirs, ""}, {"bo", other, comment}, {"bo", settled, ""}, {"gone", other, ""}, {"bo", other, ""}} {
		if _, _, err := d.report(x[0], x[1], x[2], "spam"); err != nil {
			t.Fatal(err)
		}
	}
	must[*adminv1.Post](t)(d.TakeDownPost(d.admin, &adminv1.TakeDownPostRequest{AppId: shop, Id: settled, Reason: "rule 1"}))
	if got := d.ward("evt_1", deleted(shop, "gone"), d.hooks); got != http.StatusNoContent {
		t.Fatal(got)
	}
	d.eventually("the cases about them to go", func() bool { return d.count("SELECT count(*) FROM report_cases WHERE author = 'gone'") == 0 })
	d.eventually("their name to go", func() bool {
		return d.count("SELECT count(*) FROM reports WHERE reporter = 'gone' OR note = 'note of gone'") == 0
	})
	if n := d.count("SELECT count(*) FROM reports"); n != 2 {
		t.Errorf("%d reports are left", n)
	}
	open := must[*adminv1.ListCasesResponse](t)(d.ListCases(d.viewer, &adminv1.ListCasesRequest{AppId: shop})).GetCases()
	if len(open) != 1 || open[0].GetPostId() != other || open[0].GetReportCount() != 2 {
		t.Fatalf("open: %v", open)
	}
	reports := must[*adminv1.ListCaseReportsResponse](t)(d.ListCaseReports(d.viewer, &adminv1.ListCaseReportsRequest{AppId: shop, CaseId: open[0].GetId()})).GetReports()
	if len(reports) != 2 || reports[0].GetReporter() != "bo" || reports[1].GetReporter() != "" || reports[1].GetNote() != "" || reports[1].GetKind() != "spam" {
		t.Errorf("reports: %v", reports)
	}
	// The open ones are told of as settled, and the settled one is not again.
	d.eventually("the events", func() bool {
		n := 0
		for _, x := range d.told(event.ReportSettled, "") {
			if strings.Contains(x.body, `"resolution":"user_deleted"`) {
				n++
			}
		}
		return n == 2 && len(d.told(event.ReportSettled, "")) == 3
	})
	_, _, err := d.report("gone", other, "", "spam")
	d.refused("a report with an old token", err)
	a := must[*adminv1.UserActivity](t)(d.GetUserActivity(d.viewer, &adminv1.GetUserActivityRequest{AppId: shop, UserId: "gone"}))
	if a.GetDeleteTime() == nil || a.GetPostCount()+a.GetCommentCount()+a.GetReportCount()+a.GetOpenCaseCount()+a.GetSettledCaseCount() != 0 || a.GetTakenDownPostCount() != 1 {
		t.Errorf("activity: %v", a)
	}
}

// The overview of an app, what one user did, and the audit log in pages.
func TestAdminOverview(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{app: withReports})
	d.members("team", 1, "ann")
	must[murmursdk.Outcome](t)(d.shop.PutAudience(t.Context(), "team", murmursdk.Settings{Posting: murmursdk.PostingMembers}, 1))
	var posts []string
	for range 7 {
		posts = append(posts, d.post("ann", murmursdk.Everyone("text")))
	}
	private := d.post("ann", &murmurv1.PostContent{Text: secretText, Visibility: forAudiences, Audiences: []string{"team"}})
	comment := d.comment("ann", posts[0], "")
	d.comment("bo", posts[1], "")
	must[*murmurv1.Subscription](t)(d.Subscribe(d.as("bo"), &murmurv1.SubscribeRequest{UserId: "ann"}))
	for _, x := range [][3]string{{"bo", posts[0], ""}, {"cy", posts[0], ""}, {"bo", posts[0], comment}, {"ann", posts[1], ""}, {"bo", posts[2], ""}} {
		if _, _, err := d.report(x[0], x[1], x[2], "spam"); err != nil {
			t.Fatal(err)
		}
	}
	must[*adminv1.Post](t)(d.TakeDownPost(d.admin, &adminv1.TakeDownPostRequest{AppId: shop, Id: posts[2], Reason: "rule 1"}))
	if err := d.shop.DeleteComment(t.Context(), comment, "rule 2"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.db.ExecContext(t.Context(), "INSERT INTO daily_counts VALUES ('shop', (now() AT TIME ZONE 'UTC')::date - 29, 3, 4, 5), ('shop', (now() AT TIME ZONE 'UTC')::date - 30, 3, 9, 9), ('blog', (now() AT TIME ZONE 'UTC')::date, 3, 9, 9)"); err != nil {
		t.Fatal(err)
	}

	o := must[*adminv1.Overview](t)(d.GetOverview(d.viewer, &adminv1.GetOverviewRequest{AppId: shop}))
	first, today := o.GetDays()[0], o.GetDays()[len(o.GetDays())-1]
	if len(o.GetDays()) != 30 || first.GetPostCount() != 4 || first.GetCommentCount() != 5 || today.GetPostCount() != 8 || today.GetCommentCount() != 2 || today.GetDate() != time.Now().UTC().Format(time.DateOnly) {
		t.Errorf("days: %v to %v", first, today)
	}
	if o.GetOpenCaseCount() != 2 || o.GetOpenReportCount() != 3 || len(o.GetTakedowns()) != 2 {
		t.Errorf("overview: %v", o)
	}
	if x := o.GetTakedowns()[0]; x.GetCommentId() != comment || x.GetPostId() != posts[0] || x.GetAuthor() != "ann" || x.GetActor() != adminv1.Actor_ACTOR_BACKEND || x.GetActorId() != shop || x.GetReason() != "rule 2" {
		t.Errorf("taken down last: %v", x)
	}
	if x := o.GetTakedowns()[1]; x.GetPostId() != posts[2] || x.GetActor() != adminv1.Actor_ACTOR_OPERATOR || x.GetActorId() != "root" || x.GetSubject() != adminv1.Subject_SUBJECT_POST {
		t.Errorf("taken down before: %v", x)
	}

	a := must[*adminv1.UserActivity](t)(d.GetUserActivity(d.viewer, &adminv1.GetUserActivityRequest{AppId: shop, UserId: "ann"}))
	if a.GetPostCount() != 7 || a.GetCommentCount() != 0 || a.GetTakenDownPostCount() != 1 || a.GetTakenDownCommentCount() != 1 || a.GetReportCount() != 1 ||
		a.GetOpenCaseCount() != 2 || a.GetSettledCaseCount() != 2 || a.GetSubscriberCount() != 1 || a.GetDeleteTime() != nil {
		t.Errorf("counts: %v", a)
	}
	if len(a.GetPosts()) != 5 || a.GetPosts()[0].GetId() != private || strings.Contains(a.String(), secretText) || len(a.GetReports()) != 1 || a.GetReports()[0].GetPostId() != posts[1] || len(a.GetCases()) != 2 {
		t.Errorf("activity: %v", a)
	}
	mine := must[*adminv1.ListUserReportsResponse](t)(d.ListUserReports(d.viewer, &adminv1.ListUserReportsRequest{AppId: shop, UserId: "bo", PageSize: 2}))
	rest := must[*adminv1.ListUserReportsResponse](t)(d.ListUserReports(d.viewer, &adminv1.ListUserReportsRequest{AppId: shop, UserId: "bo", PageSize: 2, PageToken: mine.GetNextPageToken()}))
	if all := append(mine.GetReports(), rest.GetReports()...); len(all) != 3 || all[0].GetPostId() != posts[2] || all[0].GetResolution() != resolvedDown || all[1].GetCommentId() != comment || all[2].GetResolution() != 0 {
		t.Errorf("bo's reports: %v", all)
	}
	if a := must[*adminv1.UserActivity](t)(d.GetUserActivity(d.viewer, &adminv1.GetUserActivityRequest{AppId: shop, UserId: "nobody"})); a.GetPostCount() != 0 || len(a.GetPosts()) != 0 {
		t.Errorf("nobody: %v", a)
	}

	audit := func(r *adminv1.ListAuditEventsRequest) []string {
		t.Helper()
		var out []string
		r.PageSize = 1
		for {
			l := must[*adminv1.ListAuditEventsResponse](t)(d.ListAuditEvents(d.viewer, r))
			for _, x := range l.GetEvents() {
				out = append(out, x.GetActorKind()+" "+x.GetActorId()+" "+x.GetAction())
			}
			if r.PageToken = l.GetNextPageToken(); r.PageToken == "" {
				return out
			}
		}
	}
	for name, x := range map[string]struct {
		r    *adminv1.ListAuditEventsRequest
		want []string
	}{
		"all":        {&adminv1.ListAuditEventsRequest{AppId: shop}, []string{"service shop case.settle", "service shop comment.delete", "user root case.settle", "user root post.delete", "system import webhook.save", "system import key.create", "system import app.create"}},
		"root's":     {&adminv1.ListAuditEventsRequest{ActorId: "root"}, []string{"user root case.settle", "user root post.delete"}},
		"an action":  {&adminv1.ListAuditEventsRequest{Action: "comment.delete"}, []string{"service shop comment.delete"}},
		"of a post":  {&adminv1.ListAuditEventsRequest{ResourceId: posts[2]}, []string{"user root post.delete"}},
		"of blog":    {&adminv1.ListAuditEventsRequest{AppId: blog}, []string{"system import key.create", "system import app.create"}},
		"of the old": {&adminv1.ListAuditEventsRequest{Until: timestamppb.New(time.Now().Add(-time.Hour))}, nil},
	} {
		if got := audit(x.r); !slices.Equal(got, x.want) {
			t.Errorf("audit, %s: %q, want %q", name, got, x.want)
		}
	}
	_, err := d.ListAuditEvents(d.viewer, &adminv1.ListAuditEventsRequest{PageToken: "x"})
	d.expect("a wrong token", err, "MURMUR_INVALID_PAGE_TOKEN")
	_, err = d.ListAuditEvents(d.viewer, &adminv1.ListAuditEventsRequest{PageSize: 101})
	d.expect("a large page", err, "MURMUR_INVALID_ARGUMENT")
}

func TestAppeals(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{app: withReports})
	d.members("team", 1, "ann", "bo")
	must[murmursdk.Outcome](t)(d.shop.PutAudience(t.Context(), "team", murmursdk.Settings{Posting: murmursdk.PostingMembers}, 1))
	public, own := d.post("ann", murmursdk.Everyone("public text")), d.post("ann", murmursdk.Everyone("own"))
	private := d.post("ann", &murmurv1.PostContent{Text: secretText, Visibility: forAudiences, Audiences: []string{"team"}})
	comment := d.comment("bo", private, "")

	// One taken down with its case, one by an operator, one by the backend.
	if _, _, err := d.report("bo", public, "", "spam"); err != nil {
		t.Fatal(err)
	}
	c := must[*adminv1.ListCasesResponse](t)(d.ListCases(d.admin, &adminv1.ListCasesRequest{AppId: shop})).GetCases()[0]
	must[*adminv1.Case](t)(d.SettleCase(d.admin, &adminv1.SettleCaseRequest{AppId: shop, Id: c.GetId(), Resolution: adminv1.Resolution_RESOLUTION_TAKEN_DOWN, Reason: "rule 1"}))
	must[*adminv1.Comment](t)(d.TakeDownComment(d.admin, &adminv1.TakeDownCommentRequest{AppId: shop, Id: comment, Reason: "rule 2"}))
	if err := d.shop.DeletePost(t.Context(), private, "rule 3"); err != nil {
		t.Fatal(err)
	}
	must[*murmurv1.DeletePostResponse](t)(d.DeletePost(d.as("ann"), &murmurv1.DeletePostRequest{Id: own}))

	list := func(user string) []*murmurv1.Takedown {
		t.Helper()
		var out []*murmurv1.Takedown
		r := &murmurv1.ListTakedownsRequest{PageSize: 1}
		for {
			l := must[*murmurv1.ListTakedownsResponse](t)(d.ListTakedowns(d.as(user), r))
			out = append(out, l.GetTakedowns()...)
			if r.PageToken = l.GetNextPageToken(); r.PageToken == "" {
				return out
			}
		}
	}
	got := list("ann")
	if len(got) != 2 || got[0].GetId() != private || got[0].GetContent().GetText() != secretText || got[0].GetReason() != "rule 3" ||
		got[1].GetId() != public || got[1].GetContent().GetText() != "public text" || got[1].GetReason() != "rule 1" || got[1].GetAppeal() != nil {
		t.Fatalf("ann's: %v", got)
	}
	if got := list("bo"); len(got) != 1 || got[0].GetCommentId() != comment || got[0].GetPostId() != private || got[0].GetContent().GetText() == "" {
		t.Fatalf("bo's: %v", got)
	}

	appeal := func(user, id, text string) error {
		_, err := d.AppealTakedown(d.as(user), &murmurv1.AppealTakedownRequest{Id: id, Text: text})
		return err
	}
	d.expect("somebody else's", appeal("bo", public, "please"), notFound)
	d.expect("what its author deleted", appeal("ann", own, "please"), notFound)
	d.expect("no text", appeal("ann", public, " "), "MURMUR_INVALID_ARGUMENT")
	d.expect("a long text", appeal("ann", public, strings.Repeat("x", 1001)), "MURMUR_INVALID_ARGUMENT")
	for range 2 {
		if err := appeal("ann", public, "it is fine"); err != nil {
			t.Fatal(err)
		}
	}
	d.expect("another", appeal("ann", public, "really"), "MURMUR_APPEALED")
	if err := appeal("ann", private, "so is this"); err != nil {
		t.Fatal(err)
	}
	d.eventually("the events", func() bool {
		return len(d.told(event.AppealCreated, public)) == 1 && len(d.told(event.AppealCreated, private)) == 1
	})
	if n := must[*adminv1.Overview](t)(d.GetOverview(d.viewer, &adminv1.GetOverviewRequest{AppId: shop})).GetOpenAppealCount(); n != 2 {
		t.Errorf("%d appeals wait", n)
	}

	// What is not for everyone is opened by admins alone, which is recorded.
	open := must[*adminv1.ListAppealsResponse](t)(d.ListAppeals(d.viewer, &adminv1.ListAppealsRequest{AppId: shop})).GetAppeals()
	if len(open) != 2 || open[0].GetId() != private || open[0].GetWithheld() != needsAdmin || open[0].GetText() != "" || open[0].GetContent().GetText() != "" ||
		open[1].GetText() != "it is fine" || open[1].GetTakedown().GetReason() != "rule 1" || open[1].GetTakedown().GetActorId() != "root" || open[1].GetAnswer() != nil {
		t.Fatalf("open: %v", open)
	}
	a := must[*adminv1.Appeal](t)(d.GetAppeal(d.admin, &adminv1.GetAppealRequest{AppId: shop, Id: private}))
	if a.GetText() != "so is this" || a.GetContent().GetText() != secretText || d.records("root", "appeal.read", private) != 1 {
		t.Errorf("opened: %v", a)
	}
	_, err := d.GetAppeal(d.admin, &adminv1.GetAppealRequest{AppId: shop, Id: comment})
	d.expect("one without an appeal", err, notFound)

	settle := func(ctx context.Context, id string, granted bool, reply string) error {
		_, err := d.SettleAppeal(ctx, &adminv1.SettleAppealRequest{AppId: shop, Id: id, Granted: granted, Reply: reply})
		return err
	}
	d.expect("a viewer", settle(d.viewer, public, true, "ok"), "MURMUR_FORBIDDEN")
	d.expect("no reply", settle(d.admin, public, true, ""), "MURMUR_INVALID_ARGUMENT")
	d.expect("no appeal", settle(d.admin, comment, true, "ok"), notFound)
	for range 2 {
		if err := settle(d.admin, public, true, "you are right"); err != nil {
			t.Fatal(err)
		}
	}
	d.expect("the other way", settle(d.admin, public, false, "no"), "MURMUR_APPEAL_SETTLED")
	if x := list("ann")[1].GetAppeal(); !x.GetGranted() || x.GetReply() != "you are right" || x.GetSettleTime() == nil || d.records("root", "appeal.settle", public) != 1 {
		t.Errorf("answered: %v", x)
	}
	d.eventually("the answer", func() bool { return len(d.told(event.AppealSettled, "you are right")) == 1 })
	settled := must[*adminv1.ListAppealsResponse](t)(d.ListAppeals(d.viewer, &adminv1.ListAppealsRequest{AppId: shop, Settled: true})).GetAppeals()
	if len(settled) != 1 || settled[0].GetAnswer().GetActorId() != "root" {
		t.Errorf("settled: %v", settled)
	}

	// All of it goes with its author.
	if got := d.ward("evt_appeals", deleted(shop, "ann"), d.hooks); got != http.StatusNoContent {
		t.Fatal(got)
	}
	d.eventually("the copies to go", func() bool { return d.count("SELECT count(*) FROM takedowns WHERE author = 'ann'") == 0 })
}

func TestNoTakedownsWithoutReports(t *testing.T) {
	t.Parallel()
	d := openDesk(t, settings{})
	id := d.post("ann", murmursdk.Everyone("text"))
	must[*adminv1.Post](t)(d.TakeDownPost(d.admin, &adminv1.TakeDownPostRequest{AppId: shop, Id: id, Reason: "rule 1"}))
	if l := must[*murmurv1.ListTakedownsResponse](t)(d.ListTakedowns(d.as("ann"), &murmurv1.ListTakedownsRequest{})); len(l.GetTakedowns()) != 0 {
		t.Errorf("kept: %v", l)
	}
}
