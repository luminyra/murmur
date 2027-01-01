package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/luminyra/conf/stored"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/ward/sdk/go/apps"
)

// Settings implements settings.Store.
type Settings struct{ *Store }

var _ settings.Store = Settings{}

// Settings keeps what operators set up.
func (s *Store) Settings() Settings { return Settings{s} }

// Touch implements settings.Store.
func (s Settings) Touch(ctx context.Context) (int64, error) {
	return value[int64](ctx, s.Store, "UPDATE settings_revision SET revision = revision + 1 RETURNING revision")
}

// Revision implements settings.Store.
func (s Settings) Revision(ctx context.Context) (int64, error) {
	return value[int64](ctx, s.Store, "SELECT revision FROM settings_revision")
}

// Everything implements settings.Store.
func (s Settings) Everything(ctx context.Context, known map[string]string) (settings.Everything, error) {
	var out settings.Everything
	digests, err := encoded("{}", known, len(known))
	if err != nil {
		return out, err
	}
	err = s.db.TxWith(ctx, sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}, func(ctx context.Context) error {
		var err error
		if out.Apps, err = s.Apps(ctx); err != nil {
			return err
		}
		if out.Keys, err = rows(ctx, s.Store, scanKey, "SELECT "+keyColumns+" FROM app_keys"); err != nil {
			return err
		}
		if out.Webhooks, err = rows(ctx, s.Store, scanWebhook, "SELECT "+webhookColumns+" FROM app_webhooks"); err != nil {
			return err
		}
		out.Filters, err = rows(ctx, s.Store, scanFilter, `SELECT app_id, mode, CASE WHEN $1::jsonb->>app_id = digest THEN '' ELSE words END, digest, revision, updated_at
			FROM (SELECT *, `+wordsDigest+` AS digest FROM app_filters) f`, digests)
		return err
	})
	return out, err
}

// rulesJSON is the settings column of apps.
type rulesJSON struct {
	Machines          bool                         `json:"machines,omitempty"`
	UserSubscriptions bool                         `json:"user_subscriptions,omitempty"`
	AttachmentPrefix  string                       `json:"attachment_prefix,omitempty"`
	Reactions         []reactionJSON               `json:"reactions,omitempty"`
	Reports           bool                         `json:"reports,omitempty"`
	ReportKinds       []string                     `json:"report_kinds,omitempty"`
	Limits            map[feeds.Action]settingRate `json:"limits,omitempty"`
	Bounds            feed.Bounds                  `json:"bounds,omitempty"`
}

type reactionJSON struct {
	Name    string `json:"name"`
	Private bool   `json:"private,omitempty"`
}

type settingRate struct {
	Max           int   `json:"max"`
	WindowSeconds int64 `json:"window_seconds"`
}

const appColumns = "app_id, enabled, settings, ward_key, ward_key_hint, revision, created_at, updated_at"

// scanApp reads an app. What cannot be used of it is its Problem, and no error:
// the other apps go on.
func scanApp(r *sql.Rows) (settings.App, error) {
	var a settings.App
	var raw []byte
	if err := r.Scan(&a.ID, &a.Enabled, &raw, &a.WardKey, &a.WardKeyHint, &a.Revision, &a.CreateTime, &a.UpdateTime); err != nil {
		return a, err
	}
	a.CreateTime, a.UpdateTime = a.CreateTime.UTC(), a.UpdateTime.UTC()
	var x rulesJSON
	if err := json.Unmarshal(raw, &x); err != nil {
		a.Problem = fmt.Errorf("%w: %w", settings.ErrUnreadable, err)
		return a, nil
	}
	rules := settings.Rules{
		Machines: x.Machines, UserSubscriptions: x.UserSubscriptions, AttachmentPrefix: x.AttachmentPrefix,
		Reports: x.Reports, ReportKinds: x.ReportKinds, Limits: map[feeds.Action]settings.Rate{}, Bounds: x.Bounds,
	}
	for _, r := range x.Reactions {
		rules.Reactions = append(rules.Reactions, feeds.Reaction(r))
	}
	for action, l := range x.Limits {
		rules.Limits[action] = settings.Rate{Max: l.Max, Window: time.Duration(l.WindowSeconds) * time.Second}
	}
	a.Rules, a.Problem = rules.Checked()
	return a, nil
}

