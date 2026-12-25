package outbound

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/luminyra/dove/envelope"
	"github.com/luminyra/murmur/event"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
)

// Every event says which app it is of, and whose post, comment or reaction it
// tells of.
func TestHeads(t *testing.T) {
	at := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	post := feed.Post{App: "shop", ID: "p1", Author: "ada", CreatedAt: at}
	comment := feed.Comment{App: "shop", ID: "c1", PostID: "p1", PostAuthor: "ada", Author: "bob", CreatedAt: at}
	for _, c := range []struct {
		want string
		e    writ.Event
	}{
		{"ada", post.Created()},
		{"bob", comment.Created()},
		{"eve", feed.FirstReaction("shop", "p1", "ada", "eve", "like", at)},
		{"fay", post.Case(at).Reported(feed.Report{Reporter: "fay"})},
		// Of a case, who wrote what it is about.
		{"bob", comment.Case(post, at).SettledBy(feed.ByOperator, "", at)},
	} {
		want, e := c.want, c.e
		msgs, err := (&Events{}).Messages(t.Context(), e)
		if err != nil || len(msgs) != 1 {
			t.Fatal(msgs, err)
		}
		if h, err := envelope.HeadOf(msgs[0].Payload); err != nil || h.AppID != "shop" || h.UserID != want {
			t.Errorf("%s: %+v, %v; want the user %s", e.EventName(), h, err, want)
		}
	}
}

// What an operator takes down is told of as the backend's, which receivers
// know, with a mark of its own.
func TestOperator(t *testing.T) {
	post := feed.Post{App: "shop", ID: "p1", Author: "ada"}
	comment := feed.Comment{App: "shop", ID: "c1", PostID: "p1", Author: "bob"}
	for by, operator := range map[feed.Actor]bool{feed.ByOperator: true, feed.ByBackend: false} {
		for _, e := range []writ.Event{post.DeletedBy(by, "spam", time.Now()), comment.DeletedBy(by, "spam", time.Now())} {
			msgs, err := (&Events{}).Messages(t.Context(), e)
			if err != nil || len(msgs) != 1 {
				t.Fatal(msgs, err)
			}
			var m event.Message[event.PostData]
			if err := json.Unmarshal(msgs[0].Payload, &m); err != nil || m.Data.DeletedBy != event.ByBackend || m.Data.Operator != operator || m.Data.Reason != "spam" {
				t.Errorf("%s by %s: %s, %v", e.EventName(), by, msgs[0].Payload, err)
			}
		}
	}
}
