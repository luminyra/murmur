package feeds

import (
	"context"
	"maps"
	"slices"

	"github.com/luminyra/murmur/internal/domain/feed"
)

// The most that one call of a backend carries.
const (
	// MaxChanges is the most memberships, pairs or subscriptions.
	MaxChanges = 1_000
	// MaxPart is the most members of one part of a replacement.
	MaxPart = 10_000
	// MaxParts is the most parts of a replacement.
	MaxParts = 1_000
)

// locked runs change on the audience name of app, whose row it holds and
// makes when it is missing, and saves it if the change is Applied.
func (s *Service) locked(ctx context.Context, app, name string, change func(a *feed.Audience) (feed.Outcome, error)) (feed.Outcome, error) {
	found, err := s.Store.LockAudiences(ctx, app, []string{name})
	if err != nil {
		return 0, err
	}
	a := found[name]
	o, err := change(a)
	if err != nil || o != feed.Applied {
		return o, err
	}
	return o, s.Store.SaveAudience(ctx, *a)
}

// PutAudience sets who owns an audience and who may post to it.
type PutAudience struct {
	App, Name string
	feed.Settings
	Revision int64
}

// Validate checks the name, the settings and the revision.
func (c PutAudience) Validate() error {
	if err := checkAudience("name", c.Name, c.Revision); err != nil {
		return err
	}
	return c.Settings.Validate()
}

func checkAudience(field, name string, revision int64) error {
	if err := feed.CheckID(field, name); err != nil {
		return err
	}
	return feed.CheckRevision("revision", revision)
}

type putAudience struct{ s *Service }

func (h putAudience) Handle(ctx context.Context, c PutAudience) (feed.Outcome, error) {
	return h.s.locked(ctx, c.App, c.Name, func(a *feed.Audience) (feed.Outcome, error) {
		return a.Put(c.Settings, c.Revision), nil
	})
}

// PutAudience runs the PutAudience command.
func (s *Service) PutAudience(ctx context.Context, c PutAudience) (feed.Outcome, error) {
	o, err := s.useCases().putAudience.Handle(ctx, c)
	return s.counted(ctx, "audience", o, err)
}

func (s *Service) counted(ctx context.Context, kind string, o feed.Outcome, err error) (feed.Outcome, error) {
	if err == nil {
		s.count(ctx, kind, o)
	}
	return o, err
}

// DeleteAudience deletes an audience, with its settings and members of the
// same and lower revisions, and hides its posts from all but their authors.
type DeleteAudience struct {
	App, Name string
	Revision  int64
}

// Validate checks the name and the revision.
func (c DeleteAudience) Validate() error { return checkAudience("name", c.Name, c.Revision) }

type deleteAudience struct{ s *Service }

func (h deleteAudience) Handle(ctx context.Context, c DeleteAudience) (feed.Outcome, error) {
	s := h.s
	return s.locked(ctx, c.App, c.Name, func(a *feed.Audience) (feed.Outcome, error) {
		key, err := s.Store.NewAudienceKey(ctx)
		if err != nil {
			return 0, err
		}
		old, gone := a.Key, c.Revision
		if a.MembersAt > c.Revision {
			// A replacement of a later revision came first: its members stay.
			gone = 0
		}
		o := a.Delete(c.Revision, key)
		if o == feed.Applied {
			a.Members, err = s.Store.MoveMembers(ctx, *a, old, gone)
		}
		return o, err
	})
}

// DeleteAudience runs the DeleteAudience command.
func (s *Service) DeleteAudience(ctx context.Context, c DeleteAudience) (feed.Outcome, error) {
	o, err := s.useCases().deleteAudience.Handle(ctx, c)
	return s.counted(ctx, "audience", o, err)
}

// ReplaceMembers sets the whole membership of an audience as it was at a
// revision, whole or in Parts, of which Part is one, from 0.
type ReplaceMembers struct {
	App, Name   string
	Revision    int64
	Users       []string
	Part, Parts int
}

// Validate checks the name, the revision, the users and the parts.
func (c ReplaceMembers) Validate() error {
	if err := checkAudience("audience", c.Name, c.Revision); err != nil {
		return err
	}
	if len(c.Users) > MaxPart {
		return feed.Invalid("user_ids", "are more than 10,000: send them in parts")
	}
	for _, u := range c.Users {
		if err := feed.CheckID("user_ids", u); err != nil {
			return err
		}
	}
	if c.Parts > MaxParts {
		return feed.Invalid("parts", "are more than 1,000")
	}
	if c.Parts < 0 || c.Part < 0 || c.Part >= max(c.Parts, 1) {
		return feed.Invalid("part", "must be one of parts")
	}
	return nil
}

