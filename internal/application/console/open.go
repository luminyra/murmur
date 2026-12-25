package console

import (
	"context"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/wake"
)

// record keeps that the admin of the context opened something that is not
// for everyone. A viewer opens no such thing.
func (s *Service) record(ctx context.Context, r Reader, app string, v feed.Visibility, action, kind, id, author string, w Withheld) error {
	if v == feed.Everyone || !r.Admin {
		return nil
	}
	// Whether there was a text to read.
	return s.recorded(ctx, app, action, kind, id, map[string]any{"author": author, "shown": w == 0})
}

func (s *Service) recorded(ctx context.Context, app, action, kind, id string, attrs map[string]any) error {
	_, err := s.Audit.Record(ctx, wake.Event{
		Stream: app, Action: action, Resource: wake.Resource{Type: kind, ID: id}, Outcome: wake.Success, Attrs: attrs,
	})
	return err
}

// OpenPost reads a post as a whole.
type OpenPost struct {
	Reader
	App, ID string
}

// Validate checks the ID.
func (c OpenPost) Validate() error { return feed.CheckID("id", c.ID) }

func (s *Service) post(ctx context.Context, app, id string) (Post, error) {
	found, err := s.Store.Posts(ctx, app, []string{id})
	if err == nil && len(found) == 0 {
		err = feed.ErrNotFound
	}
	if err != nil {
		return Post{}, err
	}
	return found[0], nil
}

func (s *Service) openPost(ctx context.Context, c OpenPost) (Post, error) {
	app, err := s.App(c.App)
	if err != nil {
		return Post{}, err
	}
	p, err := s.post(ctx, c.App, c.ID)
	if err != nil {
		return Post{}, err
	}
	p = s.shownPost(c.Reader, app, p, true)
	return p, s.record(ctx, c.Reader, c.App, p.Visibility, "post.read", "post", p.ID, p.Author, p.Withheld)
}

// Post opens a post for the operator of ctx.
func (s *Service) Post(ctx context.Context, r Reader, app, id string) (Post, error) {
	return s.useCases().openPost.Handle(ctx, OpenPost{r, app, id})
}

// OpenComment reads a comment as a whole.
type OpenComment struct {
	Reader
	App, ID string
}

// Validate checks the ID.
func (c OpenComment) Validate() error { return feed.CheckID("id", c.ID) }

func (s *Service) openComment(ctx context.Context, c OpenComment) (Comment, error) {
	if _, err := s.App(c.App); err != nil {
		return Comment{}, err
	}
	found, err := s.Store.Comments(ctx, c.App, []string{c.ID})
	if err == nil && len(found) == 0 {
		err = feed.ErrNotFound
	}
	if err != nil {
		return Comment{}, err
	}
	m := s.shownComment(c.Reader, found[0], true)
	return m, s.record(ctx, c.Reader, c.App, m.Visibility, "comment.read", "comment", m.ID, m.Author, m.Withheld)
}

// Comment opens a comment for the operator of ctx.
func (s *Service) Comment(ctx context.Context, r Reader, app, id string) (Comment, error) {
	return s.useCases().openComment.Handle(ctx, OpenComment{r, app, id})
}

// OpenComments reads a page of the comments of a post, the oldest first.
type OpenComments struct {
	Reader
	App, PostID string
	Page        feeds.Page
}

// Validate checks the ID.
func (c OpenComments) Validate() error { return feed.CheckID("post_id", c.PostID) }

func (s *Service) openComments(ctx context.Context, c OpenComments) (feeds.Listed[Comment], error) {
	var none feeds.Listed[Comment]
	if _, err := s.App(c.App); err != nil {
		return none, err
	}
	p, err := s.post(ctx, c.App, c.PostID)
	if err != nil || p.Deletion.State() != Live {
		// The comments of a deleted post are gone with it.
		return none, err
	}
	l, err := feeds.List(c.Page, func(after feeds.Position, limit int) ([]Comment, error) {
		return s.Store.CommentsOn(ctx, c.App, c.PostID, after, limit)
	}, func(m Comment) feeds.Position { return feeds.Position{At: m.CreatedAt, ID: m.ID} })
	if err != nil {
		return none, err
	}
	shown := NotReported // unless one of them is
	for i, m := range l.Items {
		if l.Items[i] = s.shownComment(c.Reader, m, true); l.Items[i].Withheld == 0 {
			shown = 0
		}
	}
	return l, s.record(ctx, c.Reader, c.App, p.Visibility, "post.read_comments", "post", p.ID, p.Author, shown)
}

