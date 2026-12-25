package event_test

import (
	"errors"
	"testing"

	"github.com/luminyra/murmur/event"
)

func TestSubjects(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{event.Subject("", "shop", event.PostCreated), "murmur.events.shop.post.created"},
		{event.Subject("x", "shop", event.ReactionAdded), "x.shop.reaction.added"},
		{event.Subjects("", ""), "murmur.events.>"},
		{event.Subjects("x", "shop"), "x.shop.>"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	if len(event.Types) != 7 {
		t.Error(event.Types)
	}
}

func TestDecode(t *testing.T) {
	body := []byte(`{"type":"comment.deleted","data":{"appId":"shop","commentId":"c1","replyToAuthorId":"bo","deletedBy":"backend","reason":"spam"}}`)
	typ, err := event.TypeOf(body)
	if err != nil || typ != event.CommentDeleted {
		t.Fatal(typ, err)
	}
	m, err := event.Decode[event.CommentData]("e1", body)
	if err != nil || m.ID != "e1" || m.Data.CommentID != "c1" || m.Data.ReplyToAuthorID != "bo" || m.Data.DeletedBy != event.ByBackend || m.Data.Reason != "spam" {
		t.Fatal(m, err)
	}
	if _, err := event.TypeOf([]byte("{")); !errors.Is(err, event.ErrMalformed) {
		t.Error(err)
	}
	if _, err := event.Decode[event.PostData]("e", []byte(`{"data":[]}`)); !errors.Is(err, event.ErrMalformed) {
		t.Error(err)
	}
}
