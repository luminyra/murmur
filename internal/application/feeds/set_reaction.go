package feeds

import (
	"context"

	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
)

// SetReaction sets one of the app's reactions on a post for User, or takes
// it back. Doing it twice changes nothing.
type SetReaction struct {
	User
	PostID, Reaction string
	Active           bool
}

// Validate checks the ID.
func (c SetReaction) Validate() error { return feed.CheckID("post_id", c.PostID) }

type setReaction struct{ s *Service }

// Handle returns the reaction as User sees it afterwards. The first time a
// user sets a public reaction is told of, and none after it, whatever came
// between.
func (h setReaction) Handle(ctx context.Context, c SetReaction) (ReactionView, error) {
	s := h.s
	kind, ok := s.Apps.App(c.App).reaction(c.Reaction)
	if !ok {
		return ReactionView{}, feed.ErrUnknownReaction
	}
	if err := s.present(ctx, c.User); err != nil {
		return ReactionView{}, err
	}
	p, err := s.Store.VisiblePost(ctx, c.User, c.PostID)
	if err != nil {
		return ReactionView{}, err
	}
	now := s.now()
	count, first, err := s.Store.SetReaction(ctx, c.User, p, c.Reaction, c.Active, now)
	if err != nil {
		return ReactionView{}, err
	}
	if kind.Private {
		return ReactionView{Name: c.Reaction, Mine: c.Active}, nil
	}
	if first {
		writ.Raise(ctx, feed.FirstReaction(c.App, p.ID, p.Author, c.ID, c.Reaction, now))
	}
	return ReactionView{Name: c.Reaction, Count: count, Mine: c.Active}, nil
}

// SetReaction sets a reaction of u's on a post, or takes it back.
func (s *Service) SetReaction(ctx context.Context, u User, postID, reaction string, active bool) (ReactionView, error) {
	if active {
		if err := s.allow(ctx, u, Reacting, nil); err != nil {
			return ReactionView{}, err
		}
	}
	return s.useCases().setReaction.Handle(ctx, SetReaction{User: u, PostID: postID, Reaction: reaction, Active: active})
}
