package settings

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

const (
	// maxReactions bounds the kinds of reaction, each of which every post in a
	// list is read for, and maxReportKinds the kinds of report, which a case
	// counts apart.
	maxReactions   = 10
	maxReportKinds = 30
	maxPrefix      = 256
	// maxWindow bounds the window of a rate, for which a counter is kept.
	maxWindow = 31 * 24 * time.Hour
)

// Rules are how murmur serves an app.
type Rules struct {
	// Machines lets ward's machines of the app, such as its agents, use the
	// feed as its users do.
	Machines bool
	// UserSubscriptions lets users subscribe themselves, in place of the
	// backend.
	UserSubscriptions bool
	// AttachmentPrefix, when set, starts the key of every attachment of a
	// user's post; {author} in it is the user's ID.
	AttachmentPrefix string
	// Reactions are the kinds of reaction, in the order posts show them.
	Reactions []feeds.Reaction
	// Reports lets users report posts and comments, for one of ReportKinds.
	Reports     bool
	ReportKinds []string
	// Limits bound what one user does, across replicas. One that is not there
	// has its default.
	Limits map[feeds.Action]Rate
	// Bounds are the most that the app takes of what is new. One of
	// feed.ContentBounds that is not there has its default, which is its most,
	// and without feed.Subscriptions the app goes by the configuration.
	Bounds feed.Bounds
}

// Rate is how many of something a user may do per window. A Max of zero is no
// limit.
type Rate struct {
	Max    int
	Window time.Duration
}

// Actions are the actions with a limit.
var Actions = []feeds.Action{feeds.Posting, feeds.Commenting, feeds.Reacting, feeds.Subscribing, feeds.Reporting}

// DefaultLimits returns the rates of an app that sets none.
func DefaultLimits() map[feeds.Action]Rate {
	return map[feeds.Action]Rate{
		feeds.Posting: {30, time.Hour}, feeds.Commenting: {60, 10 * time.Minute},
		feeds.Reacting: {300, 10 * time.Minute}, feeds.Subscribing: {200, time.Hour},
		feeds.Reporting: {20, time.Hour},
	}
}

// filled returns r with the defaults of the limits that it does not have.
func (r Rules) filled() Rules {
	limits := DefaultLimits()
	maps.Copy(limits, r.Limits)
	r.Limits = limits
	bounds := feed.Bounds{}
	for _, b := range feed.ContentBounds {
		bounds[b] = b.Most()
	}
	maps.Copy(bounds, r.Bounds)
	r.Bounds = bounds
	return r
}

// Checked returns r as it was stored with the defaults of what it lacks, or an
// error matching ErrUnreadable when it cannot be used.
func (r Rules) Checked() (Rules, error) {
	r = r.filled()
	if err := r.Validate(); err != nil {
		return Rules{}, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	return r, nil
}

// Validate reports the first thing wrong with the rules.
func (r Rules) Validate() error {
	if len(r.AttachmentPrefix) > maxPrefix || strings.ContainsAny(strings.ReplaceAll(r.AttachmentPrefix, "{author}", ""), "{} ") {
		return feed.Invalid("attachment_prefix", "may hold {author} and no other braces or spaces, in up to 256 bytes")
	}
	if len(r.Reactions) > maxReactions {
		return feed.Invalid("reactions", fmt.Sprintf("must be at most %d", maxReactions))
	}
	for i, x := range r.Reactions {
		if err := feed.CheckReaction("reactions", x.Name); err != nil {
			return err
		}
		if slices.ContainsFunc(r.Reactions[:i], func(y feeds.Reaction) bool { return x.Name == y.Name }) {
			return feed.Invalid("reactions", "lists "+x.Name+" twice")
		}
	}
	if r.Reports && len(r.ReportKinds) == 0 {
		return feed.Invalid("report_kinds", "must list the kinds of report that users choose from")
	}
	if len(r.ReportKinds) > maxReportKinds {
		return feed.Invalid("report_kinds", fmt.Sprintf("must be at most %d", maxReportKinds))
	}
	for i, k := range r.ReportKinds {
		if err := feed.CheckReportKind("report_kinds", k); err != nil {
			return err
		}
		if slices.Contains(r.ReportKinds[:i], k) {
			return feed.Invalid("report_kinds", "lists "+k+" twice")
		}
	}
	for _, a := range Actions {
		x, ok := r.Limits[a]
		if ok && (x.Max < 0 || x.Max > 0 && (x.Window < time.Second || x.Window > maxWindow || x.Window%time.Second != 0)) {
			return feed.Invalid("limits."+string(a), "max must not be negative, and window must be whole seconds, up to 31 days")
		}
	}
	for _, b := range feed.ContentBounds {
		if n, ok := r.Bounds[b]; ok && (n < b.Least() || n > b.Most()) {
			return feed.Invalid("bounds."+string(b), fmt.Sprintf("must be %d to %d", b.Least(), b.Most()))
		}
	}
	if n, ok := r.Bounds[feed.Subscriptions]; ok && n < feed.Subscriptions.Least() {
		return feed.Invalid("bounds."+string(feed.Subscriptions), "must be positive")
	}
	return nil
}

// differing returns the names of the settings in which r is not as old.
func (r Rules) differing(old Rules) []string {
	var out []string
	note := func(name string, same bool) {
		if !same {
			out = append(out, name)
		}
	}
	note("machines", r.Machines == old.Machines)
	note("user_subscriptions", r.UserSubscriptions == old.UserSubscriptions)
	note("attachment_prefix", r.AttachmentPrefix == old.AttachmentPrefix)
	note("reactions", slices.Equal(r.Reactions, old.Reactions))
	note("reports_enabled", r.Reports == old.Reports)
	note("report_kinds", slices.Equal(r.ReportKinds, old.ReportKinds))
	for _, a := range Actions {
		note("limits."+string(a), r.Limits[a] == old.Limits[a])
	}
	// Both are filled, so a bound that is not there is that of subscriptions,
	// which cannot be zero.
	for _, b := range append(slices.Clone(feed.ContentBounds), feed.Subscriptions) {
		note("bounds."+string(b), r.Bounds[b] == old.Bounds[b])
	}
	return out
}
