package feeds

import (
	"context"
	"errors"
	"time"

	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
)

// settle is how long after a deletion the last look for what the user left
// comes, for what they were writing at that moment.
const settle = time.Minute

// UserDeleted records that ward deleted u: they do nothing more here, and
// Forget deletes what they left. Users of apps that murmur does not serve
// are nothing to it.
func (s *Service) UserDeleted(ctx context.Context, u User) error {
	if s.Apps.Has(u.App) && validID(u.ID) {
		return s.Store.MarkDeleted(ctx, u, s.now())
	}
	return nil
}

// Kept is how much there is of a user.
type Kept struct {
	Posts, Comments, Reactions, Subscriptions, Memberships, Pairs, Reports, Cases, Takedowns int
}

func validID(id string) bool { return feed.CheckID("user", id) == nil }

// forgetRows deletes up to Limit rows of User with one of the Forget methods
// of the Store, in a transaction, and returns how many it did.
type forgetRows struct {
	User
	Limit int
	rows  func(context.Context, User, int) (int, error)
}

type forgetHandler struct{ s *Service }

func (forgetHandler) Handle(ctx context.Context, c forgetRows) (int, error) {
	return c.rows(ctx, c.User, c.Limit)
}

// forgetCase deletes a case about what a user wrote whom ward deleted, for it
// has a copy. Its reports are settled with it.
type forgetCase struct{ App, ID string }

type forgetCaseHandler struct{ s *Service }

func (h forgetCaseHandler) Handle(ctx context.Context, c forgetCase) (struct{}, error) {
	gone, err := h.s.Store.ForgetCase(ctx, c.App, c.ID)
	if err == nil && gone.Resolution == "" {
		gone.Resolution = feed.SettledByDeletion
		writ.Raise(ctx, gone.SettledBy(feed.ByUserDeleted, "", h.s.now()))
	}
	return struct{}{}, err
}

// Forget deletes what the users left whom ward deleted: their posts,
// comments, the cases about them, what was taken down of theirs, reactions, subscriptions, memberships and
// hidden pairs, and their part in the reports they made, batch rows at a
// time. A run that ends early, by a failure or its deadline,
// leaves the rest to the next.
func (s *Service) Forget(ctx context.Context, batch int) error {
	users, err := s.Store.Leaving(ctx, batch)
	if err != nil {
		return err
	}
	var failed []error
	for _, u := range users {
		failed = append(failed, s.forget(ctx, u, batch))
	}
	return errors.Join(failed...)
}

func (s *Service) forget(ctx context.Context, u User, batch int) error {
	rows := func(delete func(context.Context, User, int) (int, error)) func() (int, error) {
		return func() (int, error) {
			return s.useCases().forget.Handle(ctx, forgetRows{User: u, Limit: batch, rows: delete})
		}
	}
	for _, step := range []func() (int, error){
		func() (int, error) { return s.forgetPosts(ctx, u, batch) },
		func() (int, error) { return s.forgetComments(ctx, u, batch) },
		// After what they are about, which can then be reported no more.
		func() (int, error) { return s.forgetCases(ctx, u, batch) },
		rows(s.Store.ForgetTakedowns),
		rows(s.Store.ForgetReports),
		rows(s.Store.ForgetReactions),
		rows(s.Store.ForgetSubscriptions),
		rows(s.Store.ForgetMemberships),
		// Last: until nothing else is left, nobody sees more than before.
		rows(s.Store.ForgetPairs),
	} {
		for {
			n, err := step()
			if err != nil {
				return err
			}
			if n == 0 {
				break
			}
		}
	}
	now := s.now()
	return s.Store.Forgotten(ctx, u, now.Add(-settle), now)
}

// forgetPosts deletes posts one by one, so that each is told of.
func (s *Service) forgetPosts(ctx context.Context, u User, batch int) (int, error) {
	ids, err := s.Store.PostsOf(ctx, u, batch)
	for _, id := range ids {
		if _, err := s.useCases().deletePost.Handle(ctx, DeletePost{App: u.App, ID: id, By: feed.ByUserDeleted}); err != nil && !errors.Is(err, feed.ErrNotFound) {
			return 0, err
		}
	}
	return len(ids), err
}

func (s *Service) forgetComments(ctx context.Context, u User, batch int) (int, error) {
	ids, err := s.Store.CommentsOf(ctx, u, batch)
	for _, id := range ids {
		if _, err := s.useCases().deleteComment.Handle(ctx, DeleteComment{App: u.App, ID: id, By: feed.ByUserDeleted}); err != nil && !errors.Is(err, feed.ErrNotFound) {
			return 0, err
		}
	}
	return len(ids), err
}

func (s *Service) forgetCases(ctx context.Context, u User, batch int) (int, error) {
	ids, err := s.Store.CasesOf(ctx, u, batch)
	for _, id := range ids {
		if _, err := s.useCases().forgetCase.Handle(ctx, forgetCase{u.App, id}); err != nil && !errors.Is(err, feed.ErrNotFound) {
			return 0, err
		}
	}
	return len(ids), err
}

// Keep says how long remains are kept: what is left of posts, comments and
// users that were deleted, the parts of a replacement that wait for others,
// and settled cases.
type Keep struct{ Tombstones, Parts, Reports time.Duration }

// CountedDays is how many days the counts of posts and comments go back.
const CountedDays = 30

// Sweep deletes what is out of sight already: the comments and reactions of
// deleted posts, batch rows at a time, and the remains that are older than
// keep says.
func (s *Service) Sweep(ctx context.Context, batch int, keep Keep) error {
	for {
		more, err := s.Store.SweepPost(ctx, batch)
		if err != nil {
			return err
		}
		if !more {
			break
		}
	}
	for {
		now := s.now()
		n, err := s.Store.Expire(ctx, Expiry{
			Tombstones: now.Add(-keep.Tombstones), Parts: now.Add(-keep.Parts), Reports: now.Add(-keep.Reports), Days: now.AddDate(0, 0, -CountedDays-1),
		}, batch)
		if err != nil || n < batch {
			return err
		}
	}
}
