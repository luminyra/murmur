//go:build integration

package persistence_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/luminyra/cask"
	"github.com/luminyra/cask/casktest"
	"github.com/luminyra/murmur/internal/adapter/persistence"
	"github.com/luminyra/murmur/internal/adapter/persistence/migrations"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

const app = "shop"

// served are the rules of apps by ID.
type served map[string]feeds.App

func (s served) App(id string) feeds.App { return s[id] }

func (s served) Has(id string) bool { _, ok := s[id]; return ok }

func open(t *testing.T) (*cask.DB, *feeds.Service) {
	t.Helper()
	db := casktest.Open(t, "MURMUR_TEST_DATABASE_URL", migrations.FS)
	if _, err := db.Pool().ExecContext(t.Context(), "INSERT INTO apps (app_id, enabled, settings, revision, created_at, updated_at) SELECT a, true, '{}', 1, now(), now() FROM unnest(ARRAY[$1, 'users', 'blog']) a", app); err != nil {
		t.Fatal(err)
	}
	return db, &feeds.Service{
		Store: persistence.New(db), Apps: served{app: {Reactions: []feeds.Reaction{{Name: "like"}}}, "users": {UserSubscriptions: true}},
		MaxMembers: 100_000, MaxSubscriptions: 2_000,
	}
}

// change is one call of a backend about the audience, and what it says.
type change struct {
	kind     string // put, delete, replace, member
	revision int64
	settings feed.Settings
	users    []string // the members of a replacement, or the one user
	on       bool
	parts    int
}

// history makes the changes of an audience that a backend whose revisions
// rise might make: of one revision there may be several kinds, and never two
// different ones of a kind.
func history(r *rand.Rand, users []string) []change {
	var all []change
	for revision := int64(1); revision <= 14; revision++ {
		if r.IntN(8) == 0 {
			all = append(all, change{kind: "delete", revision: revision})
		}
		if r.IntN(4) == 0 {
			owner := users[r.IntN(len(users))]
			all = append(all, change{kind: "put", revision: revision, settings: feed.Settings{Owner: owner, Posting: feed.PostingOwner}})
		}
		if r.IntN(4) == 0 {
			var set []string
			for _, u := range users {
				if r.IntN(2) == 0 {
					set = append(set, u)
				}
			}
			all = append(all, change{kind: "replace", revision: revision, users: set, parts: 1 + r.IntN(3)})
		}
		for _, u := range users {
			if r.IntN(4) == 0 {
				all = append(all, change{kind: "member", revision: revision, users: []string{u}, on: r.IntN(2) == 0})
			}
		}
	}
	return all
}

// settled is what the changes come to, in whatever order they arrive.
type settled struct {
	exists           bool
	revision         int64
	settings         feed.Settings
	members          []string
	settingsAt, last int64
}

// model works out what the documentation promises: of each user, and of the
// settings, the highest revision stands; a deletion wins over what else has
// its revision, and a replacement over single memberships.
func model(all []change, users []string) settled {
	var deleted, replaced, put, top int64
	set, settings, single := map[string]bool{}, feed.Settings{Posting: feed.PostingBackend}, map[string]change{}
	for _, c := range all {
		if c.kind == "delete" {
			deleted = max(deleted, c.revision)
		}
		top = max(top, c.revision)
	}
	for _, c := range all {
		if c.revision <= deleted {
			continue
		}
		switch c.kind {
		case "put":
			if c.revision > put {
				put, settings = c.revision, c.settings
			}
		case "replace":
			if c.revision > replaced {
				replaced, set = c.revision, map[string]bool{}
				for _, u := range c.users {
					set[u] = true
				}
			}
		case "member":
			if c.revision > single[c.users[0]].revision {
				single[c.users[0]] = c
			}
		}
	}
	out := settled{exists: top > deleted, revision: top, settings: settings, settingsAt: put, last: max(replaced, deleted)}
	for _, u := range users {
		if x := single[u]; x.revision > replaced {
			if x.on {
				out.members = append(out.members, u)
			}
		} else if set[u] {
			out.members = append(out.members, u)
		}
	}
	return out
}

