package feeds

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/luminyra/errs"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/wake"
	"github.com/luminyra/writ"
)

// Service is murmur's use cases.
type Service struct {
	Store Store
	Apps  Apps
	// MaxMembers bounds the members of an audience, and MaxSubscriptions the
	// authors that a user subscribes to, of which an app may allow fewer.
	MaxMembers, MaxSubscriptions int
	// Layers are the outermost layers of every use case, such as otelwrit's
	// middleware and writ.Log; nil adds none.
	Layers []writ.Layer
	// Commit runs each command in a transaction of the Store and stages the
	// events it raised in the same one, as outbound.Events.Commit does. Nil
	// runs commands in a Store transaction and drops their events, which
	// suits tests only.
	Commit writ.Layer
	// Audit records what the backends and operators take down and settle; nil
	// records nothing, which suits tests only.
	Audit Recorder
	// Meter counts the backends' changes; nil counts nothing.
	Meter Meter
	// Now is the clock. Nil means time.Now.
	Now func() time.Time

	once sync.Once
	uc   useCases
}

// useCases are the commands and queries, built once.
type useCases struct {
	createPost    writ.Command[CreatePost, Made]
	deletePost    writ.Command[DeletePost, struct{}]
	addComment    writ.Command[AddComment, Made]
	deleteComment writ.Command[DeleteComment, struct{}]
	setReaction   writ.Command[SetReaction, ReactionView]
	addReport     writ.Command[AddReport, Reported]
	settleCase    writ.Command[SettleCase, struct{}]
	addAppeal     writ.Command[AddAppeal, feed.Takedown]
	settleAppeal  writ.Command[SettleAppeal, struct{}]

	putAudience      writ.Command[PutAudience, feed.Outcome]
	deleteAudience   writ.Command[DeleteAudience, feed.Outcome]
	replaceMembers   writ.Command[ReplaceMembers, feed.Outcome]
	setMemberships   writ.Command[SetMemberships, []feed.Outcome]
	setHiddenPairs   writ.Command[SetHiddenPairs, []feed.Outcome]
	setSubscriptions writ.Command[SetSubscriptions, []feed.Outcome]
	subscribe        writ.Command[Subscribe, time.Time]

	forget     writ.Command[forgetRows, int]
	forgetCase writ.Command[forgetCase, struct{}]

	getPost           writ.Query[GetPost, PostView]
	listPosts         writ.Query[ListPosts, Listed[PostView]]
	listComments      writ.Query[ListComments, Listed[CommentView]]
	listReactions     writ.Query[ListReactions, Listed[Reactor]]
	listSubscriptions writ.Query[ListSubscriptions, Listed[SubscriptionView]]
	getPerson         writ.Query[GetPerson, PersonView]
	listTakedowns     writ.Query[ListTakedowns, Listed[feed.Takedown]]
}

