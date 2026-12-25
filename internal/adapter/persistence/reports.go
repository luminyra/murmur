package persistence

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

const caseColumns = `c.app_id, c.id, c.subject, c.subject_id, c.post_id, c.author, c.content, c.visibility, c.audiences, c.made_at, c.report_count, c.first_at, c.last_at, c.resolution`

// contentCopy is what a case keeps of what was reported.
type contentCopy struct {
	Text        string            `json:"text,omitempty"`
	Attachments []feed.Attachment `json:"attachments,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	Place       string            `json:"place,omitempty"`
	Refs        []feed.Ref        `json:"refs,omitempty"`
	Attributes  map[string]string `json:"attributes,omitempty"`
}

// caseRow scans caseColumns.
type caseRow struct {
	feed.Case
	subjectID string
	content   contentCopy
	audiences []string
}

func (r *caseRow) scanned() []any {
	c := &r.Case
	return []any{
		&c.App, &c.ID, &c.Subject, &r.subjectID, &c.PostID, &c.Author, column[contentCopy]{&r.content}, &c.Visibility, column[[]string]{&r.audiences},
		&c.MadeAt, &c.Reports, &c.FirstAt, &c.LastAt, &c.Resolution,
	}
}

func (r *caseRow) domain() feed.Case {
	c, x := r.Case, r.content
	if c.Subject == feed.OfComment {
		c.CommentID = r.subjectID
	}
	c.Content = feed.Content{
		Text: x.Text, Attachments: x.Attachments, Tags: x.Tags, Place: x.Place, Refs: x.Refs, Attributes: x.Attributes,
		Visibility: c.Visibility, Audiences: r.audiences,
	}
	return c
}

func (s *Store) oneCase(ctx context.Context, stmt string, args ...any) (feed.Case, error) {
	var r caseRow
	err := s.db.Conn(ctx).QueryRowContext(ctx, stmt, args...).Scan(r.scanned()...)
	return r.domain(), missing(err)
}

const reportColumns = `r.id, r.case_id, r.reporter, r.kind, r.note, r.created_at`

func scannedReport(r *feed.Report) []any {
	return []any{&r.ID, &r.CaseID, &r.Reporter, &r.Kind, &r.Note, &r.CreatedAt}
}

// HoldPost implements feeds.ReportStore. Whoever deletes a comment holds its
// post first.
func (s *Store) HoldPost(ctx context.Context, app, id string) error {
	_, err := value[int](ctx, s, "SELECT 1 FROM posts WHERE app_id = $1 AND id = $2 AND deleted_at IS NULL FOR SHARE", app, id)
	return err
}

// AddReport implements feeds.ReportStore.
func (s *Store) AddReport(ctx context.Context, c feed.Case, r feed.Report) (feed.Case, feed.Report, bool, error) {
	open, err := s.openCase(ctx, c)
	if err != nil {
		return c, r, false, err
	}
	r.CaseID = open.ID
	n, err := s.exec(ctx, `INSERT INTO reports (app_id, id, case_id, reporter, kind, note, created_at) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (app_id, case_id, reporter) WHERE reporter <> '' DO NOTHING`, c.App, r.ID, r.CaseID, r.Reporter, r.Kind, r.Note, r.CreatedAt)
	if err != nil {
		return c, r, false, err
	}
	if n == 0 {
		r, err = s.OpenReport(ctx, feeds.User{App: c.App, ID: r.Reporter}, c.SubjectID())
		return open, r, false, err
	}
	_, err = s.exec(ctx, `UPDATE report_cases SET report_count = report_count + 1, last_at = GREATEST(last_at, $3),
		kinds = jsonb_set(kinds, ARRAY[$4::text], to_jsonb(COALESCE((kinds ->> $4::text)::bigint, 0) + 1)) WHERE app_id = $1 AND id = $2`, c.App, open.ID, r.CreatedAt, r.Kind)
	return open, r, err == nil, err
}

// openCase returns the open case of what c is about, which it holds, and
// stores c when there is none.
func (s *Store) openCase(ctx context.Context, c feed.Case) (feed.Case, error) {
	content, err := json.Marshal(contentCopy{c.Text, c.Attachments, c.Tags, c.Place, c.Refs, c.Attributes})
	if err != nil {
		return c, err
	}
	audiences, err := encoded("[]", c.Audiences, len(c.Audiences))
	if err != nil {
		return c, err
	}
	for {
		if _, err := s.exec(ctx, `INSERT INTO report_cases (app_id, id, subject, subject_id, post_id, author, content, visibility, audiences, made_at, first_at, last_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $11) ON CONFLICT (app_id, subject_id) WHERE settled_at IS NULL DO NOTHING`,
			c.App, c.ID, c.Subject, c.SubjectID(), c.PostID, c.Author, string(content), c.Visibility, audiences, c.MadeAt, c.FirstAt); err != nil {
			return c, err
		}
		open, err := s.oneCase(ctx, "SELECT "+caseColumns+" FROM report_cases c WHERE c.app_id = $1 AND c.subject_id = $2 AND c.settled_at IS NULL FOR UPDATE", c.App, c.SubjectID())
		// The one that was there may have been settled between the two.
		if !errors.Is(err, feed.ErrNotFound) {
			return open, err
		}
	}
}

// OpenReport implements feeds.ReportStore.
func (s *Store) OpenReport(ctx context.Context, u feeds.User, subjectID string) (feed.Report, error) {
	var r feed.Report
	err := s.db.Conn(ctx).QueryRowContext(ctx, "SELECT "+reportColumns+` FROM report_cases c JOIN reports r ON r.app_id = c.app_id AND r.case_id = c.id
		WHERE c.app_id = $1 AND c.subject_id = $2 AND c.settled_at IS NULL AND r.reporter = $3 AND r.reporter <> ''`, u.App, subjectID, u.ID).Scan(scannedReport(&r)...)
	return r, missing(err)
}

// Case implements feeds.ReportStore.
func (s *Store) Case(ctx context.Context, app, id string) (feed.Case, error) {
	return s.oneCase(ctx, "SELECT "+caseColumns+" FROM report_cases c WHERE c.app_id = $1 AND c.id = $2", app, id)
}

// CloseCase implements feeds.ReportStore.
func (s *Store) CloseCase(ctx context.Context, app, subjectID string, to feeds.Settled) (feed.Case, error) {
	return s.oneCase(ctx, `UPDATE report_cases c SET settled_at = $3, resolution = $4, settled_by = $5, settled_by_id = $6, settle_reason = $7
		WHERE c.app_id = $1 AND c.subject_id = $2 AND c.settled_at IS NULL RETURNING `+caseColumns, app, subjectID, to.At, to.Resolution, to.By, to.ByID, to.Reason)
}
