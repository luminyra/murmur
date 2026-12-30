package murmur_test

import (
	"context"
	"fmt"
	"log"
	"net/http"

	"github.com/luminyra/murmur/event"
	murmur "github.com/luminyra/murmur/sdk/go"
)

// A backend whose users made friends tells murmur so. Each side's friends
// are an audience, to which that user alone posts, and the revision is the
// version of the friendship's row.
func ExampleClient_SetMemberships() {
	client, err := murmur.Dial(murmur.ClientConfig{Address: "murmur.internal:9090", Key: "murmur_sk_..."})
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = client.Close() }()

	const version = 7
	_, err = client.SetMemberships(context.Background(),
		murmur.Membership{Audience: "friends:ann", UserID: "bo", Member: true, Revision: version},
		murmur.Membership{Audience: "friends:bo", UserID: "ann", Member: true, Revision: version},
	)
	if err != nil {
		log.Print(err) // Send it again: it takes effect once.
	}
}

// Tell the author of a post, and that of the comment it answers, of a new
// comment.
func ExampleWebhook() {
	handler, err := murmur.Webhook{
		Secrets: []string{"whsec_MDEyMzQ1Njc4OWFiY2RlZg=="},
		CommentCreated: func(_ context.Context, m event.Message[event.CommentData]) error {
			for _, user := range []string{m.Data.PostAuthorID, m.Data.ReplyToAuthorID} {
				if user != "" && user != m.Data.AuthorID {
					fmt.Println("notify", user) // m.ID and user make it once.
				}
			}
			return nil
		},
	}.Handler()
	if err != nil {
		log.Fatal(err)
	}
	http.Handle("POST /hooks/murmur", handler)
}

func ExampleEvents_Handle() {
	events := murmur.Events{PostDeleted: func(_ context.Context, m event.Message[event.PostData]) error {
		fmt.Println(m.Data.PostID, m.Data.DeletedBy, m.Data.Reason)
		return nil
	}}
	body := `{"type":"post.deleted","data":{"postId":"pst_1","deletedBy":"backend","reason":"spam"}}`
	if err := events.Handle(context.Background(), "evt_1", []byte(body)); err != nil {
		log.Fatal(err)
	}
	// Output: pst_1 backend spam
}
