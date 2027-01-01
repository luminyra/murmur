package feeds

import (
	"context"

	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
)

// DeleteComment deletes a comment, as its author or the post's, as the
// backend or an operator for a reason, or because ward deleted the author.
// The replies to it stay.
type DeleteComment struct {
	App, ID string
	// PostID and User, who asks, are set for a user, and User for an operator.
	PostID, User string
	// By is the author for a user, also for one who turns out to be the
	// post's.
	By     feed.Actor
	Reason string
}

// Validate checks the IDs.
func (c DeleteComment) Validate() error {
	if c.By == feed.ByAuthor {
		if err := feed.CheckID("post_id", c.PostID); err != nil {
			return err
		}
	}
	return feed.CheckID("id", c.ID)
}

type deleteComment struct{ s *Service }

func (h deleteComment) Handle(ctx context.Context, c DeleteComment) (struct{}, error) {
	s, none := h.s, struct{}{}
	m, err := s.Store.Comment(ctx, c.App, c.ID)
	if err != nil {
		return none, err
	}
	if c.By == feed.ByAuthor {
		if m.PostID != c.PostID {
			return none, feed.ErrNotFound
		}
		switch c.User {
		case m.Author:
		case m.PostAuthor:
			c.By = feed.ByPostAuthor
		default:
			u := User{c.App, c.User}
			if _, err := s.Store.VisiblePost(ctx, u, c.PostID); err != nil {
				return none, err
			}
			if _, err := s.Store.VisibleComment(ctx, u, c.PostID, c.ID); err != nil {
				return none, err
			}
			return none, feed.ErrNotYours
		}
	}
	var on feed.Post
	if c.By.TakesDown() {
		if on, err = s.postOf(ctx, m); err != nil {
			return none, err
		}
	}
	now := s.now()
	deleted, err := s.Store.DeleteComment(ctx, m, c.By, c.Reason, now)
	if err != nil || !deleted {
		return none, err
	}
	writ.Raise(ctx, m.DeletedBy(c.By, c.Reason, now))
	if c.By.TakesDown() {
		return none, s.tookDown(ctx, c.App, "comment", m.Case(on, now), Settled{feed.TakenDown, c.By, c.User, c.Reason, now}, map[string]any{"author": m.Author, "post": m.PostID})
	}
	return none, nil
}

// DeleteComment deletes a comment of u's, or on a post of theirs.
func (s *Service) DeleteComment(ctx context.Context, u User, postID, id string) error {
	_, err := s.useCases().deleteComment.Handle(ctx, DeleteComment{App: u.App, ID: id, PostID: postID, User: u.ID, By: feed.ByAuthor})
	return again(err, func() (bool, error) { return s.Store.WasComment(ctx, u.App, u.ID, postID, id) })
}

// TakeDownComment deletes a comment for the backend of app, or, unless that
// is empty, for an operator.
func (s *Service) TakeDownComment(ctx context.Context, app, id, operator, reason string) error {
	reason, err := cleanReason(reason)
	if err != nil {
		return err
	}
	_, err = s.useCases().deleteComment.Handle(ctx, DeleteComment{App: app, ID: id, User: operator, By: taker(operator), Reason: reason})
	return again(err, func() (bool, error) { return s.Store.WasComment(ctx, app, "", "", id) })
}
