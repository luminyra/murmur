package feeds

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/luminyra/murmur/internal/domain/feed"
)

// Page asks for one page of a list.
type Page struct {
	Size  int
	Token string
}

// The sizes of a page.
const (
	defaultPage = 20
	maxPage     = 100
)

// Listed is a page of a list, with the token of the next one, empty on the
// last.
type Listed[T any] struct {
	Items []T
	Next  string
}

// token is a Position as a client holds it, to the microsecond, as the
// database keeps times.
type token struct {
	At int64  `json:"t"`
	ID string `json:"i"`
}

// maxToken is the last time a token may hold.
var maxToken = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()

// Token returns the token of the page after p.
func (p Position) Token() string {
	raw, _ := json.Marshal(token{At: p.At.UnixMicro(), ID: p.ID}) //nolint:errchkjson // a number and a string
	return base64.RawURLEncoding.EncodeToString(raw)
}

// Rows is how many rows the page holds.
func (p Page) Rows() int {
	if p.Size <= 0 {
		return defaultPage
	}
	return min(p.Size, maxPage)
}

// After returns where the page starts, zero for the first one.
func (p Page) After() (Position, error) {
	if p.Token == "" {
		return Position{}, nil
	}
	var t token
	raw, err := base64.RawURLEncoding.DecodeString(p.Token)
	if err != nil || json.Unmarshal(raw, &t) != nil || feed.CheckID("id", t.ID) != nil || t.At <= 0 || t.At > maxToken {
		return Position{}, feed.ErrPageToken
	}
	return Position{At: time.UnixMicro(t.At).UTC(), ID: t.ID}, nil
}

// List reads one page with read, which it asks for one row more than the
// page holds, to know whether another follows.
func List[T any](p Page, read func(after Position, limit int) ([]T, error), at func(T) Position) (Listed[T], error) {
	after, err := p.After()
	if err != nil {
		return Listed[T]{}, err
	}
	size := p.Rows()
	rows, err := read(after, size+1)
	if err != nil || len(rows) <= size {
		return Listed[T]{Items: rows}, err
	}
	return Listed[T]{Items: rows[:size], Next: at(rows[size-1]).Token()}, nil
}

// GetPost reads a post that User may see, or with an empty user ID any of
// the app's.
type GetPost struct {
	User
	PostID string
}

// Validate checks the ID.
func (q GetPost) Validate() error { return feed.CheckID("id", q.PostID) }

func (s *Service) getPost(ctx context.Context, q GetPost) (PostView, error) {
	app := s.Apps.App(q.App)
	p, err := s.Store.PostView(ctx, q.User, q.PostID, app.reactionNames())
	if err != nil {
		return PostView{}, err
	}
	return app.shown(p), nil
}

// shown leaves the count out of private reactions.
func (a App) shown(p PostView) PostView {
	for i, r := range a.Reactions {
		if r.Private {
			p.Reactions[i].Count = 0
		}
	}
	return p
}

// GetPost returns a post that u may see; with an empty user ID, any of the
// app's.
func (s *Service) GetPost(ctx context.Context, u User, id string) (PostView, error) {
	return s.useCases().getPost.Handle(ctx, GetPost{u, id})
}

// ListPosts lists posts that User may see, the newest first.
type ListPosts struct {
	User
	Filter PostFilter
	Page   Page
}

// Validate checks the filter.
func (q ListPosts) Validate() error {
	f, sources := q.Filter, 0
	if f.Following {
		sources++
	}
	for field, id := range map[string]string{"author": f.Author, "audience": f.Audience, "reaction": f.Reaction} {
		if id == "" {
			continue
		}
		sources++
		if err := feed.CheckID(field, id); err != nil {
			return err
		}
	}
	if sources > 1 {
		return feed.Invalid("following", "goes with none of author, audience and reaction, nor they with each other")
	}
	return nil
}

func (s *Service) listPosts(ctx context.Context, q ListPosts) (Listed[PostView], error) {
	app, f := s.Apps.App(q.App), q.Filter
	var err error
	if f.Tags, err = feed.CleanTags(f.Tags); err != nil {
		return Listed[PostView]{}, err
	}
	if f.Reaction != "" {
		if r, ok := app.reaction(f.Reaction); !ok {
			return Listed[PostView]{}, feed.ErrUnknownReaction
		} else if !r.Private {
			return Listed[PostView]{}, feed.Invalid("reaction", "must be a private one")
		}
	}
	return List(q.Page, func(after Position, limit int) ([]PostView, error) {
		rows, err := s.Store.Posts(ctx, q.User, f, app.reactionNames(), after, limit)
		for i := range rows {
			rows[i] = app.shown(rows[i])
		}
		return rows, err
	}, func(p PostView) Position { return Position{p.CreatedAt, p.ID} })
}