type replaceMembers struct{ s *Service }

func (h replaceMembers) Handle(ctx context.Context, c ReplaceMembers) (feed.Outcome, error) {
	s := h.s
	return s.locked(ctx, c.App, c.Name, func(a *feed.Audience) (feed.Outcome, error) {
		before := *a
		if o := a.Replace(c.Revision); o != feed.Applied {
			return o, nil
		}
		users := c.Users
		if c.Parts > 1 {
			all, o, err := s.Store.AddPart(ctx, c.App, c.Name, c.Revision, c.Part, c.Parts, c.Users, s.now())
			if err != nil || o != feed.Applied {
				*a = before
				return o, err
			}
			users = all
		}
		users = slices.Compact(slices.Sorted(slices.Values(users)))
		if len(users) > s.MaxMembers {
			return 0, feed.Invalid("user_ids", "are more than an audience may have")
		}
		var err error
		a.Members, err = s.Store.ReplaceMembers(ctx, *a, users)
		return feed.Applied, err
	})
}

// ReplaceMembers runs the ReplaceMembers command.
func (s *Service) ReplaceMembers(ctx context.Context, c ReplaceMembers) (feed.Outcome, error) {
	o, err := s.useCases().replaceMembers.Handle(ctx, c)
	return s.counted(ctx, "audience", o, err)
}

// Membership is whether a user is a member of an audience, at a revision of
// the audience.
type Membership struct {
	Audience, User string
	feed.State
}

// SetMemberships sets single memberships, one after the other, of any
// audiences of an app.
type SetMemberships struct {
	App   string
	Items []Membership
}

// Validate checks the items.
func (c SetMemberships) Validate() error {
	if len(c.Items) > MaxChanges {
		return feed.Invalid("memberships", "are more than 1,000")
	}
	for _, m := range c.Items {
		if err := checkAudience("audience", m.Audience, m.Revision); err != nil {
			return err
		}
		if err := feed.CheckID("user_id", m.User); err != nil {
			return err
		}
	}
	return nil
}

type setMemberships struct{ s *Service }

func (h setMemberships) Handle(ctx context.Context, c SetMemberships) ([]feed.Outcome, error) {
	s := h.s
	byName := map[string][]int{}
	for i, m := range c.Items {
		byName[m.Audience] = append(byName[m.Audience], i)
	}
	audiences, err := s.Store.LockAudiences(ctx, c.App, slices.Sorted(maps.Keys(byName)))
	if err != nil {
		return nil, err
	}
	outcomes := make([]feed.Outcome, len(c.Items))
	for name, items := range byName {
		if err := s.setMembers(ctx, audiences[name], c.Items, items, outcomes); err != nil {
			return nil, err
		}
	}
	return outcomes, nil
}

// setMembers applies those of items that are of the audience a.
func (s *Service) setMembers(ctx context.Context, a *feed.Audience, items []Membership, of []int, outcomes []feed.Outcome) error {
	users := make([]string, len(of))
	for i, k := range of {
		users[i] = items[k].User
	}
	states, err := s.Store.Memberships(ctx, *a, users)
	if err != nil {
		return err
	}
	changed := map[string]feed.State{}
	for _, k := range of {
		m := items[k]
		was, after := states[m.User], *a
		state, o := after.SetMember(was, m.State)
		if o == feed.Applied && state.On != was.On {
			after.Members--
			if state.On {
				after.Members += 2
			}
			if state.On && after.Members > int64(s.MaxMembers) {
				outcomes[k] = feed.Limited
				continue
			}
		}
		if outcomes[k] = o; o == feed.Applied {
			*a, states[m.User], changed[m.User] = after, state, state
		}
	}
	if len(changed) == 0 {
		return nil
	}
	if err := s.Store.SetMemberships(ctx, *a, changed); err != nil {
		return err
	}
	return s.Store.SaveAudience(ctx, *a)
}

// SetMemberships runs the SetMemberships command, and returns an outcome for
// each item.
func (s *Service) SetMemberships(ctx context.Context, app string, items []Membership) ([]feed.Outcome, error) {
	outcomes, err := s.useCases().setMemberships.Handle(ctx, SetMemberships{app, items})
	if err == nil {
		s.count(ctx, "membership", outcomes...)
	}
	return outcomes, err
}

// GetAudience returns an audience of app.
func (s *Service) GetAudience(ctx context.Context, app, name string) (feed.Audience, error) {
	if err := feed.CheckID("name", name); err != nil {
		return feed.Audience{}, err
	}
	a, err := s.Store.Audience(ctx, app, name)
	if err == nil && !a.Exists() {
		err = feed.ErrNotFound
	}
	if err != nil {
		return feed.Audience{}, err
	}
	return a, nil
}
