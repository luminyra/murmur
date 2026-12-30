package murmur

import (
	"context"
	"errors"
	"fmt"
	"slices"

	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
)

// Outcome is what came of a change that carries a revision.
type Outcome = murmurv1.Outcome

// The outcomes. Applied, Unchanged and Stale all mean that murmur is at least
// as new as the change; Conflict and Limit that it was refused.
const (
	Applied   = murmurv1.Outcome_OUTCOME_APPLIED
	Unchanged = murmurv1.Outcome_OUTCOME_UNCHANGED
	Stale     = murmurv1.Outcome_OUTCOME_STALE
	Conflict  = murmurv1.Outcome_OUTCOME_CONFLICT
	Limit     = murmurv1.Outcome_OUTCOME_LIMIT
)

// Errors of changes that murmur refused, which sending them again does not
// help. The other changes of the same call took effect.
var (
	// ErrConflict reports two different changes with one revision: the
	// first to arrive stands.
	ErrConflict = errors.New("murmur: another change has this revision")
	// ErrLimit reports one member or subscription more than murmur's
	// configuration allows.
	ErrLimit = errors.New("murmur: the audience or the subscriber is full")
)

// The most that one call carries; the methods of Client send more in several.
const (
	maxChanges = 1_000
	maxPart    = 10_000
)

// Posting says which users may post to an audience.
type Posting = murmurv1.Posting

// The postings. The backend may always post.
const (
	PostingBackend = murmurv1.Posting_POSTING_BACKEND
	PostingOwner   = murmurv1.Posting_POSTING_OWNER
	PostingMembers = murmurv1.Posting_POSTING_MEMBERS
)

// Settings are the settings of an audience.
type Settings struct {
	// Owner is the user who may post with PostingOwner.
	Owner   string
	Posting Posting
}

func refused(o Outcome, what string) error {
	switch o {
	case Conflict:
		return fmt.Errorf("%w: %s", ErrConflict, what)
	case Limit:
		return fmt.Errorf("%w: %s", ErrLimit, what)
	}
	return nil
}

// PutAudience sets who may post to the audience name, as decided at
// revision, and makes the audience when there is none.
func (c *Client) PutAudience(ctx context.Context, name string, s Settings, revision int64) (Outcome, error) {
	resp, err := c.Backend.PutAudience(ctx, &murmurv1.PutAudienceRequest{Name: name, Owner: s.Owner, Posting: s.Posting, Revision: revision})
	if err != nil {
		return 0, err
	}
	return resp.GetOutcome(), refused(resp.GetOutcome(), name)
}

// DeleteAudience deletes the audience name as of revision. Its posts are
// then hidden from all but their authors, for good.
func (c *Client) DeleteAudience(ctx context.Context, name string, revision int64) (Outcome, error) {
	resp, err := c.Backend.DeleteAudience(ctx, &murmurv1.DeleteAudienceRequest{Name: name, Revision: revision})
	return resp.GetOutcome(), err
}

// Audience returns an audience. One that is not there, or was deleted, is a
// status of code NotFound.
func (c *Client) Audience(ctx context.Context, name string) (*murmurv1.Audience, error) {
	return c.Backend.GetAudience(ctx, &murmurv1.GetAudienceRequest{Name: name})
}

// ReplaceMembers makes userIDs the whole membership of the audience name as
// it was at revision, and makes the audience when there is none. More than
// 10,000 are sent in parts, which take effect together with the last; after
// a failure, call it again with the same users.
func (c *Client) ReplaceMembers(ctx context.Context, name string, revision int64, userIDs []string) (Outcome, error) {
	users := slices.Compact(slices.Sorted(slices.Values(userIDs)))
	parts := max((len(users)+maxPart-1)/maxPart, 1)
	var outcome Outcome
	for part := range parts {
		resp, err := c.Backend.ReplaceMembers(ctx, &murmurv1.ReplaceMembersRequest{
			Audience: name, Revision: revision, UserIds: users[part*maxPart : min((part+1)*maxPart, len(users))],
			Part: int32(part), Parts: int32(parts), //nolint:gosec // a few
		})
		if err != nil {
			return 0, err
		}
		outcome = resp.GetOutcome()
		if err := refused(outcome, name); err != nil {
			return outcome, err
		}
		if outcome == Stale || outcome == Unchanged {
			// The other parts would come to the same.
			return outcome, nil
		}
	}
	return outcome, nil
}

