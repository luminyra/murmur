// Package feeds holds murmur's use cases: what users do with posts, comments
// and reactions, what they list, and what an app's backend tells of who may
// see what. Each command is in a file of its own and changes the database in
// one transaction.
package feeds

import (
	"context"
	"time"

	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/wake"
)

// User is a user, or a machine, of an app: who calls, or in whose place the
// app's backend does.
type User struct{ App, ID string }

// App is what the use cases know of an app: the rules that operators set.
type App struct {
	// Reactions are the reactions of the app, in the order they are shown.
	Reactions []Reaction
	// UserSubscriptions lets users subscribe themselves, in place of the
	// backend.
	UserSubscriptions bool
	// AttachmentPrefix starts the key of every attachment of a user's post,
	// with {author} in place of their ID. Empty allows any key.
	AttachmentPrefix string
	// Filter checks texts; nil lets all pass.
	Filter Filter
	// Limits hold how often a user may do what; without one, always.
	Limits map[Action]Limiter
	// Bounds are the most that the app takes of what is new, from its users and
	// its backend.
	Bounds feed.Bounds
	// ReportKinds are the kinds of report that users choose from. Without
	// one, they cannot report.
	ReportKinds []string
}

// Apps are the apps that murmur serves at the moment.
type Apps interface {
	// App returns the rules of an app, those of the zero App for one that
	// murmur does not serve.
	App(id string) App
	// Has reports whether murmur keeps anything of an app, also while it is
	// turned off or its rules cannot be read.
	Has(id string) bool
}

// Reaction is a kind of reaction. murmur gives none a meaning.
type Reaction struct {
	Name string
	// Private reactions are seen by the user who set them alone, who lists
	// the posts they are on. They have no count and raise no event.
	Private bool
}

func (a App) reaction(name string) (Reaction, bool) {
	for _, r := range a.Reactions {
		if r.Name == name {
			return r, true
		}
	}
	return Reaction{}, false
}

func (a App) reactionNames() []string {
	names := make([]string, len(a.Reactions))
	for i, r := range a.Reactions {
		names[i] = r.Name
	}
	return names
}

// Filter checks a text against an app's word lists. It returns the text as
// it may be published, or feed.ErrRejected.
type Filter interface {
	Check(text string) (string, error)
}

// Action is something of which a user may do so much at a time.
type Action string

// The actions with a limit.
const (
	Posting     Action = "posts"
	Commenting  Action = "comments"
	Reacting    Action = "reactions"
	Subscribing Action = "subscriptions"
	Reporting   Action = "reports"
)

// Limiter takes one from the allowance of key and reports whether there was
// one.
type Limiter interface {
	Allow(ctx context.Context, key string) bool
}

// Recorder keeps the audit trail; *wake.Recorder is one.
type Recorder interface {
	Record(ctx context.Context, e wake.Event) (wake.Event, error)
}

// Meter counts what the backends' changes came to.
type Meter interface {
	// Changed counts a change of kind, audience, membership, pair or
	// subscription, by its outcome.
	Changed(ctx context.Context, kind string, o feed.Outcome)
}

// PostView is a post as someone sees it.
type PostView struct {
	feed.Post
	Comments int64
	// Reactions are those of the app, in its order.
	Reactions []ReactionView
}

// ReactionView is one kind of reaction to a post.
type ReactionView struct {
	Name string
	// Count is 0 of a private reaction.
	Count int64
	Mine  bool
}

// CommentView is a comment with its number of replies.
type CommentView struct {
	feed.Comment
	Replies int64
}

// PersonView is what murmur counts of a user.
type PersonView struct {
	ID                                string
	Posts, Subscribers, Subscriptions int64
	Subscribed                        bool
}

// SubscriptionView is the other end of a subscription.
type SubscriptionView struct {
	UserID     string
	Since      time.Time
	Subscribed bool
}

// Reactor is a user who has a reaction on a post.
type Reactor struct {
	UserID string
	Since  time.Time
}

// PostFilter selects the posts of a list: at most one of Following, Author,
// Audience and Reaction, and with Tags those that have one of them.
type PostFilter struct {
	Following                  bool
	Author, Audience, Reaction string
	Tags                       []string
}

// CommentFilter selects comments: the replies to ReplyTo, with Top those
// that answer the post, or all.
type CommentFilter struct {
	ReplyTo string
	Top     bool
}

// Position is where a page ended: the time and ID of its last row, by which
// every list is ordered.
type Position struct {
	At time.Time
	ID string
}

// Pair is two users, A before B.
type Pair struct{ A, B string }

// Edge is a subscription of Subscriber to Author.
type Edge struct{ Subscriber, Author string }

// Standing is what a repository keeps of a user, locked.
type Standing struct {
	Subscriptions int64
	Deleted       bool
}

// PostAudience is an audience to which someone posts.
type PostAudience struct {
	feed.Audience
	// Member says that the author is one of its members.
	Member bool
}

// Settled is how a case was settled, by whom, when and why.
type Settled struct {
	Resolution feed.Resolution
	By         feed.Actor
	// ByID is the operator, or the app whose backend it was.
	ByID, Reason string
	At           time.Time
}

