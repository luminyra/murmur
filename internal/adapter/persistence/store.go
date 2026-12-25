// Package persistence keeps murmur's data in PostgreSQL through cask.
//
// Posts and comments never change but to be deleted, which a guarded UPDATE
// does once. Their numbers of comments, replies and reactions, and the
// users' of subscriptions, are counters: the transaction that adds or
// removes a row moves them by one, and only when its statement says that the
// row was not there, or was, so that they hold under any number of calls at
// once. Transactions lock in one order: audiences by name, people by ID, the
// post, its comments and reactions, the case about it and its reports, and
// then the counters.
package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/luminyra/cask"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// Store implements feeds.Store.
type Store struct{ db *cask.DB }

var _ feeds.Store = (*Store)(nil)

// New keeps murmur's data in db, which must be migrated with migrations.FS.
func New(db *cask.DB) *Store { return &Store{db: db} }

// Tx implements feeds.Store.
func (s *Store) Tx(ctx context.Context, fn func(ctx context.Context) error) error {
	return s.db.Tx(ctx, fn)
}

// apart is the condition that the viewer $2 of the app $1 and the user in
// column are not hidden from each other.
func apart(column string) string {
	return "NOT EXISTS (SELECT 1 FROM hidden_pairs h WHERE h.app_id = $1 AND h.user_id = $2 AND h.peer_id = " + column + " AND h.hidden)"
}

// visible is the condition that the viewer $2 of the app $1 may see the
// post, or the listing of one, aliased a. It is the one place that says who
// sees what. It is a CASE, which PostgreSQL only checks rows with: of the
// same said with OR it makes index scans of its own, of every post for
// everyone.
func visible(a string) string {
	return "CASE WHEN " + a + ".author = $2 THEN true" +
		" WHEN EXISTS (SELECT 1 FROM hidden_pairs h WHERE h.app_id = $1 AND h.user_id = $2 AND h.peer_id = " + a + ".author AND h.hidden) THEN false" +
		" WHEN " + a + ".visibility = 1 THEN true" +
		" WHEN " + a + ".visibility = 2 THEN " + member("m.audience_key = ANY ("+a+".audience_keys)") +
		" ELSE false END"
}

// member is the condition that the viewer $2 is a member of the audiences
// that where picks.
func member(where string) string {
	return "EXISTS (SELECT 1 FROM memberships m WHERE m.app_id = $1 AND m.user_id = $2 AND m.member AND " + where + ")"
}

// rows reads every row with scan.
func rows[T any](ctx context.Context, s *Store, scan func(*sql.Rows) (T, error), stmt string, args ...any) ([]T, error) {
	found, err := s.db.Conn(ctx).QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = found.Close() }()
	var out []T
	for found.Next() {
		v, err := scan(found)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, found.Err()
}

// text scans one column of texts.
func text(r *sql.Rows) (string, error) {
	var v string
	err := r.Scan(&v)
	return v, err
}

// value reads one value, and feed.ErrNotFound when there is no row.
func value[T any](ctx context.Context, s *Store, stmt string, args ...any) (T, error) {
	var v T
	err := s.db.Conn(ctx).QueryRowContext(ctx, stmt, args...).Scan(&v)
	return v, missing(err)
}

func missing(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return feed.ErrNotFound
	}
	return err
}

// exec runs a statement and returns how many rows it changed.
func (s *Store) exec(ctx context.Context, stmt string, args ...any) (int64, error) {
	res, err := s.db.Conn(ctx).ExecContext(ctx, stmt, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// column is a JSONB column that holds a V.
type column[T any] struct{ V *T }

// Scan implements sql.Scanner.
func (c column[T]) Scan(src any) error {
	switch src := src.(type) {
	case []byte:
		return json.Unmarshal(src, c.V)
	case string:
		return json.Unmarshal([]byte(src), c.V)
	}
	return errors.New("persistence: not a JSON column")
}

// encoded returns the JSONB of a list or a map, empty for a nil one.
func encoded(empty string, v any, length int) (string, error) {
	if length == 0 {
		return empty, nil
	}
	raw, err := json.Marshal(v)
	return string(raw), err
}

// params numbers the parameters of a statement built in parts.
type params []any

func (p *params) add(v any) string {
	*p = append(*p, v)
	return "$" + strconv.Itoa(len(*p))
}
