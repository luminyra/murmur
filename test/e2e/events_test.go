//go:build integration

package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/luminyra/dove"
	dovenats "github.com/luminyra/dove/nats"
	"github.com/luminyra/hail"
	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/murmur/event"
	murmursdk "github.com/luminyra/murmur/sdk/go"
	wardevent "github.com/luminyra/ward/event"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// secretText is in everything that someone writes in these tests, and must
// be in no event.
const secretText = "xyzzy"

// Everything that happens is told once by NATS and by webhook, with who may
// want to know, and never what anyone wrote.
func TestEvents(t *testing.T) {
	t.Parallel()
	e := start(t)
	e.hook.mu.Lock()
	e.hook.fail = 2 // the endpoint is down at first
	e.hook.mu.Unlock()
	e.members("team", 1, "ann")
	if _, err := e.shop.PutAudience(t.Context(), "team", murmursdk.Settings{Posting: murmursdk.PostingMembers}, 1); err != nil {
		t.Fatal(err)
	}
	post := e.post("ann", &murmurv1.PostContent{
		Text: secretText, Place: secretText, Tags: []string{secretText}, Refs: []*murmurv1.Ref{{Kind: "event", Id: "7", Title: secretText}},
		Attributes: map[string]string{"k": secretText}, Attachments: []*murmurv1.Attachment{{Key: "ann/1.webp", ContentType: "image/webp"}},
	})
	private := e.post("ann", &murmurv1.PostContent{Text: secretText, Visibility: forAudiences, Audiences: []string{"team"}})
	say := func(user, replyTo string) string {
		t.Helper()
		resp, err := e.AddComment(e.as(user), &murmurv1.AddCommentRequest{PostId: post, RequestId: user, Text: secretText, ReplyTo: replyTo})
		if err != nil {
			t.Fatal(err)
		}
		return resp.GetComment().GetId()
	}
	comment := say("bo", "")
	reply := say("cy", comment)
	for _, on := range []bool{true, false, true} {
		for _, reaction := range []string{"like", "keep"} {
			var err error
			if on {
				_, err = e.AddReaction(e.as("bo"), &murmurv1.AddReactionRequest{PostId: post, Reaction: reaction})
			} else {
				_, err = e.RemoveReaction(e.as("bo"), &murmurv1.RemoveReactionRequest{PostId: post, Reaction: reaction})
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := e.DeleteComment(e.as("ann"), &murmurv1.DeleteCommentRequest{PostId: post, Id: reply}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := e.shop.DeletePost(t.Context(), post, "broke rule 3"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := e.blog.PostAs(t.Context(), "ann", "1", murmursdk.Everyone(secretText)); err != nil {
		t.Fatal(err)
	}

	heard := &ear{}
	src, err := dovenats.NewSubscriber(dovenats.Config{JS: e.js, Stream: "MURMUR_EVENTS", Consumer: func(c *jetstream.ConsumerConfig) { c.DeliverPolicy = jetstream.DeliverAllPolicy }},
		dovenats.Subscription{Topic: murmursdk.Subjects("", ""), Group: "test"}, dovenats.SubscriberOptions{})
	if err != nil {
		t.Fatal(err)
	}
	consumer := murmursdk.NewConsumer(src, heard.events(), dove.ConsumerConfig{})
	if err := consumer.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = consumer.Shutdown(t.Context()) }()
	want := []string{
		"shop post.created", "shop post.created", "shop comment.created", "shop comment.created", "shop reaction.added", "shop comment.deleted", "shop post.deleted", "blog post.created",
	}
	slices.Sort(want)
	kinds := func(r *ear) (out []string) {
		for _, x := range r.all() {
			out = append(out, x.app+" "+x.typ)
			if strings.Contains(x.body, secretText) {
				t.Errorf("an event carries text: %s", x.body)
			}
		}
		slices.Sort(out)
		return out
	}
	e.eventually("the events over NATS", func() bool { return len(heard.all()) >= len(want) })
	if got := kinds(heard); !slices.Equal(got, want) {
		t.Errorf("NATS told %v, not %v", got, want)
	}
	// blog has no webhook.
	e.eventually("the events by webhook", func() bool { return len(e.hook.all()) >= len(want)-1 })
	if got := kinds(e.hook); !slices.Equal(got, want[1:]) {
		t.Errorf("the webhook told %v, not %v", got, want[1:])
	}
	ids := map[string]string{}
	for _, x := range heard.all() {
		ids[x.id] = x.body
	}
	for _, x := range e.hook.all() {
		if ids[x.id] != x.body {
			t.Errorf("%s differs: %s, %s", x.id, ids[x.id], x.body)
		}
	}
	find := func(typ event.Type, contains string, v any) {
		t.Helper()
		for _, x := range heard.all() {
			if x.typ == string(typ) && strings.Contains(x.body, contains) {
				if err := json.Unmarshal([]byte(x.body), v); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("no %s of %s", typ, contains)
	}
	var p event.PostData
	if find(event.PostDeleted, post, &p); p.AuthorID != "ann" || p.DeletedBy != event.ByBackend || p.Reason != "broke rule 3" || p.Attachments[0].Key != "ann/1.webp" ||
		p.Refs[0] != (event.Ref{Kind: "event", ID: "7"}) || p.Visibility != event.Everyone || p.CreateTime.IsZero() {
		t.Errorf("%+v", p)
	}
	p = event.PostData{}
	if find(event.PostCreated, private, &p); p.Visibility != event.Audiences || !slices.Equal(p.Audiences, []string{"team"}) || p.DeletedBy != "" {
		t.Errorf("%+v", p)
	}
	var c event.CommentData
	if find(event.CommentCreated, reply, &c); c.PostID != post || c.PostAuthorID != "ann" || c.AuthorID != "cy" || c.ReplyTo != comment || c.ReplyToAuthorID != "bo" {
		t.Errorf("%+v", c)
	}
	if find(event.CommentDeleted, reply, &c); c.DeletedBy != event.ByPostAuthor {
		t.Errorf("%+v", c)
	}
	var r event.ReactionData
	if find(event.ReactionAdded, post, &r); r.PostAuthorID != "ann" || r.UserID != "bo" || r.Reaction != "like" {
		t.Errorf("%+v", r)
	}
	// The audit trail has what the backend took down, once.
	if n := e.count("SELECT count(*) FROM murmur_audit WHERE actor_id <> 'import'"); n != 1 {
		t.Errorf("%d records", n)
	}
	if n := e.count(`SELECT count(*) FROM murmur_audit WHERE stream = 'shop' AND actor_id = 'shop' AND action = 'post.delete' AND resource_id = $1
		AND reason = 'broke rule 3' AND attrs->>'author' = 'ann'`, post); n != 1 {
		t.Error("the record is not of the deletion")
	}
	if strings.Contains(e.log.String(), secretText) {
		t.Error("the log has what someone wrote")
	}
	metrics, err := e.metrics()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`murmur_events_total{app="shop",`, `type="post.deleted"`, `murmur_changes_total{kind="audience",`, `outcome="applied"`} {
		if !strings.Contains(metrics, want) {
			t.Errorf("no %s in the metrics", want)
		}
	}
	// No label names a user, an audience or a post.
	for _, id := range []string{`"ann"`, `"bo"`, `"team"`, post} {
		if strings.Contains(metrics, id) {
			t.Errorf("%s is in the metrics", id)
		}
	}
}

// metrics returns the text of /metrics.
func (e *env) metrics() (string, error) {
	req, err := http.NewRequestWithContext(e.t.Context(), http.MethodGet, "http://"+e.addrs["internal"].String()+"/metrics", nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	var b bytes.Buffer
	_, err = b.ReadFrom(resp.Body)
	return b.String(), err
}

// ward posts an event to murmur's webhook, signed with secret.
func (e *env) ward(id string, body []byte, secret hail.Secret) int {
	e.t.Helper()
	req, err := http.NewRequestWithContext(e.t.Context(), http.MethodPost, "http://"+e.addrs["internal"].String()+"/hooks/ward", bytes.NewReader(body))
	if err != nil {
		e.t.Fatal(err)
	}
	at := time.Now()
	req.Header.Set(hail.HeaderID, id)
	req.Header.Set(hail.HeaderTimestamp, strconv.FormatInt(at.Unix(), 10))
	req.Header.Set(hail.HeaderSignature, hail.Sign(id, at, body, secret))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

func deleted(app, user string) []byte {
	return encode(wardevent.Message[wardevent.UserData]{Type: wardevent.UserDeleted, Timestamp: time.Now(), Data: wardevent.UserData{AppID: app, User: wardevent.User{UserID: user}}})
}

func encode(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// What a user leaves whom ward deleted goes, in batches of three, whether
// ward tells of it over NATS or by webhook; and nothing else does.
func TestDeletedUser(t *testing.T) {
	t.Parallel()
	e := start(t)
	if _, err := e.js.CreateStream(t.Context(), jetstream.StreamConfig{Name: "WARD_EVENTS", Subjects: []string{"ward.events.>"}}); err != nil {
		t.Fatal(err)
	}
	left := map[string]string{
		"posts":         "SELECT count(*) FROM posts WHERE app_id = 'shop' AND author = $1 AND deleted_at IS NULL",
		"listings":      "SELECT count(*) FROM listings WHERE app_id = 'shop' AND author = $1",
		"comments":      "SELECT count(*) FROM comments WHERE app_id = 'shop' AND author = $1 AND deleted_at IS NULL",
		"reactions":     "SELECT count(*) FROM reactions WHERE app_id = 'shop' AND user_id = $1",
		"memberships":   "SELECT count(*) FROM memberships WHERE app_id = 'shop' AND user_id = $1",
		"subscriptions": "SELECT count(*) FROM subscriptions WHERE app_id = 'shop' AND (subscriber = $1 OR author = $1)",
		"pairs":         "SELECT count(*) FROM hidden_pairs WHERE app_id = 'shop' AND (user_id = $1 OR peer_id = $1)",
	}
	const machine = "machine_0b6f0e7a-6c1d-4d6e-9c51-2f0a3b1c4d5e"
	leave := map[string]func(){
		"over": func() {
			if _, err := e.js.PublishMsg(t.Context(), &nats.Msg{Subject: wardevent.Subject("", shop, wardevent.UserDeleted), Data: deleted(shop, "over"), Header: nats.Header{"Dove-Id": {"1"}}}); err != nil {
				t.Fatal(err)
			}
		},
		"hook": func() {
			if got := e.ward("evt_1", deleted(shop, "hook"), hail.NewSecret()); got != http.StatusUnauthorized {
				t.Errorf("a forged webhook: %d", got)
			}
			for range 2 {
				if got := e.ward("evt_1", deleted(shop, "hook"), e.hooks); got != http.StatusNoContent {
					t.Errorf("ward's webhook: %d", got)
				}
			}
		},
		machine: func() {
			b := encode(wardevent.Message[wardevent.MachineData]{Type: wardevent.MachineDeleted, Data: wardevent.MachineData{AppID: shop, Machine: wardevent.Machine{MachineID: machine}}})
			if got := e.ward("evt_2", b, e.hooks); got != http.StatusNoContent {
				t.Errorf("ward's webhook: %d", got)
			}
		},
	}
	for user, bye := range leave {
		post := e.post("ann", murmursdk.Everyone("text"))
		parent := e.comment("ann", post, "")
		for i := range 5 {
			e.post(user, murmursdk.Everyone("text"))
			e.comment(user, post, parent)
			other := fmt.Sprint("u", i)
			e.hide(user, other, 1, true)
			e.members("a:"+user+strconv.Itoa(i), 1, user, "bo")
			for _, x := range [][2]string{{user, "v" + strconv.Itoa(i)}, {"v" + strconv.Itoa(i), user}} {
				if _, err := e.Subscribe(e.as(x[0]), &murmurv1.SubscribeRequest{UserId: x[1]}); err != nil {
					t.Fatal(err)
				}
			}
			liked := e.post("ann", murmursdk.Everyone("text"))
			for _, who := range []string{user, "bo"} {
				if _, err := e.AddReaction(e.as(who), &murmurv1.AddReactionRequest{PostId: liked, Reaction: "like"}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, _, err := e.blog.PostAs(t.Context(), user, "1", murmursdk.Everyone("text")); err != nil {
			t.Fatal(err)
		}
		posts := e.count("SELECT count(*) FROM posts WHERE deleted_at IS NULL")
		bye()
		for what, query := range left {
			e.eventually(what+" of "+user, func() bool { return e.count(query, user) == 0 })
		}
		if got := e.count("SELECT count(*) FROM posts WHERE deleted_at IS NULL"); got != posts-5 {
			t.Errorf("%d posts, of %d", got, posts)
		}
		if n := e.count("SELECT count(*) FROM audiences WHERE name LIKE $1 AND member_count = 1", "a:"+user+"%"); n != 5 {
			t.Errorf("%d audiences with bo alone", n)
		}
		if n := e.count("SELECT count(*) FROM reaction_counts WHERE count = 2"); n != 0 {
			t.Errorf("%d posts with a like of a deleted user", n)
		}
		p, err := e.GetPost(e.as("ann"), &murmurv1.GetPostRequest{Id: post})
		if err != nil || p.GetCommentCount() != 1 {
			t.Errorf("%v, %v", p, err)
		}
		if v, err := e.GetPerson(e.as("v1"), &murmurv1.GetPersonRequest{UserId: "v1"}); err != nil || v.GetSubscriberCount()+v.GetSubscriptionCount() != 0 {
			t.Errorf("v1: %v, %v", v, err)
		}
		_, err = e.CreatePost(e.as(user), &murmurv1.CreatePostRequest{RequestId: "late", Content: murmursdk.Everyone("text")})
		e.refused(user+" posts with an old token", err)
		_, _, err = e.shop.PostAs(t.Context(), user, "late", murmursdk.Everyone("text"))
		e.expect("the backend posts as "+user, err, "MURMUR_USER_DELETED")
		if _, _, err = e.blog.PostAs(t.Context(), user, "2", murmursdk.Everyone("text")); err != nil {
			t.Errorf("%s in blog: %v", user, err)
		}
	}
	e.eventually("each post's deletion is told of", func() bool {
		n := 0
		for _, x := range e.hook.all() {
			if x.typ == "post.deleted" && strings.Contains(x.body, `"deletedBy":"user_deleted"`) {
				n++
			}
		}
		return n == 15
	})
}

// Everything of an app goes that ward deleted, used or not, and nothing of
// another; what ward still has stays, whatever an event says of it.
func TestDeletedApp(t *testing.T) {
	t.Parallel()
	e := start(t)
	if _, err := e.js.CreateStream(t.Context(), jetstream.StreamConfig{Name: "WARD_EVENTS", Subjects: []string{"ward.events.>"}}); err != nil {
		t.Fatal(err)
	}
	of := func(app string) map[string]int {
		t.Helper()
		left := map[string]int{}
		tables, err := e.db.QueryContext(t.Context(), "SELECT table_name FROM information_schema.columns WHERE table_schema = current_schema() AND column_name = 'app_id'")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tables.Close() }()
		var names []string
		for tables.Next() {
			var name string
			if err := tables.Scan(&name); err != nil {
				t.Fatal(err)
			}
			names = append(names, name)
		}
		if err := tables.Err(); err != nil {
			t.Fatal(err)
		}
		for _, name := range names {
			if n := e.count("SELECT count(*) FROM "+name+" WHERE app_id = $1", app); n > 0 {
				left[name] = n
			}
		}
		return left
	}
	for i := range 5 {
		post := e.post("ann", murmursdk.Everyone("text"))
		e.comment("bo", post, "")
		e.hide("ann", fmt.Sprint("u", i), 1, true)
		e.members("a"+strconv.Itoa(i), 1, "ann", "bo")
		if _, err := e.Subscribe(e.as("v"+strconv.Itoa(i)), &murmurv1.SubscribeRequest{UserId: "ann"}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.AddReaction(e.as("bo"), &murmurv1.AddReactionRequest{PostId: post, Reaction: "like"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := e.blog.PostAs(t.Context(), "ann", "1", murmursdk.Everyone("text")); err != nil {
		t.Fatal(err)
	}
	before, other := of(shop), of(blog)
	if len(before) < 10 || len(other) == 0 {
		t.Fatalf("before: %v, %v", before, other)
	}
	body := func(at time.Time) []byte {
		return encode(wardevent.Message[wardevent.AppData]{Type: wardevent.AppDeleted, Timestamp: at, Data: wardevent.AppData{AppID: shop}})
	}

	// ward still has it: an old event is wrong, and one of now is asked about again.
	if got := e.ward("evt_old", body(time.Now().Add(-time.Hour)), e.hooks); got != http.StatusNoContent {
		t.Errorf("an old event: %d", got)
	}
	if got := e.ward("evt_new", body(time.Now()), e.hooks); got != http.StatusInternalServerError {
		t.Errorf("an event before ward says so itself: %d", got)
	}
	if after := of(shop); !maps.Equal(before, after) {
		t.Fatalf("what ward still has: %v, of %v", after, before)
	}

	e.atWard.delete(shop)
	if _, err := e.js.Publish(t.Context(), wardevent.Subject("", shop, wardevent.AppDeleted), body(time.Now())); err != nil {
		t.Fatal(err)
	}
	e.eventually("everything of the app to go", func() bool { return len(of(shop)) == 0 })
	if after := of(blog); !maps.Equal(other, after) {
		t.Errorf("another app has %v, of %v", after, other)
	}
	_, err := e.ListPosts(e.as("ann"), &murmurv1.ListPostsRequest{})
	e.expect("a token of the deleted app", err, "MURMUR_UNKNOWN_APP")
	if n := e.count("SELECT count(*) FROM murmur_audit WHERE stream = $1 AND action = 'app.delete' AND actor_id = 'ward'", shop); n != 1 {
		t.Errorf("%d records of it", n)
	}
	// Told again, by webhook, there is nothing to do.
	if got := e.ward("evt_new", body(time.Now()), e.hooks); got != http.StatusNoContent {
		t.Errorf("told again: %d", got)
	}
}

// A database restored from a backup of before a user was deleted has them
// again, and ward does not tell of it twice: once murmur's consumers of
// ward's stream are deleted, murmur hears it all again, as the README says.
func TestDeletedUserAfterRestore(t *testing.T) {
	t.Parallel()
	e := start(t)
	stream, err := e.js.CreateStream(t.Context(), jetstream.StreamConfig{Name: "WARD_EVENTS", Subjects: []string{"ward.events.>"}})
	if err != nil {
		t.Fatal(err)
	}
	left := func() int { return e.count("SELECT count(*) FROM posts WHERE author = 'over' AND deleted_at IS NULL") }
	e.post("over", murmursdk.Everyone("text"))
	if _, err := e.js.Publish(t.Context(), wardevent.Subject("", shop, wardevent.UserDeleted), deleted(shop, "over")); err != nil {
		t.Fatal(err)
	}
	e.eventually("the post to go", func() bool { return left() == 0 })

	if _, err := e.db.ExecContext(t.Context(), "DELETE FROM people WHERE user_id = 'over'"); err != nil {
		t.Fatal(err)
	}
	// By the backend: a token of theirs is refused, whatever the database says.
	if _, _, err := e.shop.PostAs(t.Context(), "over", "restored", murmursdk.Everyone("text")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if left() != 1 {
		t.Fatal("the restored post went by itself")
	}
	n := 0
	for name := range stream.ConsumerNames(t.Context()).Name() {
		if err := stream.DeleteConsumer(t.Context(), name); err != nil {
			t.Fatal(err)
		}
		t.Log("deleted the consumer", name)
		n++
	}
	if n != 2 { // one shared, one of this murmur alone
		t.Errorf("%d consumers", n)
	}
	e.eventually("the restored post to go", func() bool { return left() == 0 })
}

// The secrets of ward's webhooks change without a restart; other changes
// wait for one.
func TestReload(t *testing.T) {
	t.Parallel()
	e := start(t)
	next := hail.NewSecret()
	config, err := os.ReadFile(e.config)
	if err != nil {
		t.Fatal(err)
	}
	reload := func(old, new string) {
		t.Helper()
		config = bytes.Replace(config, []byte(old), []byte(new), 1)
		if err := os.WriteFile(e.config, config, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := hangUp(); err != nil {
			t.Fatal(err)
		}
	}
	if got := e.ward("evt_1", deleted(blog, "x"), next); got != http.StatusUnauthorized {
		t.Fatalf("a secret of tomorrow: %d", got)
	}
	reload(e.hooks.Encode(), next.Encode())
	e.eventually("the new secret", func() bool { return e.ward("evt_1", deleted(blog, "x"), next) == http.StatusNoContent })
	reload(`batch = 3`, `batch = 4`)
	e.eventually("a warning", func() bool { return strings.Contains(e.log.String(), "takes effect after a restart") })
}

func hangUp() error {
	p, err := os.FindProcess(os.Getpid())
	if err != nil {
		return err
	}
	return p.Signal(hup)
}
