// Package outbound tells other services what happened in murmur. Its Commit
// layer runs each command in a transaction and stages the events the
// command raised with writsql: in the events outbox, which a relay
// publishes to NATS JetStream, and, those that an app's webhook endpoint
// takes, in hail's queue. No event carries what anyone wrote.
package outbound

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/luminyra/cask"
	"github.com/luminyra/dove"
	"github.com/luminyra/dove/outbox"
	"github.com/luminyra/hail"
	"github.com/luminyra/murmur/event"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
	"github.com/luminyra/writ/writsql"
)

// Enqueuer queues webhooks in the transaction of the context, as *hail.Queue
// does when given no transaction.
type Enqueuer interface {
	Enqueue(ctx context.Context, tx *sql.Tx, events ...hail.Event) error
}

// Counter counts the events by app and type.
type Counter interface {
	Raised(ctx context.Context, app, name string)
}

// Events maps murmur's domain events to the events other services receive.
type Events struct {
	// Prefix comes before the app and the type in each subject.
	Prefix string
	// Queue and Accepts send the events that an app's endpoint takes to it.
	Queue   Enqueuer
	Accepts func(app string, t event.Type) bool
	// Counter, when not nil, counts what was committed.
	Counter Counter
}

// Commit returns the transaction layer of murmur's commands. It runs the
// command in a transaction of db, in which it stages the messages of the
// command's events in box, unless that is nil, without writ's headers, and
// queues those an app's endpoint takes. The outbox must be built on db's
// pool; its relay is woken after the commit.
func (e *Events) Commit(db *cask.DB, box *outbox.Outbox) writ.Middleware {
	var sinks []writsql.Sink
	if box != nil {
		sinks = append(sinks, writsql.Outbox(db, box, e.Messages, writsql.WithoutHeaders()))
	}
	return writsql.CommitTo(db, append(sinks, e.queue, func(ctx context.Context, raised []writ.Event) error {
		if e.Counter != nil {
			db.AfterCommit(ctx, func(ctx context.Context) { e.count(ctx, raised) })
		}
		return nil
	})...)
}

func (e *Events) count(ctx context.Context, raised []writ.Event) {
	for _, ev := range raised {
		if out, ok := outward(ev); ok {
			e.Counter.Raised(ctx, out.app, string(out.typ))
		}
	}
}

// Messages maps a domain event to its event on NATS: on the subject of its
// app and type, keyed by the app and the post, with murmur's headers.
func (e *Events) Messages(_ context.Context, ev writ.Event) ([]dove.Message, error) {
	out, ok := outward(ev)
	if !ok {
		return nil, nil
	}
	payload, err := out.payload()
	if err != nil {
		return nil, err
	}
	return []dove.Message{{
		ID: out.id, Topic: event.Subject(e.Prefix, out.app, out.typ), Key: out.app + "\x00" + out.post, Payload: payload,
		Time: ev.OccurredAt(),
		Headers: map[string]string{
			dove.HeaderContentType: "application/json", event.HeaderType: string(out.typ), event.HeaderApp: out.app, event.HeaderPost: out.post,
		},
	}}, nil
}

// queue queues the events that an app's endpoint takes, with the same ID and
// payload as on NATS, in the transaction of ctx.
func (e *Events) queue(ctx context.Context, raised []writ.Event) error {
	if e.Queue == nil || e.Accepts == nil {
		return nil
	}
	var hooks []hail.Event
	for _, ev := range raised {
		out, ok := outward(ev)
		if !ok || !e.Accepts(out.app, out.typ) {
			continue
		}
		payload, err := out.payload()
		if err != nil {
			return err
		}
		hooks = append(hooks, hail.Event{ID: out.id, Tenant: out.app, Key: out.post, Type: string(out.typ), Payload: payload})
	}
	if len(hooks) == 0 {
		return nil
	}
	return e.Queue.Enqueue(ctx, nil, hooks...)
}

// outwardEvent is a domain event as others receive it.
type outwardEvent struct {
	id, app, post string
	typ           event.Type
	at            time.Time
	data          any
}

func (e outwardEvent) payload() ([]byte, error) {
	return json.Marshal(event.Message[any]{Type: e.typ, Timestamp: e.at, Data: e.data})
}