// Membership is whether a user is a member of an audience, at a revision of
// the audience.
type Membership struct {
	Audience, UserID string
	Member           bool
	Revision         int64
}

// SetMemberships adds and removes single members, and returns an outcome for
// each. An error that matches ErrConflict or ErrLimit names the first one
// refused; all were sent.
func (c *Client) SetMemberships(ctx context.Context, changes ...Membership) ([]Outcome, error) {
	return inBatches(changes, func(batch []Membership) ([]Outcome, error) {
		req := &murmurv1.SetMembershipsRequest{}
		for _, m := range batch {
			req.Memberships = append(req.Memberships, &murmurv1.Membership{Audience: m.Audience, UserId: m.UserID, Member: m.Member, Revision: m.Revision})
		}
		resp, err := c.Backend.SetMemberships(ctx, req)
		return resp.GetOutcomes(), err
	}, func(m Membership) string { return m.Audience + ", " + m.UserID })
}

// HiddenPair is whether two users, in either order, are hidden from each
// other.
type HiddenPair struct {
	UserID, PeerID string
	Hidden         bool
	Revision       int64
}

// SetHiddenPairs hides users from each other, or shows them again, and
// returns an outcome for each, as SetMemberships does.
func (c *Client) SetHiddenPairs(ctx context.Context, changes ...HiddenPair) ([]Outcome, error) {
	return inBatches(changes, func(batch []HiddenPair) ([]Outcome, error) {
		req := &murmurv1.SetHiddenPairsRequest{}
		for _, p := range batch {
			req.Pairs = append(req.Pairs, &murmurv1.HiddenPair{UserId: p.UserID, PeerId: p.PeerID, Hidden: p.Hidden, Revision: p.Revision})
		}
		resp, err := c.Backend.SetHiddenPairs(ctx, req)
		return resp.GetOutcomes(), err
	}, func(p HiddenPair) string { return p.UserID + ", " + p.PeerID })
}

// Subscription is whether a user subscribes to an author.
type Subscription struct {
	Subscriber, Author string
	Subscribed         bool
	Revision           int64
}

// SetSubscriptions subscribes users to authors, or ends it, and returns an
// outcome for each, as SetMemberships does. murmur refuses it in an app
// whose users subscribe themselves.
func (c *Client) SetSubscriptions(ctx context.Context, changes ...Subscription) ([]Outcome, error) {
	return inBatches(changes, func(batch []Subscription) ([]Outcome, error) {
		req := &murmurv1.SetSubscriptionsRequest{}
		for _, s := range batch {
			req.Subscriptions = append(req.Subscriptions, &murmurv1.SubscriptionChange{Subscriber: s.Subscriber, Author: s.Author, Subscribed: s.Subscribed, Revision: s.Revision})
		}
		resp, err := c.Backend.SetSubscriptions(ctx, req)
		return resp.GetOutcomes(), err
	}, func(s Subscription) string { return s.Subscriber + ", " + s.Author })
}

// inBatches sends changes, up to maxChanges at a time, and returns their
// outcomes: of those sent before a call that failed, too.
func inBatches[T any](changes []T, send func([]T) ([]Outcome, error), name func(T) string) ([]Outcome, error) {
	out := make([]Outcome, 0, len(changes))
	var first error
	for batch := range slices.Chunk(changes, maxChanges) {
		outcomes, err := send(batch)
		if err != nil {
			return out, err
		}
		if len(outcomes) != len(batch) {
			return out, fmt.Errorf("murmur: %d outcomes of %d changes", len(outcomes), len(batch))
		}
		for i, o := range outcomes {
			if err := refused(o, name(batch[i])); err != nil && first == nil {
				first = err
			}
		}
		out = append(out, outcomes...)
	}
	return out, first
}
