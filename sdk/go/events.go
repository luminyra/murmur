package murmur

import (
	"context"
	"fmt"

	"github.com/luminyra/dove"
	"github.com/luminyra/dove/envelope"
	"github.com/luminyra/murmur/event"
)

// Events are the functions told of what murmur sends, by webhook or over
// NATS: Webhook takes them for the one, Dove and NewConsumer for the other.
//
// A function that returns an error makes murmur, or the broker, send the
// event again later. The same event may arrive twice, always with the same
// ID: drop one already handled. A nil function drops its events, and so are
// types murmur adds later.
type Events struct {
	// AppID is the app that the receiver serves. An event of any other fails
	// with event.ErrMalformed, so that it is logged and dropped. Empty takes
	// the events of every app.
	AppID string
	// PostCreated is told of a new post.
	PostCreated func(ctx context.Context, m event.Message[event.PostData]) error
	// PostDeleted is told of a post deleted, with its comments.
	PostDeleted func(ctx context.Context, m event.Message[event.PostData]) error
	// CommentCreated is told of a new comment or reply: notify the author of
	// the post, and that of the comment it answers.
	CommentCreated func(ctx context.Context, m event.Message[event.CommentData]) error
	// CommentDeleted is told of a comment deleted.
	CommentDeleted func(ctx context.Context, m event.Message[event.CommentData]) error
	// ReactionAdded is told of the first time a user set a public reaction
	// on a post.
	ReactionAdded func(ctx context.Context, m event.Message[event.ReactionData]) error
	// ReportCreated is told of a report that a user made, in an app whose
	// reports are on.
	ReportCreated func(ctx context.Context, m event.Message[event.ReportData]) error
	// ReportSettled is told once of all reports of a post or a comment that
	// were settled: those whose ReportCreated had its CaseID.
	ReportSettled func(ctx context.Context, m event.Message[event.SettledData]) error
	// AppealCreated is told of an appeal against a takedown, and
	// AppealSettled of its answer: tell its author.
	AppealCreated func(ctx context.Context, m event.Message[event.AppealData]) error
	AppealSettled func(ctx context.Context, m event.Message[event.AppealData]) error
}

// Handle gives the event of body, whose ID is id, to the function of its
// type. A body that is not an event is an error matching event.ErrMalformed.
func (e Events) Handle(ctx context.Context, id string, body []byte) error {
	t, err := event.TypeOf(body)
	if err != nil {
		return fmt.Errorf("murmur: %w", err)
	}
	if err := envelope.ForApp(body, e.AppID); err != nil {
		return fmt.Errorf("murmur: %w", err)
	}
	switch t {
	case event.PostCreated:
		return envelope.Deliver(ctx, id, body, e.PostCreated)
	case event.PostDeleted:
		return envelope.Deliver(ctx, id, body, e.PostDeleted)
	case event.CommentCreated:
		return envelope.Deliver(ctx, id, body, e.CommentCreated)
	case event.CommentDeleted:
		return envelope.Deliver(ctx, id, body, e.CommentDeleted)
	case event.ReactionAdded:
		return envelope.Deliver(ctx, id, body, e.ReactionAdded)
	case event.ReportCreated:
		return envelope.Deliver(ctx, id, body, e.ReportCreated)
	case event.ReportSettled:
		return envelope.Deliver(ctx, id, body, e.ReportSettled)
	case event.AppealCreated:
		return envelope.Deliver(ctx, id, body, e.AppealCreated)
	case event.AppealSettled:
		return envelope.Deliver(ctx, id, body, e.AppealSettled)
	}
	return nil
}

// Dove returns a dove handler of the events murmur publishes to NATS, whose
// message ID is the event's ID. A body that is not an event can never be
// handled, so its error is marked dove.Permanent.
func (e Events) Dove() dove.Handler { return dove.EventHandler(e.Handle, event.ErrMalformed) }

// NewConsumer returns a consumer that gives the events of src to e, such as
// a subscription of dove/nats to Subjects("", app). Start it, or run it with
// srv.
func NewConsumer(src dove.Source, e Events, cfg dove.ConsumerConfig) *dove.Consumer {
	return dove.NewConsumer(src, e.Dove(), cfg)
}

// Subjects returns the NATS subject filter of every event that murmur
// publishes of app under prefix, its events.subject_prefix: such as
// murmur.events.<app>.>. An empty prefix means event.DefaultSubjectPrefix,
// and an empty app takes every app's.
func Subjects(prefix, app string) string { return event.Subjects(prefix, app) }
