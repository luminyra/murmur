//go:build integration

package persistence_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// What was deleted is remembered for a while without its content, so that a
// late retry finds it, and then forgotten; what is not deleted stays.
func TestExpire(t *testing.T) {
	t.Parallel()
	db, s := open(t)
	now := time.Now()
	s.Now = func() time.Time { return now }
	count := func(table string) int {
		t.Helper()
		n, err := db.Get[int](t.Context(), "SELECT count(*) FROM "+table)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	ann, bo := feeds.User{App: app, ID: "ann"}, feeds.User{App: app, ID: "bo"}
	content := feed.Content{Text: "x", Visibility: feed.Everyone}
	kept, _, err := s.CreatePost(t.Context(), ann, "kept", content)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 7 {
		p, _, err := s.CreatePost(t.Context(), ann, fmt.Sprint(i), content)
		if err != nil {
			t.Fatal(err)
		}
		c, _, err := s.AddComment(t.Context(), bo, kept.ID, fmt.Sprint(i), "x", "")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.AddComment(t.Context(), bo, p.ID, fmt.Sprint("on", i), "x", ""); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(s.DeletePost(t.Context(), ann, p.ID), s.DeleteComment(t.Context(), bo, kept.ID, c.ID)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ReplaceMembers(t.Context(), feeds.ReplaceMembers{App: app, Name: "a", Revision: 1, Users: []string{"u"}, Parts: 2}); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(s.UserDeleted(t.Context(), feeds.User{App: app, ID: "gone"}), s.UserDeleted(t.Context(), feeds.User{App: "unserved", ID: "gone"})); err != nil {
		t.Fatal(err)
	}
	forgotten := func() int { t.Helper(); return count("people WHERE forgotten_at IS NOT NULL") }
	sweep := func(after time.Duration) {
		t.Helper()
		now = now.Add(after)
		if err := errors.Join(s.Forget(t.Context(), 3), s.Sweep(t.Context(), 3, feeds.Keep{Tombstones: 24 * time.Hour, Parts: 2 * time.Hour, Reports: 12 * time.Hour})); err != nil {
			t.Fatal(err)
		}
	}
	sweep(time.Second)
	// A user is looked after for a minute more, for what they were writing.
	if posts, comments, parts, people := count("posts"), count("comments"), count("audience_parts"), forgotten(); posts != 8 || comments != 7 || parts != 1 || people != 0 {
		t.Errorf("at once: %d posts, %d comments, %d parts, %d forgotten", posts, comments, parts, people)
	}
	if _, _, err := s.CreatePost(t.Context(), ann, "0", content); !errors.Is(err, feed.ErrNotFound) {
		t.Errorf("a late retry: %v", err)
	}
	sweep(3 * time.Hour)
	if parts, people := count("audience_parts"), forgotten(); parts != 0 || people != 1 {
		t.Errorf("after hours: %d parts, %d forgotten", parts, people)
	}
	sweep(48 * time.Hour)
	if posts, comments, people := count("posts"), count("comments"), count("people"); posts != 1 || comments != 0 || people != 0 {
		t.Errorf("after days: %d posts, %d comments, %d people", posts, comments, people)
	}
}

// Every input of the backend's calls is checked before anything changes.
func TestBounds(t *testing.T) {
	t.Parallel()
	db, s := open(t)
	long := strings.Repeat("x", feed.MaxID+1)
	on := feed.State{On: true, Revision: 1}
	for name, call := range map[string]func() error{
		"settings without a name": func() error {
			_, err := s.PutAudience(t.Context(), feeds.PutAudience{App: app, Posting: feed.PostingBackend, Revision: 1})
			return err
		},
		"settings without a revision": func() error {
			_, err := s.PutAudience(t.Context(), feeds.PutAudience{App: app, Name: "a", Posting: feed.PostingBackend})
			return err
		},
		"an owner's audience without one": func() error {
			_, err := s.PutAudience(t.Context(), feeds.PutAudience{App: app, Name: "a", Posting: feed.PostingOwner, Revision: 1})
			return err
		},
		"a deletion without a revision": func() error {
			_, err := s.DeleteAudience(t.Context(), feeds.DeleteAudience{App: app, Name: "a", Revision: -1})
			return err
		},
		"an audience without a name": func() error { _, err := s.GetAudience(t.Context(), app, ""); return err },
		"a comment without an ID":    func() error { _, err := s.GetComment(t.Context(), app, ""); return err },
		"too many members": func() error {
			_, err := s.ReplaceMembers(t.Context(), feeds.ReplaceMembers{App: app, Name: "a", Revision: 1, Users: make([]string, feeds.MaxPart+1)})
			return err
		},
		"a member's long ID": func() error {
			_, err := s.ReplaceMembers(t.Context(), feeds.ReplaceMembers{App: app, Name: "a", Revision: 1, Users: []string{long}})
			return err
		},
		"a part of too many": func() error {
			_, err := s.ReplaceMembers(t.Context(), feeds.ReplaceMembers{App: app, Name: "a", Revision: 1, Parts: feeds.MaxParts + 1})
			return err
		},
		"a part that is none": func() error {
			_, err := s.ReplaceMembers(t.Context(), feeds.ReplaceMembers{App: app, Name: "a", Revision: 1, Part: 2, Parts: 2})
			return err
		},
		"too many memberships": func() error {
			_, err := s.SetMemberships(t.Context(), app, make([]feeds.Membership, feeds.MaxChanges+1))
			return err
		},
		"a membership of no one": func() error {
			_, err := s.SetMemberships(t.Context(), app, []feeds.Membership{{Audience: "a", State: on}})
			return err
		},
		"a membership of nothing": func() error {
			_, err := s.SetMemberships(t.Context(), app, []feeds.Membership{{User: "u", State: on}})
			return err
		},
		"too many pairs": func() error {
			_, err := s.SetHiddenPairs(t.Context(), app, make([]feeds.HiddenPair, feeds.MaxChanges+1))
			return err
		},
		"a pair of one": func() error {
			_, err := s.SetHiddenPairs(t.Context(), app, []feeds.HiddenPair{{User: "u", Peer: "u", State: on}})
			return err
		},
		"half a pair": func() error {
			_, err := s.SetHiddenPairs(t.Context(), app, []feeds.HiddenPair{{User: "u", State: on}})
			return err
		},
		"no one's pair": func() error {
			_, err := s.SetHiddenPairs(t.Context(), app, []feeds.HiddenPair{{Peer: "u", State: on}})
			return err
		},
		"too many subscriptions": func() error {
			_, err := s.SetSubscriptions(t.Context(), app, make([]feeds.SubscriptionChange, feeds.MaxChanges+1))
			return err
		},
		"a subscription without a revision": func() error {
			_, err := s.SetSubscriptions(t.Context(), app, []feeds.SubscriptionChange{{Subscriber: "u", Author: "v"}})
			return err
		},
		"a user who subscribes to themselves": func() error {
			_, err := s.Subscribe(t.Context(), feeds.User{App: "users", ID: "u"}, "u", true)
			return err
		},
		"a user who subscribes to no one": func() error {
			_, err := s.Subscribe(t.Context(), feeds.User{App: "users", ID: "u"}, "", true)
			return err
		},
		"replies of the top": func() error {
			_, err := s.ListComments(t.Context(), feeds.User{App: app, ID: "u"}, "p", feeds.CommentFilter{ReplyTo: "c", Top: true}, feeds.Page{})
			return err
		},
		"a deletion without a reason": func() error { return s.TakeDownPost(t.Context(), app, "p", "", " ") },
		"a long reason": func() error {
			return s.TakeDownComment(t.Context(), app, "c", "", strings.Repeat("x", feed.MaxReason+1))
		},
	} {
		if err := call(); !errors.Is(err, feed.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, table := range []string{"audiences", "memberships", "hidden_pairs", "subscriptions", "people", "audience_parts"} {
		if n, err := db.Get[int](t.Context(), "SELECT count(*) FROM "+table); err != nil || n != 0 {
			t.Errorf("%d rows in %s, %v", n, table, err)
		}
	}
	if o, err := s.SetMemberships(t.Context(), app, nil); err != nil || !slices.Equal(o, []feed.Outcome{}) {
		t.Errorf("no memberships: %v, %v", o, err)
	}
}