// outward returns the event others receive of ev, and false for one that is
// none of murmur's.
func outward(ev writ.Event) (outwardEvent, bool) {
	out := outwardEvent{typ: event.Type(ev.EventName()), at: ev.OccurredAt().UTC()}
	switch ev := ev.(type) {
	case *feed.PostChanged:
		p := ev.Post
		out.id, out.app, out.post = ev.ID, p.App, p.ID
		data := event.PostData{
			AppID: p.App, PostID: p.ID, AuthorID: p.Author, UserID: p.Author, Visibility: visibility(p.Visibility), Audiences: p.Audiences,
			CreateTime: p.CreatedAt.UTC(), DeletedBy: deletedBy(ev.By), Reason: ev.Reason, Operator: ev.By == feed.ByOperator,
		}
		for _, r := range p.Refs {
			data.Refs = append(data.Refs, event.Ref{Kind: r.Kind, ID: r.ID})
		}
		for _, a := range p.Attachments {
			data.Attachments = append(data.Attachments, event.Attachment{Key: a.Key, ContentType: a.ContentType})
		}
		out.data = data
	case *feed.CommentChanged:
		c := ev.Comment
		out.id, out.app, out.post = ev.ID, c.App, c.PostID
		out.data = event.CommentData{
			AppID: c.App, CommentID: c.ID, PostID: c.PostID, PostAuthorID: c.PostAuthor, AuthorID: c.Author, UserID: c.Author,
			ReplyTo: c.ReplyTo, ReplyToAuthorID: c.ReplyToAuthor, CreateTime: c.CreatedAt.UTC(),
			DeletedBy: deletedBy(ev.By), Reason: ev.Reason, Operator: ev.By == feed.ByOperator,
		}
	case *feed.ReactionSet:
		out.id, out.app, out.post = ev.ID, ev.App, ev.PostID
		out.data = event.ReactionData{
			AppID: ev.App, PostID: ev.PostID, PostAuthorID: ev.PostAuthor, UserID: ev.User, Reaction: ev.Reaction, CreateTime: ev.At.UTC(),
		}
	case *feed.ReportMade:
		c, r := ev.Case, ev.Report
		out.id, out.app, out.post = ev.ID, c.App, c.PostID
		out.data = event.ReportData{
			AppID: c.App, CaseID: c.ID, ReportID: r.ID, UserID: r.Reporter, PostID: c.PostID, CommentID: c.CommentID, AuthorID: c.Author,
			Kind: r.Kind, CreateTime: r.CreatedAt.UTC(),
		}
	case *feed.CaseSettled:
		c := ev.Case
		out.id, out.app, out.post = ev.ID, c.App, c.PostID
		out.data = event.SettledData{
			AppID: c.App, CaseID: c.ID, PostID: c.PostID, CommentID: c.CommentID, AuthorID: c.Author, UserID: c.Author,
			Resolution: event.Resolution(c.Resolution), Reason: ev.Reason, Operator: ev.By == feed.ByOperator, ReportCount: c.Reports, SettleTime: ev.At.UTC(),
		}
	case *feed.AppealChanged:
		t, a := ev.Takedown, ev.Takedown.Appeal
		out.id, out.app, out.post = ev.ID, t.App, t.PostID
		data := event.AppealData{AppID: t.App, PostID: t.PostID, CommentID: t.CommentID, UserID: t.Author, CreateTime: a.At.UTC()}
		if !a.SettledAt.IsZero() {
			at := a.SettledAt.UTC()
			data.Granted, data.Reply, data.SettleTime = a.Granted, a.Reply, &at
		}
		out.data = data
	default:
		return out, false
	}
	return out, true
}

// deletedBy names an operator as the backend, whose place they take, so that
// a receiver that knows of no operators handles what they take down.
func deletedBy(a feed.Actor) event.Actor {
	if a == feed.ByOperator {
		return event.ByBackend
	}
	return event.Actor(a)
}

func visibility(v feed.Visibility) string {
	switch v {
	case feed.ToAudiences:
		return event.Audiences
	case feed.AuthorOnly:
		return event.Author
	}
	return event.Everyone
}
