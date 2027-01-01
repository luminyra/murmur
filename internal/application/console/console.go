// Package console is what the operators of murmur's web console read: posts
// and comments whoever may see them, the cases that users' reports make, what
// one user did, and the audit log. It decides how much of what people wrote
// an answer shows: what is not for everyone is for admins alone, and that they
// opened it is recorded. What operators change is in the package feeds.
package console

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/wake"
	"github.com/luminyra/writ"
)

const (
	// CountedTo is the most that a count goes to, so that none reads all of
	// a large table.
	CountedTo = 10_000
	// excerpt is how many characters of a text a list shows.
	excerpt = 280
	// scanned is the most rows that a page of a list looks at for those that
	// match.
	scanned = 5_000
	// takedowns is how many an overview shows, and latest how many of each
	// kind the activity of a user.
	takedowns = 10
	latest    = 5
)

// State is whether a post or a comment is there.
type State int32

// The states.
const (
	Live State = iota + 1
	// Deleted is by its author, or the post's, or with its author.
	Deleted
	// TakenDown is by the backend or an operator.
	TakenDown
)

// Withheld is why the content of something is left out.
type Withheld int32

// The reasons. The zero one leaves nothing out.
const (
	UntilOpened Withheld = iota + 1
	NotReported
	WasDeleted
	// NeedsAdmin is that it is not for everyone, and a viewer asks.
	NeedsAdmin
)

// Deletion is how something was deleted. By is empty when murmur did not
// keep it yet.
type Deletion struct {
	At     time.Time
	By     feed.Actor
	Reason string
}

// State returns the state of what was deleted so, or was not.
func (d Deletion) State() State {
	switch {
	case d.At.IsZero():
		return Live
	case d.By.TakesDown():
		return TakenDown
	}
	return Deleted
}

// Standing is what a post and a comment have alike.
type Standing struct {
	Deletion Deletion
	// Reported says that there is a case about it, open or settled.
	Reported bool
	// OpenCase is the ID of the open one, or empty, and OpenReports how many
	// reports it has.
	OpenCase    string
	OpenReports int64
	Withheld    Withheld
	// Cut says that the text goes on.
	Cut bool
}

// Post is a post as an operator sees it.
type Post struct {
	feeds.PostView
	Standing
	// Counts are the numbers of its reactions that others may know of, by name.
	Counts map[string]int64
}

// Comment is a comment as an operator sees it, with for whom its post is.
type Comment struct {
	feeds.CommentView
	Standing
	Visibility feed.Visibility
	Audiences  []string
}

// Case is a case as an operator sees it.
type Case struct {
	feed.Case
	Kinds    []KindCount
	Settled  feeds.Settled // zero while it is open
	State    State         // of what was reported
	Withheld Withheld
	Cut      bool
}

// Appeal is an appeal as an operator sees it, with what was taken down.
type Appeal struct {
	feed.Takedown
	Withheld Withheld
	Cut      bool
}

// KindCount is how many reports of a case are of a kind.
type KindCount struct {
	Kind  string
	Count int64
}

// Report is a report with what it is about.
type Report struct {
	feed.Report
	Subject           feed.Subject
	PostID, CommentID string
	Author            string
	// Resolution is that of its case, empty while it is open.
	Resolution feed.Resolution
	// Visibility is that of the post it is about, or that the comment is on.
	Visibility feed.Visibility
	// NoteWithheld is why the note is left out.
	NoteWithheld Withheld
}

// Filter selects posts or comments. Empty fields do not filter.
type Filter struct {
	Author, Audience string
	State            State
	Since, Until     time.Time
}

// CaseFilter selects cases: the open ones, or the settled.
type CaseFilter struct {
	Settled bool
	Author  string
}

// Day is what was made on a day of UTC.
type Day struct {
	Date            time.Time
	Posts, Comments int64
}

// Takedown is something that was taken down, as the audit log has it.
type Takedown struct {
	Subject           feed.Subject
	PostID, CommentID string
	Author, Reason    string
	At                time.Time
	By                feed.Actor
	ByID              string
}

// Overview is how an app does.
type Overview struct {
	Days                   []Day
	OpenCases, OpenReports int64
	OpenAppeals            int64
	Takedowns              []Takedown
}

// Counts are how much there is of a user, each up to CountedTo.
type Counts struct {
	DeletedAt                         time.Time
	Posts, Comments                   int64
	PostsTakenDown, CommentsTakenDown int64
	Reports, OpenCases, SettledCases  int64
	Subscribers, Subscriptions        int64
}

// Activity is what a user did in an app.
type Activity struct {
	Counts
	Posts    []Post
	Comments []Comment
	Reports  []Report
	Cases    []Case
}

// Spot is a row that a list came by, and whether it is one of the list.
type Spot struct {
	feeds.Position
	Match bool
}