// Expiry says of each kind of remains which are deleted: those from before.
type Expiry struct {
	// Tombstones are what is left of what was deleted or forgotten.
	Tombstones time.Time
	// Parts are those of replacements that never became whole.
	Parts time.Time
	// Reports are the settled cases, with their reports, and the takedowns
	// of which no appeal waits.
	Reports time.Time
	// Days are the counts of a day.
	Days time.Time
}

// Store keeps everything. Its methods join the transaction of the context.
// Those that find nothing, or nothing that the user may see, return
// feed.ErrNotFound.
type Store interface {
	Tx(ctx context.Context, fn func(ctx context.Context) error) error

	PostStore
	ReportStore
	AppealStore
	RegisterStore
	Reader
	Cleaner
}

// PostStore keeps posts, comments and reactions.
type PostStore interface {
	// PostAudiences returns those audiences of names that exist, and holds
	// them until the transaction ends, so that none is deleted meanwhile.
	PostAudiences(ctx context.Context, u User, names []string) ([]PostAudience, error)
	// AddPost stores and lists p, for audiences. It reports false, and stores
	// nothing, when the author made the request before.
	AddPost(ctx context.Context, p feed.Post, audiences []PostAudience) (bool, error)
	// PostByRequest returns the post, deleted or not, that a request made.
	PostByRequest(ctx context.Context, app, author string, byBackend bool, requestID string) (feed.Post, error)
	// Post returns a post of app, whoever may see it.
	Post(ctx context.Context, app, id string) (feed.Post, error)
	// VisiblePost returns a post that u may see.
	VisiblePost(ctx context.Context, u User, id string) (feed.Post, error)
	// DeletePost empties p and takes it off the lists, and keeps who deleted
	// it and why. It reports false when it was deleted before.
	DeletePost(ctx context.Context, p feed.Post, by feed.Actor, reason string, now time.Time) (bool, error)
	// WasPost reports whether id is a deleted post of author, or with an empty
	// one of anyone in the app.
	WasPost(ctx context.Context, app, author, id string) (bool, error)

	// AddComment stores c and counts it, as AddPost does; it fails with
	// feed.ErrNotFound when the post or the comment it answers is deleted
	// meanwhile.
	AddComment(ctx context.Context, c feed.Comment) (bool, error)
	CommentByRequest(ctx context.Context, app, author string, byBackend bool, requestID string) (feed.Comment, error)
	Comment(ctx context.Context, app, id string) (feed.Comment, error)
	VisibleComment(ctx context.Context, u User, postID, id string) (feed.Comment, error)
	DeleteComment(ctx context.Context, c feed.Comment, by feed.Actor, reason string, now time.Time) (bool, error)
	// WasComment reports whether id is a deleted comment that user, its author
	// or that of the post postID, might have deleted; with an empty user, of
	// anyone.
	WasComment(ctx context.Context, app, user, postID, id string) (bool, error)

	// SetReaction sets or takes back a reaction of u on p. It returns how
	// many have it then for others to know, and whether u set it for the
	// first time so that others may. One that is set while its kind is private
	// stays known to u alone until u takes it back.
	SetReaction(ctx context.Context, u User, p feed.Post, kind Reaction, active bool, now time.Time) (count int64, first bool, err error)

	// Hidden reports whether two users are hidden from each other.
	Hidden(ctx context.Context, app, a, b string) (bool, error)
	// Deleted reports whether ward deleted a user.
	Deleted(ctx context.Context, u User) (bool, error)
}

// ReportStore keeps reports, in cases.
type ReportStore interface {
	// HoldPost keeps a post, and its comments, from being deleted until the
	// transaction ends.
	HoldPost(ctx context.Context, app, id string) error
	// AddReport stores r in the open case of what c is about, for which it
	// stores c when there is none, and returns that case. If the reporter has
	// a report in it, it stores nothing and returns that report, with false.
	AddReport(ctx context.Context, c feed.Case, r feed.Report) (feed.Case, feed.Report, bool, error)
	// OpenReport returns the report that u has in the open case of a post or
	// a comment.
	OpenReport(ctx context.Context, u User, subjectID string) (feed.Report, error)
	Case(ctx context.Context, app, id string) (feed.Case, error)
	// CloseCase settles the open case of a post or a comment and returns it.
	CloseCase(ctx context.Context, app, subjectID string, to Settled) (feed.Case, error)
}

// AppealStore keeps what was taken down, with the appeals against it.
type AppealStore interface {
	// AddTakedown stores t, unless it is there.
	AddTakedown(ctx context.Context, t feed.Takedown) error
	// Takedown returns the takedown of a post or a comment, and holds it until
	// the transaction ends.
	Takedown(ctx context.Context, app, id string) (feed.Takedown, error)
	// SaveAppeal stores t's appeal.
	SaveAppeal(ctx context.Context, t feed.Takedown) error
	// TakedownsOf lists what was taken down of u's, the latest first.
	TakedownsOf(ctx context.Context, u User, after Position, limit int) ([]feed.Takedown, error)
}

