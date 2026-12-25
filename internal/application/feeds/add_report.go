package feeds

import (
	"context"
	"slices"

	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/writ"
)

// AddReport reports a post that User may see, or CommentID, a comment of it,
// to the operators. While a report of theirs about it is open, it returns
// that one.
type AddReport struct {
	User
	PostID, CommentID string
	Kind, Note        string
}

// Validate checks the IDs; the domain checks the note.
func (c AddReport) Validate() error {
	if err := feed.CheckID("post_id", c.PostID); err != nil {
		return err
	}
	if c.CommentID == "" {
		return nil
	}
	return feed.CheckID("id", c.CommentID)
}

// subject is the ID of what is reported.
func (c AddReport) subject() string {
	if c.CommentID != "" {
		return c.CommentID
	}
	return c.PostID
}

// Reported is a report, with whether it was made before.
type Reported struct {
	feed.Report
	Duplicate bool
}

type addReport struct{ s *Service }

func (h addReport) Handle(ctx context.Context, c AddReport) (Reported, error) {
	s, none := h.s, Reported{}
	if err := s.present(ctx, c.User); err != nil {
		return none, err
	}
	now := s.now()
	r, err := feed.NewReport(c.ID, c.Kind, c.Note, now)
	if err != nil {
		return none, err
	}
	// What is taken down meanwhile waits for the report, and settles it.
	if err := s.Store.HoldPost(ctx, c.App, c.PostID); err != nil {
		return none, err
	}
	p, err := s.Store.VisiblePost(ctx, c.User, c.PostID)
	if err != nil {
		return none, err
	}
	about := p.Case(now)
	if c.CommentID != "" {
		m, err := s.Store.VisibleComment(ctx, c.User, c.PostID, c.CommentID)
		if err != nil {
			return none, err
		}
		about = m.Case(p, now)
	}
	about, r, added, err := s.Store.AddReport(ctx, about, r)
	if err != nil {
		return none, err
	}
	if added {
		writ.Raise(ctx, about.Reported(r))
	}
	return Reported{r, !added}, nil
}

// Report reports a post, or with commentID a comment of it, for u.
func (s *Service) Report(ctx context.Context, c AddReport) (Reported, error) {
	kinds := s.Apps.App(c.App).ReportKinds
	if len(kinds) == 0 {
		return Reported{}, feed.ErrReportsOff
	}
	if !slices.Contains(kinds, c.Kind) {
		return Reported{}, feed.Invalid("kind", "must be one of the app's kinds of report")
	}
	if err := c.Validate(); err != nil {
		return Reported{}, err
	}
	if err := s.allow(ctx, c.User, Reporting, func(ctx context.Context) error {
		_, err := s.Store.OpenReport(ctx, c.User, c.subject())
		return err
	}); err != nil {
		return Reported{}, err
	}
	return s.useCases().addReport.Handle(ctx, c)
}