// Store reads whatever there is in an app, whoever may see it.
type Store interface {
	Tx(ctx context.Context, fn func(ctx context.Context) error) error

	// PostSpots and CommentSpots go through the posts and comments that an
	// index has for the filter, the newest first, and say which match all of
	// it. key is that of the audience.
	PostSpots(ctx context.Context, app string, f Filter, key int64, after feeds.Position, limit int) ([]Spot, error)
	CommentSpots(ctx context.Context, app string, f Filter, key int64, after feeds.Position, limit int) ([]Spot, error)
	// Posts and Comments return those of ids, deleted ones too, the newest
	// first.
	Posts(ctx context.Context, app string, ids []string) ([]Post, error)
	Comments(ctx context.Context, app string, ids []string) ([]Comment, error)
	// CommentsOn returns the comments of a post, the oldest first.
	CommentsOn(ctx context.Context, app, postID string, after feeds.Position, limit int) ([]Comment, error)
	Audience(ctx context.Context, app, name string) (feed.Audience, error)

	// Cases lists cases, the last reported or settled first.
	Cases(ctx context.Context, app string, f CaseFilter, after feeds.Position, limit int) ([]Case, error)
	CaseView(ctx context.Context, app, id string) (Case, error)
	// CaseReports and ReportsBy list the reports of a case and of a user, the
	// newest first.
	CaseReports(ctx context.Context, app, caseID string, after feeds.Position, limit int) ([]Report, error)
	ReportsBy(ctx context.Context, app, user string, after feeds.Position, limit int) ([]Report, error)

	// Appeals lists the appeals that wait, or the settled ones, the latest
	// first, and AppealCount counts those that wait, up to most.
	Appeals(ctx context.Context, app string, settled bool, after feeds.Position, limit int) ([]feed.Takedown, error)
	AppealView(ctx context.Context, app, id string) (feed.Takedown, error)
	AppealCount(ctx context.Context, app string, most int) (int64, error)

	// Days returns the days from since on that have counts.
	Days(ctx context.Context, app string, since time.Time) ([]Day, error)
	// OpenCount counts the open cases, up to most, and their reports.
	OpenCount(ctx context.Context, app string, most int) (cases, reports int64, err error)
	Takedowns(ctx context.Context, app string, limit int) ([]Takedown, error)
	Counts(ctx context.Context, app, user string, most int) (Counts, error)
}

// Auditor records and reads audit events; *wake.Recorder is one.
type Auditor interface {
	feeds.Recorder
	Query(ctx context.Context, q wake.Query) (wake.Page, error)
}

// Service is the use cases.
type Service struct {
	Store Store
	// Apps are the apps that murmur serves.
	Apps feeds.Apps
	// ReportedOnly shows operators the text of what was reported alone.
	ReportedOnly bool
	Audit        Auditor
	// Layers are the outermost layers of every use case, and Commit runs
	// those that record who read something in a transaction. Nil runs them
	// in one of the Store.
	Layers []writ.Layer
	Commit writ.Layer
	// Now is the clock. Nil means time.Now.
	Now func() time.Time

	once sync.Once
	uc   useCases
}

type useCases struct {
	openPost     writ.Command[OpenPost, Post]
	openComment  writ.Command[OpenComment, Comment]
	openComments writ.Command[OpenComments, feeds.Listed[Comment]]
	openCase     writ.Command[OpenCase, Case]
	openAppeal   writ.Command[OpenAppeal, Appeal]
	caseReports  writ.Command[OpenCaseReports, feeds.Listed[Report]]
	userReports  writ.Command[OpenUserReports, feeds.Listed[Report]]

	overview writ.Query[GetOverview, Overview]
	posts    writ.Query[ListPosts, feeds.Listed[Post]]
	comments writ.Query[ListComments, feeds.Listed[Comment]]
	cases    writ.Query[ListCases, feeds.Listed[Case]]
	appeals  writ.Query[ListAppeals, feeds.Listed[Appeal]]
	activity writ.Query[GetActivity, Activity]
	events   writ.Query[wake.Query, wake.Page]
}

func (s *Service) useCases() *useCases {
	s.once.Do(func() {
		commit := s.Commit
		if commit == nil {
			commit = writ.Transaction(s.Store)
		}
		reads := append(slices.Clone(s.Layers), writ.Validate())
		opens := append(slices.Clone(reads), commit)
		s.uc = useCases{
			openPost:     writ.NewCommand("console.OpenPost", writ.Func[OpenPost, Post](s.openPost), opens...),
			openComment:  writ.NewCommand("console.OpenComment", writ.Func[OpenComment, Comment](s.openComment), opens...),
			openComments: writ.NewCommand("console.OpenComments", writ.Func[OpenComments, feeds.Listed[Comment]](s.openComments), opens...),
			openCase:     writ.NewCommand("console.OpenCase", writ.Func[OpenCase, Case](s.openCase), opens...),
			openAppeal:   writ.NewCommand("console.OpenAppeal", writ.Func[OpenAppeal, Appeal](s.openAppeal), opens...),
			caseReports:  writ.NewCommand("console.OpenCaseReports", writ.Func[OpenCaseReports, feeds.Listed[Report]](s.openCaseReports), opens...),
			userReports:  writ.NewCommand("console.OpenUserReports", writ.Func[OpenUserReports, feeds.Listed[Report]](s.openUserReports), opens...),

			overview: writ.NewQuery("console.Overview", writ.Func[GetOverview, Overview](s.overview), reads...),
			posts:    writ.NewQuery("console.ListPosts", writ.Func[ListPosts, feeds.Listed[Post]](s.listPosts), reads...),
			comments: writ.NewQuery("console.ListComments", writ.Func[ListComments, feeds.Listed[Comment]](s.listComments), reads...),
			cases:    writ.NewQuery("console.ListCases", writ.Func[ListCases, feeds.Listed[Case]](s.listCases), reads...),
			appeals:  writ.NewQuery("console.ListAppeals", writ.Func[ListAppeals, feeds.Listed[Appeal]](s.listAppeals), reads...),
			activity: writ.NewQuery("console.Activity", writ.Func[GetActivity, Activity](s.activity), reads...),
			events:   writ.NewQuery("console.AuditEvents", writ.Func[wake.Query, wake.Page](s.Audit.Query), slices.Clone(s.Layers)...),
		}
	})
	return &s.uc
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// App returns the app id, or feed.ErrNotFound for one that murmur does not
// have. One that is turned off is there to read.
func (s *Service) App(id string) (feeds.App, error) {
	if !s.Apps.Has(id) {
		return feeds.App{}, feed.ErrNotFound
	}
	return s.Apps.App(id), nil
}