// RegisterStore keeps what the backends tell. The methods that lock hold
// their rows, which they make when they are missing, until the transaction
// ends, always in one order.
type RegisterStore interface {
	LockAudiences(ctx context.Context, app string, names []string) (map[string]*feed.Audience, error)
	SaveAudience(ctx context.Context, a feed.Audience) error
	NewAudienceKey(ctx context.Context) (int64, error)
	// ReplaceMembers makes users the members of a, except where a row of a
	// higher revision than a.MembersAt says otherwise, and returns how many
	// members there are.
	ReplaceMembers(ctx context.Context, a feed.Audience, users []string) (int64, error)
	// MoveMembers gives the members of the key old to a, a deleted audience,
	// without those of revisions up to upTo, and returns how many are left.
	MoveMembers(ctx context.Context, a feed.Audience, old, upTo int64) (int64, error)
	Memberships(ctx context.Context, a feed.Audience, users []string) (map[string]feed.State, error)
	SetMemberships(ctx context.Context, a feed.Audience, states map[string]feed.State) error
	// AddPart keeps a part of a replacement, and returns the users of all
	// parts, which it then forgets, once every one is there. It reports false
	// until then, and feed.Conflict for another number of parts.
	AddPart(ctx context.Context, app, audience string, revision int64, part, parts int, users []string, now time.Time) ([]string, feed.Outcome, error)

	LockPairs(ctx context.Context, app string, pairs []Pair) (map[Pair]feed.State, error)
	SetPairs(ctx context.Context, app string, states map[Pair]feed.State) error

	LockPeople(ctx context.Context, app string, users []string) (map[string]Standing, error)
	Subscriptions(ctx context.Context, app string, edges []Edge) (map[Edge]feed.State, error)
	// SetSubscriptions stores states and moves the counts of both ends by
	// what differs from before.
	SetSubscriptions(ctx context.Context, app string, before, states map[Edge]feed.State, now time.Time) error
}

// Reader reads what a user may see. The lists return up to limit rows after
// a position, or from the start with the zero one.
type Reader interface {
	// PostView returns a post; with an empty user ID, whoever may see it.
	PostView(ctx context.Context, u User, id string, reactions []string) (PostView, error)
	Posts(ctx context.Context, u User, f PostFilter, reactions []string, after Position, limit int) ([]PostView, error)
	// Comments expects that the user may see the post.
	Comments(ctx context.Context, u User, postID string, f CommentFilter, after Position, limit int) ([]CommentView, error)
	CommentView(ctx context.Context, app, id string) (CommentView, error)
	Reactors(ctx context.Context, u User, postID, reaction string, after Position, limit int) ([]Reactor, error)
	// Subscribed lists whom u subscribes to, or with subscribers who
	// subscribes to them.
	Subscribed(ctx context.Context, u User, subscribers bool, after Position, limit int) ([]SubscriptionView, error)
	Person(ctx context.Context, u User, id string) (PersonView, error)
	Audience(ctx context.Context, app, name string) (feed.Audience, error)
}

// Cleaner deletes, a batch at a time, what nobody needs any more.
type Cleaner interface {
	// MarkDeleted records that ward deleted u.
	MarkDeleted(ctx context.Context, u User, now time.Time) error
	// Leaving returns users whom ward deleted and who are not forgotten.
	Leaving(ctx context.Context, limit int) ([]User, error)
	// Forgotten records that nothing is left of u, if they were deleted
	// before a time.
	Forgotten(ctx context.Context, u User, before, now time.Time) error
	PostsOf(ctx context.Context, u User, limit int) ([]string, error)
	CommentsOf(ctx context.Context, u User, limit int) ([]string, error)
	// These delete up to limit rows of u and return how many.
	ForgetReactions(ctx context.Context, u User, limit int) (int, error)
	ForgetSubscriptions(ctx context.Context, u User, limit int) (int, error)
	ForgetMemberships(ctx context.Context, u User, limit int) (int, error)
	ForgetPairs(ctx context.Context, u User, limit int) (int, error)
	// ForgetReports takes u and their notes out of reports they made, which
	// count on.
	ForgetReports(ctx context.Context, u User, limit int) (int, error)

	// ForgetTakedowns deletes the copies of what was taken down of u's, with
	// their appeals.
	ForgetTakedowns(ctx context.Context, u User, limit int) (int, error)

	// CasesOf returns cases, open and settled, about what u wrote, and
	// ForgetCase deletes one with its reports, and returns it.
	CasesOf(ctx context.Context, u User, limit int) ([]string, error)
	ForgetCase(ctx context.Context, app, id string) (feed.Case, error)

	// SweepPost deletes some of the comments and reactions of a deleted
	// post, and reports whether there may be more, of any.
	SweepPost(ctx context.Context, limit int) (bool, error)
	// Expire deletes up to limit of each kind of remains, and returns the
	// most it deleted of one.
	Expire(ctx context.Context, before Expiry, limit int) (int, error)
}
