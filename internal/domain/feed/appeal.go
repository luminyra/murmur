package feed

import (
	"time"

	"github.com/luminyra/writ"
)

// Takedown is a post or a comment that an operator or the app's backend took
// down, whose author may appeal once.
type Takedown struct {
	App     string
	Subject Subject
	// PostID is the post, or the one that the comment CommentID was on.
	PostID, CommentID string
	Author            string
	// Content is a copy, as that of a Case.
	Content
	MadeAt time.Time

	At     time.Time
	By     Actor
	ByID   string
	Reason string
	Appeal Appeal
}

// Appeal is what the author of a Takedown says against it. At is zero
// without one, and SettledAt while it waits.
type Appeal struct {
	Text      string
	At        time.Time
	SettledAt time.Time
	SettledBy string
	Granted   bool
	Reply     string
}

// SubjectID is the ID of what was taken down, which is that of the takedown.
func (t Takedown) SubjectID() string {
	if t.Subject == OfComment {
		return t.CommentID
	}
	return t.PostID
}

// TakenDown returns the takedown of what c is about.
func (c Case) TakenDown(by Actor, byID, reason string, now time.Time) Takedown {
	return Takedown{
		App: c.App, Subject: c.Subject, PostID: c.PostID, CommentID: c.CommentID, Author: c.Author, Content: c.Content, MadeAt: c.MadeAt,
		At: now, By: by, ByID: byID, Reason: reason,
	}
}

// AppealChanged tells that the author of something appealed its takedown, or
// that an operator settled the appeal.
type AppealChanged struct {
	writ.EventMeta
	ID       string
	Takedown Takedown
}

// Appealed returns the event of t's appeal, which was made or settled just
// now.
func (t Takedown) Appealed() *AppealChanged {
	name, at := AppealCreated, t.Appeal.At
	if !t.Appeal.SettledAt.IsZero() {
		name, at = AppealSettled, t.Appeal.SettledAt
	}
	return &AppealChanged{Name: name, Aggregate: t.SubjectID(), At: at, ID: newEventID(), Takedown: t}
}
