package outbound

import (
	"testing"
	"time"

	"github.com/luminyra/dove/envelope"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
)

// Every event says which app it is of, and whose post, comment or reaction it
// tells of.
func TestHeads(t *testing.T) {
	at := time.Date(2026, 12, 25, 8, 0, 0, 0, time.UTC)
	post := feed.Post{App: "shop", ID: "p1", Author: "ada", CreatedAt: at}
	comment := feed.Comment{App: "shop", ID: "c1", PostID: "p1", PostAuthor: "ada", Author: "bob", CreatedAt: at}
	for want, e := range map[string]writ.Event{
		"ada": post.Created(),
		"bob": comment.Created(),
		"eve": feed.FirstReaction("shop", "p1", "ada", "eve", "like", at),
	} {
		msgs, err := (&Events{}).Messages(t.Context(), e)
		if err != nil || len(msgs) != 1 {
			t.Fatal(msgs, err)
		}
		if h, err := envelope.HeadOf(msgs[0].Payload); err != nil || h.AppID != "shop" || h.UserID != want {
			t.Errorf("%s: %+v, %v; want the user %s", e.EventName(), h, err, want)
		}
	}
}
