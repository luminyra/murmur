package feeds

import (
	"context"
	"errors"

	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
)

// AddComment comments on a post that the author may see, or answers ReplyTo,
// a comment of it. With ByBackend it is on any post of the app, by an author
// whom neither the post's nor the comment's author is hidden from. The same
// request again returns the first comment.
type AddComment struct {
	Author                           User
	ByBackend                        bool
	PostID, RequestID, Text, ReplyTo string
}

// Validate checks the IDs; the domain checks the rest.
func (c AddComment) Validate() error {
	if err := feed.CheckID("post_id", c.PostID); err != nil {
		return err
	}
	if c.ReplyTo == "" {
		return nil
	}
	return feed.CheckID("reply_to", c.ReplyTo)
}

type addComment struct{ s *Service }

func (h addComment) Handle(ctx context.Context, c AddComment) (Made, error) {
	s := h.s
	post, err := s.commentable(ctx, c)
	if err != nil {
		return Made{}, err
	}
	// A reply can outlive the comment it answered, and the word list and
	// the bounds that allowed it. The post must still be visible to the caller.
	first := func(missing error) (Made, error) {
		m, err := s.Store.CommentByRequest(ctx, c.Author.App, c.Author.ID, c.ByBackend, c.RequestID)
		switch {
		case errors.Is(err, feed.ErrNotFound):
			return Made{}, missing
		case err != nil:
		case m.PostID != c.PostID:
			err = feed.Invalid("request_id", "was used for a comment on another post")
		case m.Deleted:
			err = feed.ErrNotFound
		}
		return Made{ID: m.ID, Duplicate: true}, err
	}
	var replyTo *feed.Comment
	if c.ReplyTo != "" {
		m, err := s.answerable(ctx, c)
		if err != nil {
			return first(err)
		}
		replyTo = &m
	}
	m, err := feed.NewComment(c.Author.ID, c.RequestID, c.ByBackend, c.Text, post, replyTo, s.now())
	if err != nil {
		return Made{}, err
	}
	if err := s.present(ctx, c.Author); err != nil {
		return Made{}, err
	}
	if err := s.Apps.App(m.App).Bounds.CheckComment(m.Text); err != nil {
		return first(err)
	}
	if m.Text, err = s.filter(m.App, m.Text); err != nil {
		return first(err)
	}
	added, err := s.Store.AddComment(ctx, m)
	if err != nil {
		return Made{}, err
	}
	if !added {
		return first(feed.ErrNotFound)
	}
	writ.Raise(ctx, m.Created())
	return Made{ID: m.ID}, nil
}

// commentable returns the post that c is on.
func (s *Service) commentable(ctx context.Context, c AddComment) (feed.Post, error) {
	if !c.ByBackend {
		return s.Store.VisiblePost(ctx, c.Author, c.PostID)
	}
	p, err := s.Store.Post(ctx, c.Author.App, c.PostID)
	if err != nil {
		return p, err
	}
	return p, s.apart(ctx, c.Author, p.Author)
}

// answerable returns the comment that c answers.
func (s *Service) answerable(ctx context.Context, c AddComment) (feed.Comment, error) {
	if !c.ByBackend {
		return s.Store.VisibleComment(ctx, c.Author, c.PostID, c.ReplyTo)
	}
	m, err := s.Store.Comment(ctx, c.Author.App, c.ReplyTo)
	if err != nil {
		return m, err
	}
	if m.PostID != c.PostID {
		return m, feed.ErrNotFound
	}
	return m, s.apart(ctx, c.Author, m.Author)
}

// apart is feed.ErrNotFound for two users who are hidden from each other.
func (s *Service) apart(ctx context.Context, u User, other string) error {
	hidden, err := s.Store.Hidden(ctx, u.App, u.ID, other)
	if err != nil {
		return err
	}
	if hidden {
		return feed.ErrNotFound
	}
	return nil
}

// AddComment adds a comment of u's and returns it, with true when the
// request had made it before.
func (s *Service) AddComment(ctx context.Context, u User, postID, requestID, text, replyTo string) (CommentView, bool, error) {
	if err := s.allow(ctx, u, Commenting, func(ctx context.Context) error {
		_, err := s.Store.CommentByRequest(ctx, u.App, u.ID, false, requestID)
		return err
	}); err != nil {
		return CommentView{}, false, err
	}
	return s.addComment(ctx, AddComment{Author: u, PostID: postID, RequestID: requestID, Text: text, ReplyTo: replyTo})
}

// AddCommentAs adds a comment for the backend of app as author.
func (s *Service) AddCommentAs(ctx context.Context, app, author, postID, requestID, text, replyTo string) (CommentView, bool, error) {
	return s.addComment(ctx, AddComment{Author: User{app, author}, ByBackend: true, PostID: postID, RequestID: requestID, Text: text, ReplyTo: replyTo})
}

func (s *Service) addComment(ctx context.Context, c AddComment) (CommentView, bool, error) {
	made, err := s.useCases().addComment.Handle(ctx, c)
	if err != nil {
		return CommentView{}, false, err
	}
	v, err := s.Store.CommentView(ctx, c.Author.App, made.ID)
	return v, made.Duplicate, err
}
