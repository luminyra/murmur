package console

import (
	"context"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// shownAppeal shows the copy of what was taken down, and what its author
// says, which may quote it.
func shownAppeal(r Reader, t feed.Takedown, opened bool) Appeal {
	a := Appeal{Takedown: t}
	if a.Withheld = r.private(t.Visibility, opened); a.Withheld != 0 {
		a.Content, a.Appeal.Text = bare(t.Content), ""
	} else if !opened {
		a.Text, a.Cut = cut(t.Text)
	}
	return a
}

// ListAppeals lists the appeals of an app that wait, or the settled ones.
type ListAppeals struct {
	Reader
	App     string
	Settled bool
	Page    feeds.Page
}

func (s *Service) listAppeals(ctx context.Context, q ListAppeals) (feeds.Listed[Appeal], error) {
	var none feeds.Listed[Appeal]
	if _, err := s.App(q.App); err != nil {
		return none, err
	}
	l, err := feeds.List(q.Page, func(after feeds.Position, limit int) ([]feed.Takedown, error) {
		return s.Store.Appeals(ctx, q.App, q.Settled, after, limit)
	}, func(t feed.Takedown) feeds.Position {
		if q.Settled {
			return feeds.Position{At: t.Appeal.SettledAt, ID: t.SubjectID()}
		}
		return feeds.Position{At: t.Appeal.At, ID: t.SubjectID()}
	})
	if err != nil {
		return none, err
	}
	out := feeds.Listed[Appeal]{Next: l.Next}
	for _, t := range l.Items {
		out.Items = append(out.Items, shownAppeal(q.Reader, t, false))
	}
	return out, nil
}

// Appeals lists a page of the appeals of app.
func (s *Service) Appeals(ctx context.Context, r Reader, app string, settled bool, p feeds.Page) (feeds.Listed[Appeal], error) {
	return s.useCases().appeals.Handle(ctx, ListAppeals{r, app, settled, p})
}

// OpenAppeal reads an appeal as a whole.
type OpenAppeal struct {
	Reader
	App, ID string
}

// Validate checks the ID.
func (c OpenAppeal) Validate() error { return feed.CheckID("id", c.ID) }

func (s *Service) openAppeal(ctx context.Context, c OpenAppeal) (Appeal, error) {
	if _, err := s.App(c.App); err != nil {
		return Appeal{}, err
	}
	t, err := s.Store.AppealView(ctx, c.App, c.ID)
	if err != nil {
		return Appeal{}, err
	}
	return shownAppeal(c.Reader, t, true), s.record(ctx, c.Reader, c.App, t.Visibility, "appeal.read", "appeal", c.ID, t.Author, 0)
}

// Appeal opens an appeal for the operator of ctx.
func (s *Service) Appeal(ctx context.Context, r Reader, app, id string) (Appeal, error) {
	return s.useCases().openAppeal.Handle(ctx, OpenAppeal{r, app, id})
}

// AppealSummary returns an appeal as the lists show it, which opens nothing.
func (s *Service) AppealSummary(ctx context.Context, r Reader, app, id string) (Appeal, error) {
	t, err := s.Store.AppealView(ctx, app, id)
	return shownAppeal(r, t, false), err
}