func encodedRules(r settings.Rules) (string, error) {
	x := rulesJSON{
		Machines: r.Machines, UserSubscriptions: r.UserSubscriptions, AttachmentPrefix: r.AttachmentPrefix,
		Reports: r.Reports, ReportKinds: r.ReportKinds, Limits: map[feeds.Action]settingRate{}, Bounds: r.Bounds,
	}
	for _, y := range r.Reactions {
		x.Reactions = append(x.Reactions, reactionJSON(y))
	}
	for action, l := range r.Limits {
		x.Limits[action] = settingRate{Max: l.Max, WindowSeconds: int64(l.Window / time.Second)}
	}
	raw, err := json.Marshal(x)
	return string(raw), err
}

// Apps implements settings.Store.
func (s Settings) Apps(ctx context.Context) ([]settings.App, error) {
	return rows(ctx, s.Store, scanApp, "SELECT "+appColumns+" FROM apps ORDER BY app_id")
}

// one returns the only row there may be, or feed.ErrNotFound.
func one[T any](found []T, err error) (T, error) {
	if err == nil && len(found) > 0 {
		return found[0], nil
	}
	var none T
	if err == nil {
		err = feed.ErrNotFound
	}
	return none, err
}

// App implements settings.Store.
func (s Settings) App(ctx context.Context, id string) (settings.App, error) {
	return one(rows(ctx, s.Store, scanApp, "SELECT "+appColumns+" FROM apps WHERE app_id = $1", id))
}

// AddApp implements settings.Store.
func (s Settings) AddApp(ctx context.Context, a settings.App) error {
	raw, err := encodedRules(a.Rules)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, "INSERT INTO apps ("+appColumns+") VALUES ($1, $2, $3::jsonb, $4, $5, $6, $7, $8)",
		a.ID, a.Enabled, raw, a.WardKey, a.WardKeyHint, a.Revision, a.CreateTime, a.UpdateTime)
	return err
}

// SaveApp implements settings.Store.
func (s Settings) SaveApp(ctx context.Context, a settings.App) error {
	raw, err := encodedRules(a.Rules)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, "UPDATE apps SET enabled = $2, settings = $3::jsonb, ward_key = $4, ward_key_hint = $5, revision = $6, updated_at = $7 WHERE app_id = $1",
		a.ID, a.Enabled, raw, a.WardKey, a.WardKeyHint, a.Revision, a.UpdateTime)
	return err
}

// Hold implements settings.Store.
func (s Settings) Hold(ctx context.Context, id string) (settings.App, error) {
	return one(rows(ctx, s.Store, scanApp, "SELECT "+appColumns+" FROM apps WHERE app_id = $1 FOR UPDATE", id))
}

// DeleteApp implements settings.Store. Its keys, webhook and filter go with it.
func (s Settings) DeleteApp(ctx context.Context, id string) error {
	if _, err := s.exec(ctx, "DELETE FROM daily_counts WHERE app_id = $1", id); err != nil {
		return err
	}
	_, err := s.exec(ctx, "DELETE FROM apps WHERE app_id = $1", id)
	return err
}

// AppUsed implements settings.Store. Comments and reactions are on posts, and
// members in audiences.
func (s Settings) AppUsed(ctx context.Context, id string) (bool, error) {
	return value[bool](ctx, s.Store, `SELECT EXISTS (SELECT 1 FROM posts WHERE app_id = $1) OR EXISTS (SELECT 1 FROM audiences WHERE app_id = $1)
		OR EXISTS (SELECT 1 FROM people WHERE app_id = $1) OR EXISTS (SELECT 1 FROM subscriptions WHERE app_id = $1)
		OR EXISTS (SELECT 1 FROM hidden_pairs WHERE app_id = $1) OR EXISTS (SELECT 1 FROM report_cases WHERE app_id = $1)
		OR EXISTS (SELECT 1 FROM takedowns WHERE app_id = $1)`, id)
}