// useCases builds the commands and queries on first use, once the fields are
// set.
func (s *Service) useCases() *useCases {
	s.once.Do(func() {
		commit := s.Commit
		if commit == nil {
			commit = writ.Transaction(s.Store)
		}
		writes := append(slices.Clone(s.Layers), writ.Validate(), commit)
		reads := append(slices.Clone(s.Layers), writ.Validate())
		s.uc = useCases{
			createPost:    writ.NewCommand("feeds.CreatePost", createPost{s}, writes...),
			deletePost:    writ.NewCommand("feeds.DeletePost", deletePost{s}, writes...),
			addComment:    writ.NewCommand("feeds.AddComment", addComment{s}, writes...),
			deleteComment: writ.NewCommand("feeds.DeleteComment", deleteComment{s}, writes...),
			setReaction:   writ.NewCommand("feeds.SetReaction", setReaction{s}, writes...),
			addReport:     writ.NewCommand("feeds.AddReport", addReport{s}, writes...),
			settleCase:    writ.NewCommand("feeds.SettleCase", settleCase{s}, writes...),
			addAppeal:     writ.NewCommand("feeds.AddAppeal", addAppeal{s}, writes...),
			settleAppeal:  writ.NewCommand("feeds.SettleAppeal", settleAppeal{s}, writes...),

			putAudience:      writ.NewCommand("feeds.PutAudience", putAudience{s}, writes...),
			deleteAudience:   writ.NewCommand("feeds.DeleteAudience", deleteAudience{s}, writes...),
			replaceMembers:   writ.NewCommand("feeds.ReplaceMembers", replaceMembers{s}, writes...),
			setMemberships:   writ.NewCommand("feeds.SetMemberships", setMemberships{s}, writes...),
			setHiddenPairs:   writ.NewCommand("feeds.SetHiddenPairs", setHiddenPairs{s}, writes...),
			setSubscriptions: writ.NewCommand("feeds.SetSubscriptions", setSubscriptions{s}, writes...),
			subscribe:        writ.NewCommand("feeds.Subscribe", subscribe{s}, writes...),

			forget:     writ.NewCommand("feeds.ForgetRows", forgetHandler{s}, writes...),
			forgetCase: writ.NewCommand("feeds.ForgetCase", forgetCaseHandler{s}, writes...),

			getPost:           writ.NewQuery("feeds.GetPost", writ.Func[GetPost, PostView](s.getPost), reads...),
			listPosts:         writ.NewQuery("feeds.ListPosts", writ.Func[ListPosts, Listed[PostView]](s.listPosts), reads...),
			listComments:      writ.NewQuery("feeds.ListComments", writ.Func[ListComments, Listed[CommentView]](s.listComments), reads...),
			listReactions:     writ.NewQuery("feeds.ListReactions", writ.Func[ListReactions, Listed[Reactor]](s.listReactions), reads...),
			listSubscriptions: writ.NewQuery("feeds.ListSubscriptions", writ.Func[ListSubscriptions, Listed[SubscriptionView]](s.listSubscriptions), reads...),
			getPerson:         writ.NewQuery("feeds.GetPerson", writ.Func[GetPerson, PersonView](s.getPerson), reads...),
			listTakedowns:     writ.NewQuery("feeds.ListTakedowns", writ.Func[ListTakedowns, Listed[feed.Takedown]](s.listTakedowns), reads...),
		}
	})
	return &s.uc
}

// now returns the time to the microsecond, as the database keeps it: the
// lists are ordered by it.
func (s *Service) now() time.Time {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	return now().UTC().Truncate(time.Microsecond)
}

// Made is a post or a comment that a command made, or that the same request
// made before.
type Made struct {
	ID        string
	Duplicate bool
}

// allow takes one from what u may do of an action. known tells whether the
// request was served before: its retry does not count. It runs before the
// command's transaction, so that an attempt that fails counts too, and the
// counter's row is not held meanwhile.
func (s *Service) allow(ctx context.Context, u User, a Action, known func(context.Context) error) error {
	limit := s.Apps.App(u.App).Limits[a]
	if limit == nil {
		return nil
	}
	if known != nil {
		if err := known(ctx); !errors.Is(err, feed.ErrNotFound) {
			return err
		}
	}
	if limit.Allow(ctx, u.App+"\x00"+u.ID) {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return feed.ErrRateLimited
}

// present refuses what a user whom ward deleted still sends with a token
// that outlived them, or that is sent in their name: nothing would delete
// it.
func (s *Service) present(ctx context.Context, u User) error {
	gone, err := s.Store.Deleted(ctx, u)
	if err != nil {
		return err
	}
	if gone {
		return feed.ErrUserDeleted
	}
	return nil
}

// filter returns text as the app's word lists let it pass.
func (s *Service) filter(app, text string) (string, error) {
	f := s.Apps.App(app).Filter
	if f == nil || text == "" {
		return text, nil
	}
	return f.Check(text)
}

// audit records what the backend of app or an operator did, as to says.
func (s *Service) audit(ctx context.Context, app string, to Settled, action, kind, id string, attrs map[string]any) error {
	if s.Audit == nil {
		return nil
	}
	actor := wake.ServiceActor(app)
	if to.By == feed.ByOperator {
		actor = wake.UserActor(to.ByID)
	}
	_, err := s.Audit.Record(ctx, wake.Event{
		Stream: app, Actor: actor, Action: action, Resource: wake.Resource{Type: kind, ID: id},
		Outcome: wake.Success, Reason: to.Reason, Attrs: attrs,
	})
	return err
}

// count counts what came of a backend's changes, once they are committed.
func (s *Service) count(ctx context.Context, kind string, outcomes ...feed.Outcome) {
	if s.Meter == nil {
		return
	}
	for _, o := range outcomes {
		s.Meter.Changed(ctx, kind, o)
	}
}

// Refused reports whether err is a refusal by a rule of murmur, rather than
// a failure, for logs and metrics.
func Refused(err error) bool {
	code, ok := errs.Code.Outer(err)
	return ok && strings.HasPrefix(code, "MURMUR_")
}
