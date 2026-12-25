package feeds

import (
	"context"
	"errors"

	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
)

// SettleCase closes every report of an open case for an operator, who
// dismisses them or takes down what was reported.
type SettleCase struct {
	App, ID, Operator string
	Resolution        feed.Resolution
	Reason            string
}

// Validate checks the ID and the resolution.
func (c SettleCase) Validate() error {
	if c.Resolution != feed.Dismissed && c.Resolution != feed.TakenDown {
		return feed.Invalid("resolution", "must be DISMISSED or TAKEN_DOWN")
	}
	return feed.CheckID("id", c.ID)
}

type settleCase struct{ s *Service }

func (h settleCase) Handle(ctx context.Context, c SettleCase) (struct{}, error) {
	s, none := h.s, struct{}{}
	about, err := s.Store.Case(ctx, c.App, c.ID)
	if err != nil {
		return none, err
	}
	if about.Resolution == "" && c.Resolution == feed.TakenDown {
		// Taking it down settles its reports. The author may have deleted it
		// before.
		if err := s.takeDown(ctx, about, c); err != nil && !errors.Is(err, feed.ErrNotFound) {
			return none, err
		}
	}
	if about.Resolution == "" {
		closed, err := s.closeCase(ctx, c.App, about.SubjectID(), Settled{c.Resolution, feed.ByOperator, c.Operator, c.Reason, s.now()})
		if err != nil || closed {
			return none, err
		}
		// It was settled just now, by taking it down or by someone else.
		if about, err = s.Store.Case(ctx, c.App, c.ID); err != nil {
			return none, err
		}
	}
	if about.Resolution != c.Resolution {
		return none, feed.ErrCaseSettled
	}
	return none, nil
}

func (s *Service) takeDown(ctx context.Context, about feed.Case, c SettleCase) error {
	var err error
	if about.Subject == feed.OfComment {
		_, err = deleteComment{s}.Handle(ctx, DeleteComment{App: c.App, ID: about.CommentID, User: c.Operator, By: feed.ByOperator, Reason: c.Reason})
	} else {
		_, err = deletePost{s}.Handle(ctx, DeletePost{App: c.App, ID: about.PostID, User: c.Operator, By: feed.ByOperator, Reason: c.Reason})
	}
	return err
}

// closeCase settles the open case of a post or a comment, and tells of it. It
// reports false when there is none.
func (s *Service) closeCase(ctx context.Context, app, subjectID string, to Settled) (bool, error) {
	c, err := s.Store.CloseCase(ctx, app, subjectID, to)
	if errors.Is(err, feed.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	writ.Raise(ctx, c.SettledBy(to.By, to.Reason, to.At))
	attrs := map[string]any{"resolution": string(to.Resolution), "reports": c.Reports, "author": c.Author, "post": c.PostID}
	if c.CommentID != "" {
		attrs["comment"] = c.CommentID
	}
	return true, s.audit(ctx, app, to, "case.settle", "case", c.ID, attrs)
}

// Settle runs the SettleCase command.
func (s *Service) Settle(ctx context.Context, c SettleCase) error {
	var err error
	if c.Resolution == feed.TakenDown {
		c.Reason, err = cleanReason(c.Reason)
	} else {
		c.Reason, err = feed.CleanText("reason", c.Reason, feed.MaxReason, false)
	}
	if err != nil {
		return err
	}
	_, err = s.useCases().settleCase.Handle(ctx, c)
	return err
}