// ofApps are the tables of what users and backends made, whose rows an app does
// not take along when it is deleted. What has a row in another table for its
// sake goes before that.
var ofApps = []string{
	"listings", "reactions", "reaction_counts", "comments", "posts", "memberships", "audience_parts", "audiences",
	"hidden_pairs", "subscriptions", "people", "reports", "report_cases", "takedowns", "daily_counts",
}

// EmptyApp implements settings.Store.
func (s Settings) EmptyApp(ctx context.Context, id string, limit int) (int, error) {
	for _, table := range ofApps {
		//nolint:gosec // table is one of the constants above
		n, err := s.exec(ctx, "DELETE FROM "+table+" WHERE ctid = ANY (ARRAY(SELECT ctid FROM "+table+" WHERE app_id = $1 LIMIT $2))", id, limit)
		if err != nil || n > 0 {
			return int(n), err
		}
	}
	return 0, nil
}

const keyColumns = "id, app_id, name, digest, hint, created_at, created_by"

func scanKey(r *sql.Rows) (settings.Key, error) {
	var k settings.Key
	err := r.Scan(&k.ID, &k.App, &k.Name, &k.Digest, &k.Hint, &k.CreateTime, &k.CreatedBy)
	k.CreateTime = k.CreateTime.UTC()
	return k, err
}

// Keys implements settings.Store.
func (s Settings) Keys(ctx context.Context, app string) ([]settings.Key, error) {
	return rows(ctx, s.Store, scanKey, "SELECT "+keyColumns+" FROM app_keys WHERE app_id = $1 ORDER BY created_at, id", app)
}

// AddKey implements settings.Store.
func (s Settings) AddKey(ctx context.Context, k settings.Key) error {
	_, err := s.exec(ctx, "INSERT INTO app_keys ("+keyColumns+") VALUES ($1, $2, $3, $4, $5, $6, $7)", k.ID, k.App, k.Name, k.Digest, k.Hint, k.CreateTime, k.CreatedBy)
	return err
}

// DeleteKey implements settings.Store.
func (s Settings) DeleteKey(ctx context.Context, app, id string) (settings.Key, error) {
	return one(rows(ctx, s.Store, scanKey, "DELETE FROM app_keys WHERE app_id = $1 AND id = $2 RETURNING "+keyColumns, app, id))
}

const webhookColumns = "app_id, enabled, settings, secrets, hints, revision, updated_at"

// scanWebhook reads a webhook, with a Problem when it cannot be used.
func scanWebhook(r *sql.Rows) (settings.Webhook, error) {
	var w settings.Webhook
	var plain, hints []byte
	if err := r.Scan(&w.App, &w.Enabled, &plain, &w.Sealed, &hints, &w.Revision, &w.UpdateTime); err != nil {
		return w, err
	}
	w.UpdateTime = w.UpdateTime.UTC()
	if err := errors.Join(json.Unmarshal(plain, &w.Plain), json.Unmarshal(hints, &w.Hints)); err != nil {
		w.Problem = fmt.Errorf("%w: %w", settings.ErrUnreadable, err)
	}
	return w, nil
}

// Webhook implements settings.Store.
func (s Settings) Webhook(ctx context.Context, app string) (settings.Webhook, error) {
	return one(rows(ctx, s.Store, scanWebhook, "SELECT "+webhookColumns+" FROM app_webhooks WHERE app_id = $1", app))
}

// PutWebhook implements settings.Store.
func (s Settings) PutWebhook(ctx context.Context, w settings.Webhook) error {
	plain, err := encoded("{}", w.Plain, len(w.Plain))
	if err != nil {
		return err
	}
	hints, err := encoded("{}", w.Hints, len(w.Hints))
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, "INSERT INTO app_webhooks ("+webhookColumns+`) VALUES ($1, $2, $3::jsonb, $4, $5::jsonb, $6, $7)
		ON CONFLICT (app_id) DO UPDATE SET enabled = excluded.enabled, settings = excluded.settings, secrets = excluded.secrets, hints = excluded.hints,
			revision = excluded.revision, updated_at = excluded.updated_at`, w.App, w.Enabled, plain, w.Sealed, hints, w.Revision, w.UpdateTime)
	return err
}

