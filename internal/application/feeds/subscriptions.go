package feeds

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/luminyra/murmur/internal/domain/feed"
)

// SubscriptionChange is whether a user subscribes to an author.
type SubscriptionChange struct {
	Edge
	feed.State
}

// SetSubscriptions sets subscriptions for the backend, one after the other.
type SetSubscriptions struct {
	App   string
	Items []SubscriptionChange
}

// Validate checks the items.
func (c SetSubscriptions) Validate() error {
	if len(c.Items) > MaxChanges {
		return feed.Invalid("subscriptions", "are more than 1,000")
	}
	for _, x := range c.Items {
		if err := checkPair("subscriber", x.Subscriber, "author", x.Author, x.Revision); err != nil {
			return err
		}
	}
	return nil
}

// maxSubscriptions returns how many authors a user of the app subscribes to at
// most. Who has more, from before it was lowered, keeps them.
func (s *Service) maxSubscriptions(app string) int64 {
	most := s.MaxSubscriptions
	if n, ok := s.Apps.App(app).Bounds[feed.Subscriptions]; ok {
		most = min(most, n)
	}
	return int64(most)
}

type setSubscriptions struct{ s *Service }

func (h setSubscriptions) Handle(ctx context.Context, c SetSubscriptions) ([]feed.Outcome, error) {
	s := h.s
	if s.Apps.App(c.App).UserSubscriptions {
		return nil, feed.ErrByUsers
	}
	people, edges := map[string]bool{}, map[Edge]bool{}
	for _, x := range c.Items {
		people[x.Subscriber], people[x.Author], edges[x.Edge] = true, true, true
	}
	standings, err := s.Store.LockPeople(ctx, c.App, slices.Sorted(maps.Keys(people)))
	if err != nil {
		return nil, err
	}
	states, err := s.Store.Subscriptions(ctx, c.App, slices.Collect(maps.Keys(edges)))
	if err != nil {
		return nil, err
	}
	before, changed := maps.Clone(states), map[Edge]feed.State{}
	outcomes, most := make([]feed.Outcome, len(c.Items)), s.maxSubscriptions(c.App)
	for i, x := range c.Items {
		was, who := states[x.Edge], standings[x.Subscriber]
		state, o := was.Set(x.State)
		if o == feed.Applied && state.On != was.On {
			if state.On && who.Subscriptions >= most {
				outcomes[i] = feed.Limited
				continue
			}
			who.Subscriptions--
			if state.On {
				who.Subscriptions += 2
			}
			standings[x.Subscriber] = who
		}
		if outcomes[i] = o; o == feed.Applied {
			states[x.Edge], changed[x.Edge] = state, state
		}
	}
	return outcomes, s.Store.SetSubscriptions(ctx, c.App, before, changed, s.now())
}

// SetSubscriptions runs the SetSubscriptions command, and returns an outcome
// for each item.
func (s *Service) SetSubscriptions(ctx context.Context, app string, items []SubscriptionChange) ([]feed.Outcome, error) {
	outcomes, err := s.useCases().setSubscriptions.Handle(ctx, SetSubscriptions{app, items})
	if err == nil {
		s.count(ctx, "subscription", outcomes...)
	}
	return outcomes, err
}

// Subscribe has User subscribe to Author, or stop. Doing it twice changes
// nothing.
type Subscribe struct {
	User
	Author string
	Active bool
}

// Validate checks the author.
func (c Subscribe) Validate() error {
	if err := feed.CheckID("user_id", c.Author); err != nil {
		return err
	}
	if c.Author == c.ID {
		return feed.Invalid("user_id", "must be someone else")
	}
	return nil
}

type subscribe struct{ s *Service }

func (h subscribe) Handle(ctx context.Context, c Subscribe) (time.Time, error) {
	s := h.s
	if !s.Apps.App(c.App).UserSubscriptions {
		return time.Time{}, feed.ErrByBackend
	}
	standings, err := s.Store.LockPeople(ctx, c.App, slices.Sorted(slices.Values([]string{c.ID, c.Author})))
	if err != nil {
		return time.Time{}, err
	}
	if standings[c.ID].Deleted {
		return time.Time{}, feed.ErrUserDeleted
	}
	edge := Edge{c.ID, c.Author}
	before, err := s.Store.Subscriptions(ctx, c.App, []Edge{edge})
	if err != nil {
		return time.Time{}, err
	}
	now := s.now()
	if before[edge].On == c.Active {
		return now, nil
	}
	if c.Active {
		if err := s.apart(ctx, c.User, c.Author); err != nil {
			return now, err
		}
		if standings[c.Author].Deleted {
			return now, feed.ErrNotFound
		}
		if standings[c.ID].Subscriptions >= s.maxSubscriptions(c.App) {
			return now, feed.ErrTooManySubs
		}
	}
	// Users' own changes come in the order they make them, and carry no
	// revision.
	return now, s.Store.SetSubscriptions(ctx, c.App, before, map[Edge]feed.State{edge: {On: c.Active}}, now)
}

// Subscribe has u subscribe to author, or stop.
func (s *Service) Subscribe(ctx context.Context, u User, author string, active bool) (SubscriptionView, error) {
	if active {
		if err := s.allow(ctx, u, Subscribing, nil); err != nil {
			return SubscriptionView{}, err
		}
	}
	at, err := s.useCases().subscribe.Handle(ctx, Subscribe{u, author, active})
	return SubscriptionView{UserID: author, Since: at, Subscribed: active}, err
}
