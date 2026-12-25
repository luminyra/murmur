package console

import (
	"cmp"
	"slices"
	"unicode/utf8"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// Reader is who reads: an admin, or else a viewer, who gets nothing of what
// is not for everyone.
type Reader struct{ Admin bool }

// private says why something for v, of which nothing else is withheld, is
// not shown: opened says that the reader opened it, and that it is not in a
// list.
func (r Reader) private(v feed.Visibility, opened bool) Withheld {
	switch {
	case v == feed.Everyone:
	case !r.Admin:
		return NeedsAdmin
	case !opened:
		return UntilOpened
	}
	return 0
}

func (s *Service) withheld(r Reader, at Standing, v feed.Visibility, opened bool) Withheld {
	switch {
	case at.Deletion.State() != Live:
		return WasDeleted
	case s.ReportedOnly && !at.Reported:
		return NotReported
	}
	return r.private(v, opened)
}

// bare returns c without what anyone wrote.
func bare(c feed.Content) feed.Content {
	out := feed.Content{Visibility: c.Visibility, Audiences: c.Audiences}
	for _, a := range c.Attachments {
		out.Attachments = append(out.Attachments, feed.Attachment{ContentType: a.ContentType})
	}
	for _, r := range c.Refs {
		out.Refs = append(out.Refs, feed.Ref{Kind: r.Kind, ID: r.ID})
	}
	return out
}

// cut returns the start of a long text, and whether there is more.
func cut(text string) (string, bool) {
	if utf8.RuneCountInString(text) <= excerpt {
		return text, false
	}
	return string([]rune(text)[:excerpt]), true
}

func (s *Service) shownPost(r Reader, a feeds.App, p Post, opened bool) Post {
	if p.Withheld = s.withheld(r, p.Standing, p.Visibility, opened); p.Withheld != 0 {
		p.Content = bare(p.Content)
	} else if !opened {
		p.Text, p.Cut = cut(p.Text)
	}
	p.Reactions = nil
	for _, x := range a.Reactions {
		if !x.Private {
			p.Reactions = append(p.Reactions, feeds.ReactionView{Name: x.Name, Count: p.Counts[x.Name]})
		}
	}
	return p
}

func (s *Service) shownComment(r Reader, c Comment, opened bool) Comment {
	if c.Withheld = s.withheld(r, c.Standing, c.Visibility, opened); c.Withheld != 0 {
		c.Text = ""
	} else if !opened {
		c.Text, c.Cut = cut(c.Text)
	}
	return c
}

// shownCase shows the copy that a case has, which was reported.
func shownCase(r Reader, c Case, opened bool) Case {
	if c.Withheld = r.private(c.Visibility, opened); c.Withheld != 0 {
		c.Content = bare(c.Content)
	} else if !opened {
		c.Text, c.Cut = cut(c.Text)
	}
	slices.SortFunc(c.Kinds, func(a, b KindCount) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Kind, b.Kind)) })
	return c
}

// shownReport leaves the note out as the content of what it is about, which
// it may quote.
func shownReport(r Reader, x Report, opened bool) Report {
	if x.Note != "" {
		if x.NoteWithheld = r.private(x.Visibility, opened); x.NoteWithheld != 0 {
			x.Note = ""
		}
	}
	return x
}

func each[T any](items []T, show func(T) T) []T {
	for i := range items {
		items[i] = show(items[i])
	}
	return items
}
