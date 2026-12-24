package feed

// Outcome is what came of a change that carries a revision.
type Outcome int8

// The outcomes, numbered as in the API.
const (
	// Applied took effect.
	Applied Outcome = 1
	// Unchanged was there already: a replay.
	Unchanged Outcome = 2
	// Stale came late: something newer is there.
	Stale Outcome = 3
	// Conflict has the revision of another change, which stands.
	Conflict Outcome = 4
	// Limited is one member or subscription more than there may be.
	Limited Outcome = 5
	// Pending is a part of a replacement that waits for the others.
	Pending Outcome = 6
)

// String names the outcome, as metrics do.
func (o Outcome) String() string {
	switch o {
	case Applied:
		return "applied"
	case Unchanged:
		return "unchanged"
	case Stale:
		return "stale"
	case Conflict:
		return "conflict"
	case Limited:
		return "limit"
	case Pending:
		return "pending"
	}
	return "unknown"
}

// State is a yes or no at the revision that set it: whether a user is a
// member of an audience, two users are hidden from each other, or one
// subscribes to another. The zero State is no, set by nothing.
type State struct {
	On       bool
	Revision int64
}

// Set applies next to s: the higher revision stands, whatever the order in
// which the two arrive.
func (s State) Set(next State) (State, Outcome) {
	switch {
	case next.Revision > s.Revision:
		return next, Applied
	case next.Revision < s.Revision:
		return s, Stale
	case next.On != s.On:
		return s, Conflict
	}
	return s, Unchanged
}

// Posting says which users may post to an audience.
type Posting int32

// The postings, as they are stored and numbered as in the API.
const (
	// PostingBackend is none of them: the backend alone.
	PostingBackend Posting = 1
	// PostingOwner is the audience's owner alone.
	PostingOwner Posting = 2
	// PostingMembers is its members.
	PostingMembers Posting = 3
)

// Settings are the settings of an audience.
type Settings struct {
	Owner   string
	Posting Posting
}

// Validate checks that the settings make sense together.
func (s Settings) Validate() error {
	switch s.Posting {
	case PostingOwner:
		if s.Owner == "" {
			return Invalid("owner", "is required for the posting OWNER")
		}
	case PostingBackend, PostingMembers:
	default:
		return Invalid("posting", "is unknown")
	}
	if s.Owner == "" {
		return nil
	}
	return CheckID("owner", s.Owner)
}

// Audience is what murmur keeps of an audience besides its members. All its
// changes share one line of revisions, and each kind settles by itself:
//
//   - Settings are those of the highest revision that set them.
//   - A replacement of the members at revision r speaks for every user, and
//     a single membership for one. Of each user the highest revision stands;
//     where both have the same, the replacement does, for it is the whole
//     audience as it was at r, with every single change up to r.
//   - A deletion at r takes the settings and members of revisions up to r
//     away, and wins over what else has r.
//
// So the outcome does not depend on the order or number of the calls.
type Audience struct {
	App, Name string
	// Key names what the posts are for. A deletion gives the name another
	// one, so that the posts before it are nobody's.
	Key int64
	Settings
	// Revision is the highest of any change, SettingsAt, MembersAt and
	// DeletedAt are those of the last settings, of the last replacement or
	// deletion, and of the last deletion.
	Revision, SettingsAt, MembersAt, DeletedAt int64
	Members                                    int64
}

// Exists reports whether anything was said of the audience after it was
// last deleted.
func (a Audience) Exists() bool { return a.Revision > a.DeletedAt }

// Put applies settings at revision r.
func (a *Audience) Put(s Settings, r int64) Outcome {
	switch {
	case r <= a.DeletedAt || r < a.SettingsAt:
		return Stale
	case r == a.SettingsAt && s == a.Settings:
		return Unchanged
	case r == a.SettingsAt:
		return Conflict
	}
	a.Settings, a.SettingsAt = s, r
	a.Revision = max(a.Revision, r)
	return Applied
}

// Replace applies a replacement at revision r, whose members the repository
// writes when it is Applied.
func (a *Audience) Replace(r int64) Outcome {
	switch {
	case r <= a.DeletedAt || r < a.MembersAt:
		return Stale
	case r == a.MembersAt:
		return Unchanged
	}
	a.MembersAt, a.Revision = r, max(a.Revision, r)
	return Applied
}

// Delete applies a deletion at revision r, after which the audience has key.
// The repository deletes the members of revisions up to r when it is
// Applied, unless a replacement after r stands.
func (a *Audience) Delete(r, key int64) Outcome {
	switch {
	case r < a.DeletedAt:
		return Stale
	case r == a.DeletedAt:
		return Unchanged
	}
	a.DeletedAt, a.Key = r, key
	a.MembersAt, a.Revision = max(a.MembersAt, r), max(a.Revision, r)
	if a.SettingsAt <= r {
		a.Settings, a.SettingsAt = Settings{Posting: PostingBackend}, 0
	}
	return Applied
}

// SetMember applies next to the membership of a user whose row holds row,
// the zero State without one.
func (a *Audience) SetMember(row, next State) (State, Outcome) {
	if next.Revision <= a.MembersAt {
		// The replacement or deletion speaks for the user; a row of a higher
		// revision, all the more.
		if row.Revision <= a.MembersAt && row.On == next.On && next.Revision == a.MembersAt {
			return row, Unchanged
		}
		return row, Stale
	}
	if row.Revision < a.MembersAt {
		row.Revision = a.MembersAt
	}
	state, outcome := row.Set(next)
	if outcome == Applied {
		a.Revision = max(a.Revision, next.Revision)
	}
	return state, outcome
}

// CheckRevision checks a revision that the backend gave.
func CheckRevision(field string, r int64) error {
	if r <= 0 {
		return Invalid(field, "must be positive")
	}
	return nil
}
