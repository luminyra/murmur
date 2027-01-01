package feeds

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
)

// CreatePost publishes a post of a user's, or with ByBackend one that the
// backend makes as any author. The same request again returns the first
// post.
type CreatePost struct {
	Author    User
	ByBackend bool
	RequestID string
	Content   feed.Content
}

type createPost struct{ s *Service }

func (h createPost) Handle(ctx context.Context, c CreatePost) (Made, error) {
	s, app := h.s, c.Author.App
	// A new word list, a lower bound or a vanished audience can refuse a new
	// post, but a retry still returns the original post if the author can see
	// it.
	first := func(missing error) (Made, error) {
		p, err := s.Store.PostByRequest(ctx, app, c.Author.ID, c.ByBackend, c.RequestID)
		if errors.Is(err, feed.ErrNotFound) {
			return Made{}, missing
		}
		if err == nil && p.Deleted {
			// Published once, and deleted: a retry does not publish it again.
			err = feed.ErrNotFound
		}
		return Made{ID: p.ID, Duplicate: true}, err
	}
	prefix := ""
	if !c.ByBackend {
		prefix = strings.ReplaceAll(s.Apps.App(app).AttachmentPrefix, "{author}", c.Author.ID)
	}
	p, err := feed.NewPost(app, c.Author.ID, c.RequestID, c.ByBackend, c.Content, prefix, s.now())
	if err != nil {
		return Made{}, err
	}
	if err := s.present(ctx, c.Author); err != nil {
		return Made{}, err
	}
	if err := s.Apps.App(app).Bounds.CheckPost(p.Content); err != nil {
		return first(err)
	}
	if p.Content, err = s.filterContent(app, p.Content); err != nil {
		return first(err)
	}
	audiences, err := s.audiences(ctx, c)
	if err != nil {
		return first(err)
	}
	// The same request at the same moment waits in AddPost for the first one
	// to commit.
	added, err := s.Store.AddPost(ctx, p, audiences)
	if err != nil {
		return Made{}, err
	}
	if !added {
		return first(feed.ErrNotFound)
	}
	writ.Raise(ctx, p.Created())
	return Made{ID: p.ID}, nil
}

// audiences returns those that the post is for, after checking that its
// author may post to them.
func (s *Service) audiences(ctx context.Context, c CreatePost) ([]PostAudience, error) {
	names := slices.Compact(slices.Sorted(slices.Values(c.Content.Audiences)))
	if len(names) == 0 {
		return nil, nil
	}
	found, err := s.Store.PostAudiences(ctx, c.Author, names)
	if err != nil {
		return nil, err
	}
	if c.ByBackend {
		if len(found) < len(names) {
			return nil, feed.ErrAudienceNotFound
		}
		return found, nil
	}
	// A user does not learn whether there is an audience they may not post
	// to.
	if len(found) < len(names) || slices.ContainsFunc(found, func(a PostAudience) bool { return !a.open(c.Author.ID) }) {
		return nil, feed.ErrAudienceRefused
	}
	return found, nil
}

// open reports whether user, of whom a.Member speaks, may post to a.
func (a PostAudience) open(user string) bool {
	return a.Posting == feed.PostingOwner && a.Owner == user || a.Posting == feed.PostingMembers && a.Member
}

// filterContent checks every text of a post that others read. A tag with a
// listed word is refused also where others are masked, for a masked one
// lists nothing.
func (s *Service) filterContent(app string, c feed.Content) (feed.Content, error) {
	var err error
	if c.Text, err = s.filter(app, c.Text); err != nil {
		return c, err
	}
	if c.Place, err = s.filter(app, c.Place); err != nil {
		return c, err
	}
	for i := range c.Refs {
		if c.Refs[i].Title, err = s.filter(app, c.Refs[i].Title); err != nil {
			return c, err
		}
	}
	for _, tag := range c.Tags {
		if passed, err := s.filter(app, tag); err != nil {
			return c, err
		} else if passed != tag {
			return c, feed.ErrRejected
		}
	}
	return c, nil
}

// CreatePost publishes a post of u's and returns it, with true when the
// request had made it before.
func (s *Service) CreatePost(ctx context.Context, u User, requestID string, c feed.Content) (PostView, bool, error) {
	if err := s.allow(ctx, u, Posting, func(ctx context.Context) error {
		_, err := s.Store.PostByRequest(ctx, u.App, u.ID, false, requestID)
		return err
	}); err != nil {
		return PostView{}, false, err
	}
	made, err := s.useCases().createPost.Handle(ctx, CreatePost{Author: u, RequestID: requestID, Content: c})
	if err != nil {
		return PostView{}, false, err
	}
	p, err := s.GetPost(ctx, u, made.ID)
	return p, made.Duplicate, err
}

// CreatePostAs publishes a post for the backend of app as author.
func (s *Service) CreatePostAs(ctx context.Context, app, author, requestID string, c feed.Content) (PostView, bool, error) {
	made, err := s.useCases().createPost.Handle(ctx, CreatePost{Author: User{app, author}, ByBackend: true, RequestID: requestID, Content: c})
	if err != nil {
		return PostView{}, false, err
	}
	p, err := s.GetPost(ctx, User{App: app}, made.ID)
	return p, made.Duplicate, err
}
