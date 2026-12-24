package feeds

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/luminyra/murmur/internal/domain/feed"
)

// HiddenPair is whether two users, in either order, are hidden from each
// other.
type HiddenPair struct {
	User, Peer string
	feed.State
}

func (p HiddenPair) pair() Pair {
	if p.Peer < p.User {
		return Pair{p.Peer, p.User}
	}
	return Pair{p.User, p.Peer}
}

// SetHiddenPairs sets pairs, one after the other.
type SetHiddenPairs struct {
	App   string
	Items []HiddenPair
}

// Validate checks the items.
func (c SetHiddenPairs) Validate() error {
	if len(c.Items) > MaxChanges {
		return feed.Invalid("pairs", "are more than 1,000")
	}
	for _, p := range c.Items {
		if err := checkPair("user_id", p.User, "peer_id", p.Peer, p.Revision); err != nil {
			return err
		}
	}
	return nil
}

func checkPair(fieldA, a, fieldB, b string, revision int64) error {
	if err := feed.CheckID(fieldA, a); err != nil {
		return err
	}
	if err := feed.CheckID(fieldB, b); err != nil {
		return err
	}
	if a == b {
		return feed.Invalid(fieldB, "must be someone else")
	}
	return feed.CheckRevision("revision", revision)
}

type setHiddenPairs struct{ s *Service }

func (h setHiddenPairs) Handle(ctx context.Context, c SetHiddenPairs) ([]feed.Outcome, error) {
	keys := map[Pair]bool{}
	for _, p := range c.Items {
		keys[p.pair()] = true
	}
	states, err := h.s.Store.LockPairs(ctx, c.App, slices.SortedFunc(maps.Keys(keys), func(a, b Pair) int {
		if n := strings.Compare(a.A, b.A); n != 0 {
			return n
		}
		return strings.Compare(a.B, b.B)
	}))
	if err != nil {
		return nil, err
	}
	outcomes := make([]feed.Outcome, len(c.Items))
	changed := map[Pair]feed.State{}
	for i, p := range c.Items {
		var state feed.State
		if state, outcomes[i] = states[p.pair()].Set(p.State); outcomes[i] == feed.Applied {
			states[p.pair()], changed[p.pair()] = state, state
		}
	}
	return outcomes, h.s.Store.SetPairs(ctx, c.App, changed)
}

// SetHiddenPairs runs the SetHiddenPairs command, and returns an outcome for
// each item.
func (s *Service) SetHiddenPairs(ctx context.Context, app string, items []HiddenPair) ([]feed.Outcome, error) {
	outcomes, err := s.useCases().setHiddenPairs.Handle(ctx, SetHiddenPairs{app, items})
	if err == nil {
		s.count(ctx, "pair", outcomes...)
	}
	return outcomes, err
}
