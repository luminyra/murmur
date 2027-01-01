package feeds

import (
	"context"
	"errors"

	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
)

// DeletePost deletes a post, as its author, as the backend or an operator for
// a reason, or because ward deleted the author. Its comments and reactions are out of
// sight at once; SweepPosts deletes them.
type DeletePost struct {
	App, ID string
	// User is who asks, when By is the author or an operator.
	User   string
	By     feed.Actor
	Reason string
}

// Validate checks the ID.
func (c DeletePost) Validate() error { return feed.CheckID("id", c.ID) }

type deletePost struct{ s *Service }

func (h deletePost) Handle(ctx context.Context, c DeletePost) (struct{}, error) {
	s, none := h.s, struct{}{}
	p, err := s.Store.Post(ctx, c.App, c.ID)
	if err != nil {
		return none, err
	}
	if c.By == feed.ByAuthor && p.Author != c.User {
		// Someone who may not see it does not learn that it is there.
		if _, err := s.Store.VisiblePost(ctx, User{c.App, c.User}, c.ID); err != nil {
			return none, err
		}
		return none, feed.ErrNotYours
	}
	now := s.now()
	deleted, err := s.Store.DeletePost(ctx, p, c.By, c.Reason, now)
	if err != nil || !deleted {
		return none, err
	}
	writ.Raise(ctx, p.DeletedBy(c.By, c.Reason, now))
	if c.By.TakesDown() {
		return none, s.tookDown(ctx, c.App, "post", p.Case(now), Settled{feed.TakenDown, c.By, c.User, c.Reason, now}, map[string]any{"author": p.Author})
	}
	return none, nil
}

// tookDown records that the backend or an operator took a post or a comment
// down, which settles the reports of it. about is a case of it, of which the
// author may appeal.
func (s *Service) tookDown(ctx context.Context, app, kind string, about feed.Case, to Settled, attrs map[string]any) error {
	if to.By == feed.ByBackend {
		to.ByID = app
	}
	if err := s.audit(ctx, app, to, kind+".delete", kind, about.SubjectID(), attrs); err != nil {
		return err
	}
	if err := s.keepTakedown(ctx, about, to); err != nil {
		return err
	}
	_, err := s.closeCase(ctx, app, about.SubjectID(), to)
	return err
}

// again tells that something was deleted before by who may delete it: that
// is no error.
func again(err error, mine func() (bool, error)) error {
	if !errors.Is(err, feed.ErrNotFound) {
		return err
	}
	ok, lookup := mine()
	if lookup != nil {
		return lookup
	}
	if ok {
		return nil
	}
	return err
}

// DeletePost deletes a post of u's.
func (s *Service) DeletePost(ctx context.Context, u User, id string) error {
	_, err := s.useCases().deletePost.Handle(ctx, DeletePost{App: u.App, ID: id, User: u.ID, By: feed.ByAuthor})
	return again(err, func() (bool, error) { return s.Store.WasPost(ctx, u.App, u.ID, id) })
}

// TakeDownPost deletes a post for the backend of app, or, unless that is
// empty, for an operator.
func (s *Service) TakeDownPost(ctx context.Context, app, id, operator, reason string) error {
	reason, err := cleanReason(reason)
	if err != nil {
		return err
	}
	_, err = s.useCases().deletePost.Handle(ctx, DeletePost{App: app, ID: id, User: operator, By: taker(operator), Reason: reason})
	return again(err, func() (bool, error) { return s.Store.WasPost(ctx, app, "", id) })
}

func taker(operator string) feed.Actor {
	if operator == "" {
		return feed.ByBackend
	}
	return feed.ByOperator
}

func cleanReason(reason string) (string, error) {
	reason, err := feed.CleanText("reason", reason, feed.MaxReason, false)
	if err == nil && reason == "" {
		err = feed.Invalid("reason", "is required")
	}
	return reason, err
}