// ListPosts lists a page of posts that u may see.
func (s *Service) ListPosts(ctx context.Context, u User, f PostFilter, p Page) (Listed[PostView], error) {
	return s.useCases().listPosts.Handle(ctx, ListPosts{u, f, p})
}

// ListComments lists comments of a post that User may see, the oldest
// first.
type ListComments struct {
	User
	PostID string
	Filter CommentFilter
	Page   Page
}

// Validate checks the IDs.
func (q ListComments) Validate() error {
	if err := feed.CheckID("post_id", q.PostID); err != nil {
		return err
	}
	if q.Filter.ReplyTo == "" {
		return nil
	}
	if q.Filter.Top {
		return feed.Invalid("top_level", "does not go with reply_to")
	}
	return feed.CheckID("reply_to", q.Filter.ReplyTo)
}

func (s *Service) listComments(ctx context.Context, q ListComments) (Listed[CommentView], error) {
	if _, err := s.Store.VisiblePost(ctx, q.User, q.PostID); err != nil {
		return Listed[CommentView]{}, err
	}
	return List(q.Page, func(after Position, limit int) ([]CommentView, error) {
		return s.Store.Comments(ctx, q.User, q.PostID, q.Filter, after, limit)
	}, func(c CommentView) Position { return Position{c.CreatedAt, c.ID} })
}

// ListComments lists a page of the comments of a post.
func (s *Service) ListComments(ctx context.Context, u User, postID string, f CommentFilter, p Page) (Listed[CommentView], error) {
	return s.useCases().listComments.Handle(ctx, ListComments{u, postID, f, p})
}

// GetComment returns any comment of app, for its backend.
func (s *Service) GetComment(ctx context.Context, app, id string) (CommentView, error) {
	if err := feed.CheckID("id", id); err != nil {
		return CommentView{}, err
	}
	return s.Store.CommentView(ctx, app, id)
}

// ListReactions lists who has a public reaction on a post that User may
// see, the latest first.
type ListReactions struct {
	User
	PostID, Reaction string
	Page             Page
}

// Validate checks the ID.
func (q ListReactions) Validate() error { return feed.CheckID("post_id", q.PostID) }

func (s *Service) listReactions(ctx context.Context, q ListReactions) (Listed[Reactor], error) {
	var none Listed[Reactor]
	r, ok := s.Apps.App(q.App).reaction(q.Reaction)
	if !ok {
		return none, feed.ErrUnknownReaction
	}
	if r.Private {
		return none, feed.ErrPrivateReaction
	}
	if _, err := s.Store.VisiblePost(ctx, q.User, q.PostID); err != nil {
		return none, err
	}
	return List(q.Page, func(after Position, limit int) ([]Reactor, error) {
		return s.Store.Reactors(ctx, q.User, q.PostID, q.Reaction, after, limit)
	}, func(r Reactor) Position { return Position{r.Since, r.UserID} })
}

// ListReactions lists a page of who has a reaction on a post.
func (s *Service) ListReactions(ctx context.Context, u User, postID, reaction string, p Page) (Listed[Reactor], error) {
	return s.useCases().listReactions.Handle(ctx, ListReactions{u, postID, reaction, p})
}

// ListSubscriptions lists whom User subscribes to, or who subscribes to
// them, the latest first.
type ListSubscriptions struct {
	User
	Subscribers bool
	Page        Page
}

func (s *Service) listSubscriptions(ctx context.Context, q ListSubscriptions) (Listed[SubscriptionView], error) {
	return List(q.Page, func(after Position, limit int) ([]SubscriptionView, error) {
		return s.Store.Subscribed(ctx, q.User, q.Subscribers, after, limit)
	}, func(v SubscriptionView) Position { return Position{v.Since, v.UserID} })
}

// ListSubscriptions lists a page of whom u subscribes to, or with
// subscribers of who subscribes to them.
func (s *Service) ListSubscriptions(ctx context.Context, u User, subscribers bool, p Page) (Listed[SubscriptionView], error) {
	return s.useCases().listSubscriptions.Handle(ctx, ListSubscriptions{u, subscribers, p})
}

// GetPerson reads the counts of a user, as User sees them.
type GetPerson struct {
	User
	Person string
}

// Validate checks the ID.
func (q GetPerson) Validate() error { return feed.CheckID("user_id", q.Person) }

func (s *Service) getPerson(ctx context.Context, q GetPerson) (PersonView, error) {
	if hidden, err := s.Store.Hidden(ctx, q.App, q.ID, q.Person); err != nil || hidden {
		return PersonView{ID: q.Person}, err
	}
	return s.Store.Person(ctx, q.User, q.Person)
}

// GetPerson returns the counts of a user.
func (s *Service) GetPerson(ctx context.Context, u User, id string) (PersonView, error) {
	return s.useCases().getPerson.Handle(ctx, GetPerson{u, id})
}
