package settings

import (
	"errors"
	"slices"
	"testing"

	"github.com/luminyra/murmur/internal/domain/feed"
)

// Rules from before there were bounds are as they were: at the most of each.
func TestRulesWithoutBounds(t *testing.T) {
	r, err := Rules{}.Checked()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range feed.ContentBounds {
		if r.Bounds[b] != b.Most() {
			t.Errorf("%s is %d, want %d", b, r.Bounds[b], b.Most())
		}
	}
	if _, ok := r.Bounds[feed.Subscriptions]; ok {
		t.Error("the bound of subscriptions is not left to the configuration")
	}
	if fields := (Rules{}).filled().differing(r); len(fields) != 0 {
		t.Errorf("filling them in is a change of %v", fields)
	}
}

func TestBoundsOfRules(t *testing.T) {
	for _, c := range []struct {
		bound feed.Bound
		n     int
		valid bool
	}{
		{feed.PostText, 1, true}, {feed.PostText, 0, false}, {feed.PostText, feed.MaxPostText, true}, {feed.PostText, feed.MaxPostText + 1, false},
		{feed.CommentText, 0, false}, {feed.CommentText, feed.MaxCommentText + 1, false},
		{feed.PostFiles, 0, true}, {feed.PostFiles, -1, false}, {feed.PostFiles, feed.MaxAttachments + 1, false},
		{feed.PostTags, 0, true}, {feed.PostTags, feed.MaxTags + 1, false},
		{feed.Subscriptions, 1, true}, {feed.Subscriptions, 0, false},
	} {
		r := Rules{Bounds: feed.Bounds{c.bound: c.n}}
		if err := r.Validate(); (err == nil) != c.valid || err != nil && !errors.Is(err, feed.ErrInvalid) {
			t.Errorf("%s of %d: %v", c.bound, c.n, err)
		}
	}
	before := Rules{}.filled()
	after := Rules{Bounds: feed.Bounds{feed.PostFiles: 0, feed.Subscriptions: 5}}.filled()
	if got := after.differing(before); !slices.Equal(got, []string{"bounds.attachments", "bounds.subscriptions"}) {
		t.Errorf("changed: %v", got)
	}
}
