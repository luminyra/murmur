package feed

import (
	"crypto/rand"
	"strings"
	"time"

	"github.com/luminyra/writ"
)

// Subject is what a report is about.
type Subject int16

// The subjects, as they are stored.
const (
	OfPost    Subject = 1
	OfComment Subject = 2
)

// Resolution is how a case is settled, as the events name it.
type Resolution string

// The resolutions. SettledByDeletion is murmur's own, after ward deleted who
// wrote what was reported; no case is kept with it.
const (
	Dismissed         Resolution = "dismissed"
	TakenDown         Resolution = "taken_down"
	SettledByDeletion Resolution = "user_deleted"
)

// Case is a post or a comment with the reports of it that are open together,
// or were settled together.
type Case struct {
	App, ID string
	Subject Subject
	// PostID is the post, or the one that the comment CommentID is on.
	PostID, CommentID string
	Author            string
	// Content is a copy of the post, or of the text of the comment for whom
	// its post is, since its author may delete it before anyone decides.
	Content
	MadeAt time.Time

	Reports         int64
	FirstAt, LastAt time.Time
	// Resolution is empty while the case is open.
	Resolution Resolution
}

// SubjectID is the ID of what was reported.
func (c Case) SubjectID() string {
	if c.Subject == OfComment {
		return c.CommentID
	}
	return c.PostID
}

// Case returns a case about p, not yet stored.
func (p Post) Case(now time.Time) Case {
	return Case{
		App: p.App, ID: newCaseID(), Subject: OfPost, PostID: p.ID, Author: p.Author, Content: p.Content, MadeAt: p.CreatedAt,
		FirstAt: now, LastAt: now,
	}
}

// Case returns a case about c, a comment on post, not yet stored.
func (c Comment) Case(post Post, now time.Time) Case {
	return Case{
		App: c.App, ID: newCaseID(), Subject: OfComment, PostID: c.PostID, CommentID: c.ID, Author: c.Author,
		Text: c.Text, Visibility: post.Visibility, Audiences: post.Audiences, MadeAt: c.CreatedAt,
		FirstAt: now, LastAt: now,
	}
}

func newCaseID() string { return "cas_" + strings.ToLower(rand.Text()) }

// Report is what one user said of a post or a comment.
type Report struct {
	ID, CaseID, Reporter string
	Kind, Note           string
	CreatedAt            time.Time
}

// NewReport returns a report by reporter, not yet stored, whose case is
// still to be found.
func NewReport(reporter, kind, note string, now time.Time) (Report, error) {
	note, err := CleanText("note", note, MaxReportNote, true)
	if err != nil {
		return Report{}, err
	}
	return Report{ID: "rpt_" + strings.ToLower(rand.Text()), Reporter: reporter, Kind: kind, Note: note, CreatedAt: now}, nil
}

// ReportMade tells that a user reported something.
type ReportMade struct {
	writ.EventMeta
	ID     string
	Case   Case
	Report Report
}

// Reported returns the event of the report r of c.
func (c Case) Reported(r Report) *ReportMade {
	return &ReportMade{Name: ReportCreated, Aggregate: c.ID, At: r.CreatedAt, ID: newEventID(), Case: c, Report: r}
}

// CaseSettled tells that every open report of something was settled.
type CaseSettled struct {
	writ.EventMeta
	ID     string
	Case   Case
	By     Actor
	Reason string
}

// SettledBy returns the event of the settling of c, which has its
// Resolution.
func (c Case) SettledBy(by Actor, reason string, now time.Time) *CaseSettled {
	return &CaseSettled{Name: ReportSettled, Aggregate: c.ID, At: now, ID: newEventID(), Case: c, By: by, Reason: reason}
}
