package console

import (
	"context"
	"errors"
	"time"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/wake"
)

// GetOverview reads how an app does.
type GetOverview struct{ App string }

func (s *Service) overview(ctx context.Context, q GetOverview) (Overview, error) {
	var out Overview
	if _, err := s.App(q.App); err != nil {
		return out, err
	}
	first := s.now().Truncate(24*time.Hour).AddDate(0, 0, 1-feeds.CountedDays)
	counted, err := s.Store.Days(ctx, q.App, first)
	if err != nil {
		return out, err
	}
	out.Days = make([]Day, feeds.CountedDays)
	for i := range out.Days {
		out.Days[i].Date = first.AddDate(0, 0, i)
		for _, d := range counted {
			if d.Date.Equal(out.Days[i].Date) {
				out.Days[i] = d
			}
		}
	}
	if out.OpenCases, out.OpenReports, err = s.Store.OpenCount(ctx, q.App, CountedTo); err != nil {
		return out, err
	}
	if out.OpenAppeals, err = s.Store.AppealCount(ctx, q.App, CountedTo); err != nil {
		return out, err
	}
	out.Takedowns, err = s.Store.Takedowns(ctx, q.App, takedowns)
	return out, err
}

// Overview returns what was posted in app lately, what waits and what was
// taken down.
func (s *Service) Overview(ctx context.Context, app string) (Overview, error) {
	return s.useCases().overview.Handle(ctx, GetOverview{app})
}

// Validate checks the filter.
func (f Filter) Validate() error {
	for field, id := range map[string]string{"author": f.Author, "audience": f.Audience} {
		if id == "" {
			continue
		}
		if err := feed.CheckID(field, id); err != nil {
			return err
		}
	}
	if f.State < Live || f.State > TakenDown {
		return feed.Invalid("state", "is unknown")
	}
	if !f.Since.IsZero() && !f.Until.IsZero() && !f.Since.Before(f.Until) {
		return feed.Invalid("until", "must be after since")
	}
	return nil
}

// ListPosts lists posts of an app, the newest first.
type ListPosts struct {
	Reader
	App string
	Filter
	Page feeds.Page
}

// ListComments lists comments of an app, the newest first.
type ListComments struct {
	Reader
	App string
	Filter
	Page feeds.Page
}

// finder is PostSpots or CommentSpots of the Store.
type finder func(ctx context.Context, app string, f Filter, key int64, after feeds.Position, limit int) ([]Spot, error)

// find returns the IDs of a page, and the token of the next. It goes on
// until the page is full, but looks at no more than scanned rows, so a page
// of a rare thing may be short and have a next one.
func (s *Service) find(ctx context.Context, app string, f Filter, p feeds.Page, spots finder) ([]string, string, error) {
	after, err := p.After()
	if err != nil {
		return nil, "", err
	}
	key := int64(0)
	if f.Audience != "" {
		a, err := s.Store.Audience(ctx, app, f.Audience)
		if errors.Is(err, feed.ErrNotFound) {
			return nil, "", nil
		}
		if err != nil {
			return nil, "", err
		}
		key = a.Key
	}
	size := p.Rows()
	var ids []string
	var last feeds.Position
	for seen, step := 0, size+1; seen < scanned; step *= 4 {
		step = min(step, scanned-seen)
		found, err := spots(ctx, app, f, key, after, step)
		if err != nil {
			return nil, "", err
		}
		for _, x := range found {
			if !x.Match {
				continue
			}
			if len(ids) == size {
				return ids, last.Token(), nil
			}
			ids, last = append(ids, x.ID), x.Position
		}
		if len(found) < step {
			return ids, "", nil
		}
		after, seen = found[len(found)-1].Position, seen+len(found)
	}
	return ids, after.Token(), nil
}

func (s *Service) listPosts(ctx context.Context, q ListPosts) (feeds.Listed[Post], error) {
	var none feeds.Listed[Post]
	app, err := s.App(q.App)
	if err != nil {
		return none, err
	}
	ids, next, err := s.find(ctx, q.App, q.Filter, q.Page, s.Store.PostSpots)
	if err != nil || len(ids) == 0 {
		return feeds.Listed[Post]{Next: next}, err
	}
	found, err := s.Store.Posts(ctx, q.App, ids)
	return feeds.Listed[Post]{Items: each(found, func(p Post) Post { return s.shownPost(q.Reader, app, p, false) }), Next: next}, err
}

// Posts lists a page of the posts of app.
func (s *Service) Posts(ctx context.Context, r Reader, app string, f Filter, p feeds.Page) (feeds.Listed[Post], error) {
	return s.useCases().posts.Handle(ctx, ListPosts{r, app, f, p})
}

func (s *Service) listComments(ctx context.Context, q ListComments) (feeds.Listed[Comment], error) {
	var none feeds.Listed[Comment]
	if _, err := s.App(q.App); err != nil {
		return none, err
	}
	ids, next, err := s.find(ctx, q.App, q.Filter, q.Page, s.Store.CommentSpots)
	if err != nil || len(ids) == 0 {
		return feeds.Listed[Comment]{Next: next}, err
	}
	found, err := s.Store.Comments(ctx, q.App, ids)
	return feeds.Listed[Comment]{Items: each(found, func(c Comment) Comment { return s.shownComment(q.Reader, c, false) }), Next: next}, err
}