// PostComments opens a page of the comments of a post for the operator of
// ctx.
func (s *Service) PostComments(ctx context.Context, r Reader, app, postID string, p feeds.Page) (feeds.Listed[Comment], error) {
	return s.useCases().openComments.Handle(ctx, OpenComments{r, app, postID, p})
}

// OpenCase reads a case as a whole.
type OpenCase struct {
	Reader
	App, ID string
}

// Validate checks the ID.
func (c OpenCase) Validate() error { return feed.CheckID("id", c.ID) }

func (s *Service) openCase(ctx context.Context, c OpenCase) (Case, error) {
	if _, err := s.App(c.App); err != nil {
		return Case{}, err
	}
	v, err := s.Store.CaseView(ctx, c.App, c.ID)
	if err != nil {
		return Case{}, err
	}
	return shownCase(c.Reader, v, true), s.record(ctx, c.Reader, c.App, v.Visibility, "case.read", "case", v.ID, v.Author, 0)
}

// Case opens a case for the operator of ctx.
func (s *Service) Case(ctx context.Context, r Reader, app, id string) (Case, error) {
	return s.useCases().openCase.Handle(ctx, OpenCase{r, app, id})
}

// OpenCaseReports reads a page of the reports of a case, the newest first.
type OpenCaseReports struct {
	Reader
	App, Case string
	Page      feeds.Page
}

// Validate checks the ID.
func (c OpenCaseReports) Validate() error { return feed.CheckID("case_id", c.Case) }

func (s *Service) openCaseReports(ctx context.Context, c OpenCaseReports) (feeds.Listed[Report], error) {
	var none feeds.Listed[Report]
	if _, err := s.App(c.App); err != nil {
		return none, err
	}
	if _, err := s.Store.CaseView(ctx, c.App, c.Case); err != nil {
		return none, err
	}
	l, err := feeds.List(c.Page, func(after feeds.Position, limit int) ([]Report, error) {
		return s.Store.CaseReports(ctx, c.App, c.Case, after, limit)
	}, reportAt)
	if err != nil {
		return none, err
	}
	return l, s.openNotes(ctx, c.Reader, c.App, "case", c.Case, l.Items)
}

// CaseReports opens a page of the reports of a case for the operator of ctx.
func (s *Service) CaseReports(ctx context.Context, r Reader, app, id string, p feeds.Page) (feeds.Listed[Report], error) {
	return s.useCases().caseReports.Handle(ctx, OpenCaseReports{r, app, id, p})
}

// OpenUserReports reads a page of the reports that a user made, the newest
// first.
type OpenUserReports struct {
	Reader
	App, User string
	Page      feeds.Page
}

// Validate checks the ID.
func (c OpenUserReports) Validate() error { return feed.CheckID("user_id", c.User) }

func (s *Service) openUserReports(ctx context.Context, c OpenUserReports) (feeds.Listed[Report], error) {
	if _, err := s.App(c.App); err != nil {
		return feeds.Listed[Report]{}, err
	}
	l, err := s.reportsBy(ctx, c.App, c.User, c.Page)
	if err != nil {
		return feeds.Listed[Report]{}, err
	}
	return l, s.openNotes(ctx, c.Reader, c.App, "user", c.User, l.Items)
}

// UserReports opens a page of the reports that a user made for the operator
// of ctx.
func (s *Service) UserReports(ctx context.Context, r Reader, app, user string, p feeds.Page) (feeds.Listed[Report], error) {
	return s.useCases().userReports.Handle(ctx, OpenUserReports{r, app, user, p})
}

// openNotes shows the notes of a page of reports, and records it once when
// an admin reads any about something that is not for everyone.
func (s *Service) openNotes(ctx context.Context, r Reader, app, kind, id string, page []Report) error {
	private := 0
	for i, x := range page {
		if page[i] = shownReport(r, x, true); x.Visibility != feed.Everyone && page[i].Note != "" {
			private++
		}
	}
	if private == 0 {
		return nil
	}
	return s.recorded(ctx, app, kind+".read_reports", kind, id, map[string]any{"notes": private})
}
