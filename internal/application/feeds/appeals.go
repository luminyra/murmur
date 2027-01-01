package feeds

import (
	"context"
	"errors"

	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
)

// AddAppeal objects to the takedown ID of something of User's.
type AddAppeal struct {
	User
	ID, Text string
}

// Validate checks the ID; Appeal checks the text.
func (c AddAppeal) Validate() error { return feed.CheckID("id", c.ID) }

type addAppeal struct{ s *Service }

func (h addAppeal) Handle(ctx context.Context, c AddAppeal) (feed.Takedown, error) {
	s := h.s
	if err := s.present(ctx, c.User); err != nil {
		return feed.Takedown{}, err
	}
	t, err := s.Store.Takedown(ctx, c.App, c.ID)
	if err == nil && t.Author != c.User.ID {
		err = feed.ErrNotFound
	}
	if err != nil {
		return feed.Takedown{}, err
	}
	if !t.Appeal.At.IsZero() {
		if t.Appeal.Text != c.Text {
			return feed.Takedown{}, feed.ErrAppealed
		}
		return t, nil
	}
	t.Appeal = feed.Appeal{Text: c.Text, At: s.now()}
	if err := s.Store.SaveAppeal(ctx, t); err != nil {
		return feed.Takedown{}, err
	}
	writ.Raise(ctx, t.Appealed())
	return t, nil
}

// Appeal objects to a takedown of something of u's, and returns it. The same
// text again changes nothing.
func (s *Service) Appeal(ctx context.Context, u User, id, text string) (feed.Takedown, error) {
	text, err := feed.CleanText("text", text, feed.MaxAppeal, true)
	if err == nil && text == "" {
		err = feed.Invalid("text", "is required")
	}
	if err != nil {
		return feed.Takedown{}, err
	}
	return s.useCases().addAppeal.Handle(ctx, AddAppeal{u, id, text})
}

// SettleAppeal answers the appeal against the takedown ID for an operator.
type SettleAppeal struct {
	App, ID, Operator string
	Granted           bool
	Reply             string
}

// Validate checks the ID; AnswerAppeal checks the reply.
func (c SettleAppeal) Validate() error { return feed.CheckID("id", c.ID) }

type settleAppeal struct{ s *Service }

func (h settleAppeal) Handle(ctx context.Context, c SettleAppeal) (struct{}, error) {
	s, none := h.s, struct{}{}
	t, err := s.Store.Takedown(ctx, c.App, c.ID)
	if err == nil && t.Appeal.At.IsZero() {
		err = feed.ErrNotFound
	}
	if err != nil {
		return none, err
	}
	a := &t.Appeal
	if !a.SettledAt.IsZero() {
		if a.Granted != c.Granted {
			return none, feed.ErrAppealSettled
		}
		return none, nil
	}
	a.SettledAt, a.SettledBy, a.Granted, a.Reply = s.now(), c.Operator, c.Granted, c.Reply
	if err := s.Store.SaveAppeal(ctx, t); err != nil {
		return none, err
	}
	writ.Raise(ctx, t.Appealed())
	return none, s.audit(ctx, c.App, Settled{By: feed.ByOperator, ByID: c.Operator, Reason: c.Reply}, "appeal.settle", "appeal", c.ID,
		map[string]any{"granted": c.Granted, "author": t.Author, "post": t.PostID})
}

// AnswerAppeal runs the SettleAppeal command.
func (s *Service) AnswerAppeal(ctx context.Context, c SettleAppeal) error {
	reply, err := feed.CleanText("reply", c.Reply, feed.MaxReason, true)
	if err == nil && reply == "" {
		err = feed.Invalid("reply", "is required")
	}
	if err != nil {
		return err
	}
	c.Reply = reply
	_, err = s.useCases().settleAppeal.Handle(ctx, c)
	return err
}

// ListTakedowns lists what was taken down of User's, the latest first.
type ListTakedowns struct {
	User
	Page Page
}

func (s *Service) listTakedowns(ctx context.Context, q ListTakedowns) (Listed[feed.Takedown], error) {
	return List(q.Page, func(after Position, limit int) ([]feed.Takedown, error) {
		return s.Store.TakedownsOf(ctx, q.User, after, limit)
	}, func(t feed.Takedown) Position { return Position{At: t.At, ID: t.SubjectID()} })
}

// Takedowns lists a page of what was taken down of u's.
func (s *Service) Takedowns(ctx context.Context, u User, p Page) (Listed[feed.Takedown], error) {
	return s.useCases().listTakedowns.Handle(ctx, ListTakedowns{u, p})
}

// keepTakedown keeps a copy of what was taken down for its author to appeal,
// in an app that takes reports.
func (s *Service) keepTakedown(ctx context.Context, about feed.Case, to Settled) error {
	if len(s.Apps.App(about.App).ReportKinds) == 0 {
		return nil
	}
	return s.Store.AddTakedown(ctx, about.TakenDown(to.By, to.ByID, to.Reason, to.At))
}

// postOf returns the post that a comment is on, for whom it is.
func (s *Service) postOf(ctx context.Context, c feed.Comment) (feed.Post, error) {
	p, err := s.Store.Post(ctx, c.App, c.PostID)
	if errors.Is(err, feed.ErrNotFound) {
		// It was deleted and is not swept yet: nobody sees either any more.
		return feed.Post{Visibility: feed.AuthorOnly}, nil
	}
	return p, err
}