// DeleteWebhook implements settings.Store.
func (s Settings) DeleteWebhook(ctx context.Context, app string) error {
	_, err := s.exec(ctx, "DELETE FROM app_webhooks WHERE app_id = $1", app)
	return err
}

// wordsDigest tells one list of words from another.
const wordsDigest = "encode(sha256(convert_to(words, 'UTF8')), 'hex')"

func scanFilter(r *sql.Rows) (settings.Filter, error) {
	var f settings.Filter
	err := r.Scan(&f.App, &f.Mode, &f.Words, &f.Digest, &f.Revision, &f.UpdateTime)
	f.UpdateTime = f.UpdateTime.UTC()
	return f, err
}

// Filter implements settings.Store.
func (s Settings) Filter(ctx context.Context, app string) (settings.Filter, error) {
	return one(rows(ctx, s.Store, scanFilter, "SELECT app_id, mode, words, "+wordsDigest+", revision, updated_at FROM app_filters WHERE app_id = $1", app))
}

// PutFilter implements settings.Store.
func (s Settings) PutFilter(ctx context.Context, f settings.Filter) error {
	_, err := s.exec(ctx, `INSERT INTO app_filters (app_id, mode, words, revision, updated_at) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (app_id) DO UPDATE SET mode = excluded.mode, words = excluded.words, revision = excluded.revision, updated_at = excluded.updated_at`,
		f.App, string(f.Mode), f.Words, f.Revision, f.UpdateTime)
	return err
}

// Reseal seals every secret again that was not sealed with the current key, so
// that the keys before it can go. It returns how many it sealed again, and how
// many it could not open. Those stay as they are.
func (s Settings) Reseal(ctx context.Context, keys stored.Resealer) (sealed, lost int, err error) {
	again := func(old stored.Values, binding, stmt, app string) error {
		text, stale, err := old.Reseal(keys, binding)
		switch {
		case err != nil:
			lost++     // which the caller reports; the others go on.
			return nil //nolint:nilerr // see above.
		case !stale:
			return nil
		}
		// Only over what was read: somebody may have saved another meanwhile.
		n, err := s.exec(ctx, stmt, app, old.Sealed, text)
		sealed += int(n)
		return err
	}
	list, err := s.Apps(ctx)
	if err != nil {
		return 0, 0, err
	}
	for _, a := range list {
		if err := again(stored.Values{Sealed: a.WardKey}, apps.WardKeyBinding(a.ID), "UPDATE apps SET ward_key = $3 WHERE app_id = $1 AND ward_key = $2", a.ID); err != nil {
			return sealed, lost, err
		}
	}
	hooks, err := rows(ctx, s.Store, scanWebhook, "SELECT "+webhookColumns+" FROM app_webhooks")
	if err != nil {
		return sealed, lost, err
	}
	for _, w := range hooks {
		if err := again(w.Values, w.Binding(), "UPDATE app_webhooks SET secrets = $3 WHERE app_id = $1 AND secrets = $2", w.App); err != nil {
			return sealed, lost, err
		}
	}
	return sealed, lost, nil
}

// served keeps an app from being deleted until the transaction of ctx ends, and
// fails with feed.ErrAppGone when it was. What begins to keep something of an app
// calls it: a replica that has not heard yet that an app is gone would keep what
// nobody ever deletes.
func (s *Store) served(ctx context.Context, app string) error {
	_, err := value[int](ctx, s, "SELECT 1 FROM apps WHERE app_id = $1 FOR KEY SHARE", app)
	if errors.Is(err, feed.ErrNotFound) {
		return feed.ErrAppGone
	}
	return err
}