func send(ctx context.Context, s *feeds.Service, name string, c change, part int) error {
	var err error
	switch c.kind {
	case "put":
		_, err = s.PutAudience(ctx, feeds.PutAudience{App: app, Name: name, Settings: c.settings, Revision: c.revision})
	case "delete":
		_, err = s.DeleteAudience(ctx, feeds.DeleteAudience{App: app, Name: name, Revision: c.revision})
	case "member":
		_, err = s.SetMemberships(ctx, app, []feeds.Membership{{Audience: name, User: c.users[0], On: c.on, Revision: c.revision}})
	case "replace":
		var users []string
		for i, u := range c.users {
			if i%c.parts == part {
				users = append(users, u)
			}
		}
		_, err = s.ReplaceMembers(ctx, feeds.ReplaceMembers{App: app, Name: name, Revision: c.revision, Users: users, Part: part, Parts: c.parts})
	}
	return err
}

// The changes of an audience come to the same whatever the order in which
// they arrive, however often, and also when they arrive at once.
func TestAudienceConverges(t *testing.T) {
	t.Parallel()
	db, s := open(t)
	users := []string{"u1", "u2", "u3", "u4", "u5"}
	type call struct {
		change
		part int
	}
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 7))
		all := history(r, users)
		want := model(all, users)
		for order := range 4 {
			name := fmt.Sprintf("a:%d:%d", seed, order)
			var calls []call
			for _, c := range all {
				for part := range max(c.parts, 1) {
					calls = append(calls, call{c, part})
					if r.IntN(3) == 0 {
						calls = append(calls, call{c, part})
					}
				}
			}
			r.Shuffle(len(calls), func(i, j int) { calls[i], calls[j] = calls[j], calls[i] })
			workers := 1
			if order == 3 {
				workers = 8
			}
			var wg sync.WaitGroup
			for w := range workers {
				wg.Go(func() {
					for i := w; i < len(calls); i += workers {
						if err := send(t.Context(), s, name, calls[i].change, calls[i].part); err != nil {
							t.Error(err)
						}
					}
				})
			}
			wg.Wait()
			got := settled{settings: feed.Settings{Posting: feed.PostingBackend}}
			a, err := s.GetAudience(t.Context(), app, name)
			switch {
			case errors.Is(err, feed.ErrNotFound):
				got.revision = want.revision // not told of a deleted one
				got.last = want.last
			case err != nil:
				t.Fatal(err)
			default:
				got = settled{exists: true, revision: a.Revision, settings: a.Settings, settingsAt: a.SettingsAt, last: a.MembersAt}
			}
			if got.members, err = db.List[string](t.Context(), `SELECT m.user_id FROM memberships m JOIN audiences a ON a.app_id = m.app_id AND a.key = m.audience_key
				WHERE a.app_id = 'shop' AND a.name = @name AND m.member ORDER BY 1`, cask.Args{"name": name}); err != nil {
				t.Fatal(err)
			}
			if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) || int(a.Members) != len(got.members) {
				t.Fatalf("seed %d, order %d: %+v (%d counted), want %+v\n%+v", seed, order, got, a.Members, want, calls)
			}
		}
	}
	for table, stmt := range map[string]string{
		"memberships": "SELECT count(*) FROM memberships m WHERE NOT EXISTS (SELECT 1 FROM audiences a WHERE a.app_id = m.app_id AND a.key = m.audience_key)",
	} {
		if n, err := db.Get[int](t.Context(), stmt); err != nil || n != 0 {
			t.Errorf("%d %s of no audience, %v", n, table, err)
		}
	}
}

