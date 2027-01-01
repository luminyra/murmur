package persistence

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

const takedownColumns = `t.app_id, t.id, t.subject, t.post_id, t.author, t.content, t.visibility, t.audiences, t.made_at, t.taken_at, t.taken_by, t.taken_by_id, t.reason,
	t.appeal, t.appealed_at, t.settled_at, t.settled_by, t.granted, t.reply`

func scanTakedown(scan func(...any) error) (feed.Takedown, error) {
	var t feed.Takedown
	var id string
	var x contentCopy
	a := &t.Appeal
	err := scan(&t.App, &id, &t.Subject, &t.PostID, &t.Author, column[contentCopy]{&x}, &t.Visibility, column[[]string]{&t.Audiences}, &t.MadeAt, &t.At, &t.By, &t.ByID, &t.Reason,
		&a.Text, moment{&a.At}, moment{&a.SettledAt}, &a.SettledBy, &a.Granted, &a.Reply)
	if t.Subject == feed.OfComment {
		t.CommentID = id
	}
	t.Content = feed.Content{
		Text: x.Text, Attachments: x.Attachments, Tags: x.Tags, Place: x.Place, Refs: x.Refs, Attributes: x.Attributes,
		Visibility: t.Visibility, Audiences: t.Audiences,
	}
	return t, err
}

func scanTakedowns(r *sql.Rows) (feed.Takedown, error) { return scanTakedown(r.Scan) }

// AddTakedown implements feeds.AppealStore.
func (s *Store) AddTakedown(ctx context.Context, t feed.Takedown) error {
	content, err := json.Marshal(contentCopy{t.Text, t.Attachments, t.Tags, t.Place, t.Refs, t.Attributes})
	if err != nil {
		return err
	}
	audiences, err := encoded("[]", t.Audiences, len(t.Audiences))
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, `INSERT INTO takedowns (app_id, id, subject, post_id, author, content, visibility, audiences, made_at, taken_at, taken_by, taken_by_id, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) ON CONFLICT (app_id, id) DO NOTHING`,
		t.App, t.SubjectID(), t.Subject, t.PostID, t.Author, string(content), t.Visibility, audiences, t.MadeAt, t.At, t.By, t.ByID, t.Reason)
	return err
}

// Takedown implements feeds.AppealStore.
func (s *Store) Takedown(ctx context.Context, app, id string) (feed.Takedown, error) {
	t, err := scanTakedown(s.db.Conn(ctx).QueryRowContext(ctx, "SELECT "+takedownColumns+" FROM takedowns t WHERE t.app_id = $1 AND t.id = $2 FOR UPDATE", app, id).Scan)
	return t, missing(err)
}

// SaveAppeal implements feeds.AppealStore.
func (s *Store) SaveAppeal(ctx context.Context, t feed.Takedown) error {
	a := t.Appeal
	_, err := s.exec(ctx, `UPDATE takedowns SET appeal = $3, appealed_at = $4, settled_at = $5, settled_by = $6, granted = $7, reply = $8 WHERE app_id = $1 AND id = $2`,
		t.App, t.SubjectID(), a.Text, a.At, sql.NullTime{Time: a.SettledAt, Valid: !a.SettledAt.IsZero()}, a.SettledBy, a.Granted, a.Reply)
	return err
}

const takedownsOf = "SELECT " + takedownColumns + ` FROM takedowns t WHERE t.app_id = $1 AND t.author = $2 AND (t.taken_at, t.id) < ($3, $4)
	ORDER BY t.taken_at DESC, t.id DESC LIMIT $5`

// TakedownsOf implements feeds.AppealStore.
func (s *Store) TakedownsOf(ctx context.Context, u feeds.User, after feeds.Position, limit int) ([]feed.Takedown, error) {
	at, id := from(after)
	return rows(ctx, s, scanTakedowns, takedownsOf, u.App, u.ID, at, id, limit)
}

// ForgetTakedowns implements feeds.Cleaner.
func (s *Store) ForgetTakedowns(ctx context.Context, u feeds.User, limit int) (int, error) {
	n, err := s.exec(ctx, "DELETE FROM takedowns WHERE app_id = $1 AND id = ANY (ARRAY(SELECT id FROM takedowns WHERE app_id = $1 AND author = $2 LIMIT $3))", u.App, u.ID, limit)
	return int(n), err
}

const (
	waitingAppeals = "SELECT " + takedownColumns + ` FROM takedowns t WHERE t.app_id = $1 AND t.appealed_at IS NOT NULL AND t.settled_at IS NULL
		AND (t.appealed_at, t.id) < ($2, $3) ORDER BY t.appealed_at DESC, t.id DESC LIMIT $4`
	settledAppeals = "SELECT " + takedownColumns + ` FROM takedowns t WHERE t.app_id = $1 AND t.settled_at IS NOT NULL
		AND (t.settled_at, t.id) < ($2, $3) ORDER BY t.settled_at DESC, t.id DESC LIMIT $4`
)

// Appeals implements console.Store.
func (s consoleStore) Appeals(ctx context.Context, app string, settled bool, after feeds.Position, limit int) ([]feed.Takedown, error) {
	at, id := from(after)
	stmt := waitingAppeals
	if settled {
		stmt = settledAppeals
	}
	return rows(ctx, s.Store, scanTakedowns, stmt, app, at, id, limit)
}

// AppealCount implements console.Store.
func (s consoleStore) AppealCount(ctx context.Context, app string, most int) (int64, error) {
	return value[int64](ctx, s.Store, "SELECT count(*) FROM (SELECT 1 FROM takedowns WHERE app_id = $1 AND appealed_at IS NOT NULL AND settled_at IS NULL LIMIT $2) x", app, most)
}

// AppealView implements console.Store.
func (s consoleStore) AppealView(ctx context.Context, app, id string) (feed.Takedown, error) {
	t, err := scanTakedown(s.db.Conn(ctx).QueryRowContext(ctx, "SELECT "+takedownColumns+" FROM takedowns t WHERE t.app_id = $1 AND t.id = $2 AND t.appealed_at IS NOT NULL", app, id).Scan)
	return t, missing(err)
}