// Comments lists a page of the comments of app.
func (s *Service) Comments(ctx context.Context, r Reader, app string, f Filter, p feeds.Page) (feeds.Listed[Comment], error) {
	return s.useCases().comments.Handle(ctx, ListComments{r, app, f, p})
}

// ListCases lists the open cases of an app, or the settled ones.
type ListCases struct {
	Reader
	App string
	CaseFilter
	Page feeds.Page
}

// Validate checks the author.
func (q ListCases) Validate() error {
	if q.Author == "" {
		return nil
	}
	return feed.CheckID("author", q.Author)
}

func (s *Service) listCases(ctx context.Context, q ListCases) (feeds.Listed[Case], error) {
	if _, err := s.App(q.App); err != nil {
		return feeds.Listed[Case]{}, err
	}
	l, err := feeds.List(q.Page, func(after feeds.Position, limit int) ([]Case, error) {
		return s.Store.Cases(ctx, q.App, q.CaseFilter, after, limit)
	}, func(c Case) feeds.Position {
		if q.Settled {
			return feeds.Position{At: c.Settled.At, ID: c.ID}
		}
		return feeds.Position{At: c.LastAt, ID: c.ID}
	})
	each(l.Items, func(c Case) Case { return shownCase(q.Reader, c, false) })
	return l, err
}

// Cases lists a page of the cases of app.
func (s *Service) Cases(ctx context.Context, r Reader, app string, f CaseFilter, p feeds.Page) (feeds.Listed[Case], error) {
	return s.useCases().cases.Handle(ctx, ListCases{r, app, f, p})
}

// CaseSummary returns a case as the lists show it, which opens nothing.
func (s *Service) CaseSummary(ctx context.Context, r Reader, app, id string) (Case, error) {
	c, err := s.Store.CaseView(ctx, app, id)
	return shownCase(r, c, false), err
}

// PostSummary returns a post as the lists show it, which opens nothing.
func (s *Service) PostSummary(ctx context.Context, r Reader, app, id string) (Post, error) {
	a, err := s.App(app)
	if err != nil {
		return Post{}, err
	}
	p, err := s.post(ctx, app, id)
	return s.shownPost(r, a, p, false), err
}

// CommentSummary returns a comment as the lists show it, which opens
// nothing.
func (s *Service) CommentSummary(ctx context.Context, r Reader, app, id string) (Comment, error) {
	found, err := s.Store.Comments(ctx, app, []string{id})
	if err == nil && len(found) == 0 {
		// It went with its post, which was deleted and swept meanwhile.
		err = feed.ErrNotFound
	}
	if err != nil {
		return Comment{}, err
	}
	return s.shownComment(r, found[0], false), nil
}

func reportAt(r Report) feeds.Position { return feeds.Position{At: r.CreatedAt, ID: r.ID} }

func (s *Service) reportsBy(ctx context.Context, app, user string, p feeds.Page) (feeds.Listed[Report], error) {
	return feeds.List(p, func(after feeds.Position, limit int) ([]Report, error) {
		return s.Store.ReportsBy(ctx, app, user, after, limit)
	}, reportAt)
}

// GetActivity reads what a user did in an app.
type GetActivity struct {
	Reader
	App, User string
}

// Validate checks the ID.
func (q GetActivity) Validate() error { return feed.CheckID("user_id", q.User) }

func (s *Service) activity(ctx context.Context, q GetActivity) (Activity, error) {
	var out Activity
	if _, err := s.App(q.App); err != nil {
		return out, err
	}
	var err error
	if out.Counts, err = s.Store.Counts(ctx, q.App, q.User, CountedTo); err != nil {
		return out, err
	}
	page := feeds.Page{Size: latest}
	posts, err := s.listPosts(ctx, ListPosts{q.Reader, q.App, Filter{Author: q.User, State: Live}, page})
	if err != nil {
		return out, err
	}
	comments, err := s.listComments(ctx, ListComments{q.Reader, q.App, Filter{Author: q.User, State: Live}, page})
	if err != nil {
		return out, err
	}
	reports, err := s.reportsBy(ctx, q.App, q.User, page)
	if err != nil {
		return out, err
	}
	each(reports.Items, func(x Report) Report { return shownReport(q.Reader, x, false) })
	cases, err := s.listCases(ctx, ListCases{q.Reader, q.App, CaseFilter{Author: q.User}, page})
	out.Posts, out.Comments, out.Reports, out.Cases = posts.Items, comments.Items, reports.Items, cases.Items
	return out, err
}

// Activity returns what a user did in app.
func (s *Service) Activity(ctx context.Context, r Reader, app, user string) (Activity, error) {
	return s.useCases().activity.Handle(ctx, GetActivity{r, app, user})
}

// AuditEvents lists what operators and backends did, the newest first.
func (s *Service) AuditEvents(ctx context.Context, q wake.Query) (wake.Page, error) {
	return s.useCases().events.Handle(ctx, q)
}