// Pairs and subscriptions settle on the highest revision, in any order, and
// the counts are those of the rows.
func TestPairsAndSubscriptionsConverge(t *testing.T) {
	t.Parallel()
	db, s := open(t)
	users := []string{"u1", "u2", "u3", "u4"}
	r := rand.New(rand.NewPCG(1, 2))
	type link struct{ a, b string }
	var pairs []feeds.HiddenPair
	var subs []feeds.SubscriptionChange
	hidden, active := map[link]feed.State{}, map[link]feed.State{}
	for revision := int64(1); revision <= 40; revision++ {
		a, b := users[r.IntN(4)], users[r.IntN(4)]
		if a == b {
			continue
		}
		state := feed.State{On: r.IntN(2) == 0, Revision: revision}
		if r.IntN(2) == 0 {
			pairs = append(pairs, feeds.HiddenPair{User: a, Peer: b, State: state})
			hidden[link{min(a, b), max(a, b)}] = state
		} else {
			subs = append(subs, feeds.SubscriptionChange{Subscriber: a, Author: b, State: state})
			active[link{a, b}] = state
		}
	}
	var wg sync.WaitGroup
	for w := range uint64(8) {
		wg.Go(func() {
			r := rand.New(rand.NewPCG(3, w))
			pairs, subs := slices.Clone(pairs), slices.Clone(subs)
			r.Shuffle(len(pairs), func(i, j int) { pairs[i], pairs[j] = pairs[j], pairs[i] })
			r.Shuffle(len(subs), func(i, j int) { subs[i], subs[j] = subs[j], subs[i] })
			for batch := range slices.Chunk(pairs, 5) {
				if _, err := s.SetHiddenPairs(t.Context(), app, batch); err != nil {
					t.Error(err)
				}
			}
			for batch := range slices.Chunk(subs, 5) {
				if _, err := s.SetSubscriptions(t.Context(), app, batch); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	store := persistence.New(db)
	for p, state := range hidden {
		for _, x := range []link{p, {p.b, p.a}} {
			if got, err := store.Hidden(t.Context(), app, x.a, x.b); err != nil || got != state.On {
				t.Errorf("%v hidden: %v, %v", x, got, err)
			}
		}
	}
	for _, u := range users {
		var subscribers, subscriptions int64
		for e, state := range active {
			if state.On && e.a == u {
				subscriptions++
			}
			if state.On && e.b == u {
				subscribers++
			}
		}
		// As seen by themselves, whom no pair hides.
		if p, err := s.GetPerson(t.Context(), feeds.User{App: app, ID: u}, u); err != nil || p.Subscribers != subscribers || p.Subscriptions != subscriptions {
			t.Errorf("%s: %+v, %v; want %d, %d", u, p, err, subscribers, subscriptions)
		}
	}
}

// What each item of a call came to.
func TestOutcomes(t *testing.T) {
	t.Parallel()
	_, s := open(t)
	s.MaxMembers, s.MaxSubscriptions = 2, 1
	member := func(user string, on bool, revision int64) feeds.Membership {
		return feeds.Membership{Audience: "a", User: user, On: on, Revision: revision}
	}
	check := func(what string, got []feed.Outcome, err error, want ...feed.Outcome) {
		t.Helper()
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v, %v; want %v", what, got, err, want)
		}
	}
	got, err := s.SetMemberships(t.Context(), app, []feeds.Membership{
		member("u1", true, 5), member("u1", true, 5), member("u1", false, 5), member("u1", false, 4), member("u2", true, 5), member("u3", true, 5), member("u1", false, 6), member("u3", true, 6),
	})
	check("memberships", got, err, feed.Applied, feed.Unchanged, feed.Conflict, feed.Stale, feed.Applied, feed.Limited, feed.Applied, feed.Applied)
	replace := func(revision int64, users ...string) (feed.Outcome, error) {
		return s.ReplaceMembers(t.Context(), feeds.ReplaceMembers{App: app, Name: "a", Revision: revision, Users: users})
	}
	for _, x := range []struct {
		revision int64
		want     feed.Outcome
	}{{8, feed.Applied}, {8, feed.Unchanged}, {7, feed.Stale}} {
		o, err := replace(x.revision, "u1")
		check("replace", []feed.Outcome{o}, err, x.want)
	}
	if _, err := replace(9, "u1", "u2", "u3"); !errors.Is(err, feed.ErrInvalid) {
		t.Errorf("too many members: %v", err)
	}
	got, err = s.SetMemberships(t.Context(), app, []feeds.Membership{member("u1", true, 8), member("u1", false, 8), member("u4", false, 8)})
	check("at the replacement's revision", got, err, feed.Unchanged, feed.Stale, feed.Unchanged)

	put := func(p feed.Posting, revision int64) feed.Outcome {
		t.Helper()
		o, err := s.PutAudience(t.Context(), feeds.PutAudience{App: app, Name: "a", Posting: p, Revision: revision})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	check("settings", []feed.Outcome{put(feed.PostingMembers, 9), put(feed.PostingMembers, 9), put(feed.PostingBackend, 9), put(feed.PostingBackend, 3)}, nil,
		feed.Applied, feed.Unchanged, feed.Conflict, feed.Stale)

	part := func(revision int64, part, parts int, users ...string) feed.Outcome {
		t.Helper()
		o, err := s.ReplaceMembers(t.Context(), feeds.ReplaceMembers{App: app, Name: "a", Revision: revision, Users: users, Part: part, Parts: parts})
		if err != nil {
			t.Fatal(err)
		}
		return o
	}
	check("parts", []feed.Outcome{part(20, 1, 2, "u2"), part(20, 1, 2, "u2"), part(20, 0, 3), part(20, 0, 2, "u1", "u2"), part(20, 1, 2, "u2")}, nil,
		feed.Pending, feed.Pending, feed.Conflict, feed.Applied, feed.Unchanged)
	if a, err := s.GetAudience(t.Context(), app, "a"); err != nil || a.Members != 2 || a.MembersAt != 20 || a.Posting != feed.PostingMembers {
		t.Errorf("%+v, %v", a, err)
	}

	sub := func(author string, on bool, revision int64) feeds.SubscriptionChange {
		return feeds.SubscriptionChange{Subscriber: "u1", Author: author, On: on, Revision: revision}
	}
	got, err = s.SetSubscriptions(t.Context(), app, []feeds.SubscriptionChange{sub("x", true, 1), sub("y", true, 2), sub("x", false, 3), sub("y", true, 4), sub("x", true, 2)})
	check("subscriptions", got, err, feed.Applied, feed.Limited, feed.Applied, feed.Applied, feed.Stale)
	if _, err := s.SetSubscriptions(t.Context(), "users", []feeds.SubscriptionChange{sub("x", true, 1)}); !errors.Is(err, feed.ErrByUsers) {
		t.Errorf("a backend among users: %v", err)
	}
	if _, err := s.Subscribe(t.Context(), feeds.User{App: app, ID: "u1"}, "x", true); !errors.Is(err, feed.ErrByBackend) {
		t.Errorf("a user by the backend's subscriptions: %v", err)
	}
	me := feeds.User{App: "users", ID: "u1"}
	for _, x := range []struct {
		author string
		on     bool
		want   error
	}{{"x", true, nil}, {"x", true, nil}, {"y", true, feed.ErrTooManySubs}, {"x", false, nil}, {"y", true, nil}} {
		if _, err := s.Subscribe(t.Context(), me, x.author, x.on); !errors.Is(err, x.want) {
			t.Errorf("subscribe to %s, %v: %v", x.author, x.on, err)
		}
	}
}

// A bound that an app lowers holds for what is new, from its users and its
// backend alike. What was taken before stays, and a retry of it returns it.
func TestLoweredBounds(t *testing.T) {
	t.Parallel()
	_, s := open(t)
	ctx, me := t.Context(), feeds.User{App: "users", ID: "u1"}
	long := feed.Content{Text: "long", Tags: []string{"a", "b"}, Visibility: feed.Everyone}
	first, _, err := s.CreatePost(ctx, me, "1", long)
	if err != nil {
		t.Fatal(err)
	}
	comment, _, err := s.AddComment(ctx, me, first.ID, "1", "long", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, author := range []string{"x", "y"} {
		if _, err := s.Subscribe(ctx, me, author, true); err != nil {
			t.Fatal(err)
		}
	}
	s.Apps = served{"users": {UserSubscriptions: true, Bounds: feed.Bounds{feed.PostText: 3, feed.CommentText: 3, feed.PostTags: 1, feed.Subscriptions: 1}}}

	if p, again, err := s.CreatePost(ctx, me, "1", long); err != nil || !again || p.ID != first.ID || p.Text != "long" {
		t.Errorf("a retry of a post: %+v, %v, %v", p, again, err)
	}
	if c, again, err := s.AddComment(ctx, me, first.ID, "1", "long", ""); err != nil || !again || c.ID != comment.ID {
		t.Errorf("a retry of a comment: %+v, %v, %v", c, again, err)
	}
	if _, _, err := s.CreatePost(ctx, me, "2", long); !errors.Is(err, feed.ErrInvalid) {
		t.Errorf("a long post: %v", err)
	}
	if _, _, err := s.CreatePostAs(ctx, me.App, me.ID, "2", long); !errors.Is(err, feed.ErrInvalid) {
		t.Errorf("a long post by the backend: %v", err)
	}
	if _, _, err := s.AddComment(ctx, me, first.ID, "2", "long", ""); !errors.Is(err, feed.ErrInvalid) {
		t.Errorf("a long comment: %v", err)
	}
	if _, err := s.Subscribe(ctx, me, "z", true); !errors.Is(err, feed.ErrTooManySubs) {
		t.Errorf("one more subscription: %v", err)
	}
	if p, err := s.GetPerson(ctx, me, me.ID); err != nil || p.Subscriptions != 2 {
		t.Errorf("the subscriptions of before: %+v, %v", p, err)
	}
	if err := s.DeletePost(ctx, me, first.ID); err != nil {
		t.Errorf("delete the long post: %v", err)
	}
}

// An audience of 100,000 members: replaced in parts that arrive in any
// order, changed, read and deleted.
func TestLargeAudience(t *testing.T) {
	t.Parallel()
	db, s := open(t)
	const parts = 10
	users := make([]string, 100_000)
	for i := range users {
		users[i] = fmt.Sprintf("0b6f0e7a-6c1d-4d6e-9c51-%012d", i)
	}
	timed := func(what string, fn func() error) {
		t.Helper()
		start := time.Now()
		if err := fn(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		t.Logf("%s: %v", what, time.Since(start).Round(time.Millisecond))
	}
	replace := func(revision int64, users []string) error {
		for _, part := range rand.New(rand.NewPCG(1, 1)).Perm(parts) {
			o, err := s.ReplaceMembers(t.Context(), feeds.ReplaceMembers{App: app, Name: "everyone", Revision: revision, Users: users[part*10_000 : (part+1)*10_000], Part: part, Parts: parts})
			if err != nil || o != feed.Pending && o != feed.Applied {
				return fmt.Errorf("%v, %w", o, err)
			}
		}
		return nil
	}
	count := func(want int64) {
		t.Helper()
		if a, err := s.GetAudience(t.Context(), app, "everyone"); err != nil || a.Members != want {
			t.Fatalf("%+v, %v; want %d members", a, err, want)
		}
	}
	timed("replaced", func() error { return replace(1, users) })
	count(100_000)
	if o, err := s.SetMemberships(t.Context(), app, []feeds.Membership{{Audience: "everyone", User: "one-more", On: true, Revision: 2}}); err != nil || o[0] != feed.Limited {
		t.Errorf("one more: %v, %v", o, err)
	}
	timed("replaced by the same", func() error { return replace(3, users) })
	slices.Reverse(users)
	next := slices.Clone(users)
	for i := range 1_000 {
		next[i*100] = fmt.Sprintf("new-%d", i)
	}
	timed("a hundredth replaced", func() error { return replace(4, next) })
	count(100_000)
	if _, _, err := s.CreatePostAs(t.Context(), app, "official", "r", feed.Content{Text: "hello", Visibility: feed.ToAudiences, Audiences: []string{"everyone"}}); err != nil {
		t.Fatal(err)
	}
	reader := feeds.User{App: app, ID: "new-7"}
	timed("read", func() error {
		p, err := s.ListPosts(t.Context(), reader, feeds.PostFilter{}, feeds.Page{})
		if err == nil && len(p.Items) != 1 {
			err = fmt.Errorf("%d posts", len(p.Items))
		}
		return err
	})
	timed("deleted", func() error {
		_, err := s.DeleteAudience(t.Context(), feeds.DeleteAudience{App: app, Name: "everyone", Revision: 5})
		return err
	})
	if p, err := s.ListPosts(t.Context(), reader, feeds.PostFilter{}, feeds.Page{}); err != nil || len(p.Items) != 0 {
		t.Errorf("after the deletion: %v, %v", p, err)
	}
	if n, err := db.Get[int](t.Context(), "SELECT count(*) FROM memberships"); err != nil || n != 0 {
		t.Errorf("%d memberships left, %v", n, err)
	}
}

// Every part of an audience belongs to its app.
func TestAudiencesByApp(t *testing.T) {
	t.Parallel()
	_, s := open(t)
	s.Apps = served{app: s.Apps.App(app), "blog": {}}
	for _, a := range []string{app, "blog"} {
		if _, err := s.ReplaceMembers(t.Context(), feeds.ReplaceMembers{App: a, Name: "team", Revision: 1, Users: []string{"in-" + a}}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.CreatePostAs(t.Context(), a, "x", "r", feed.Content{Text: a, Visibility: feed.ToAudiences, Audiences: []string{"team"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, a := range []string{app, "blog"} {
		for _, member := range []string{"in-" + app, "in-blog"} {
			got, err := s.ListPosts(t.Context(), feeds.User{App: a, ID: member}, feeds.PostFilter{Audience: "team"}, feeds.Page{})
			if err != nil || len(got.Items) != 0 != (member == "in-"+a) {
				t.Errorf("%s in %s: %+v, %v", member, a, got, err)
			}
		}
	}
	if _, err := s.DeleteAudience(t.Context(), feeds.DeleteAudience{App: "blog", Name: "team", Revision: 9}); err != nil {
		t.Fatal(err)
	}
	if a, err := s.GetAudience(t.Context(), app, "team"); err != nil || a.Members != 1 {
		t.Errorf("after blog deleted its own: %+v, %v", a, err)
	}
}
