// Package live keeps the settings of every app in memory, ready to work with.
// What serves reads nothing else: not the database, and not what an operator is
// changing.
//
// Each replica asks once a second whether the settings have changed, and then
// reads them all. When it cannot, it goes on with those that it has. An app, a
// webhook or a word list that cannot be used goes on as it was before, while the
// others move on.
package live

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"slices"

	"github.com/luminyra/conf/stored"
	"github.com/luminyra/hail"
	"github.com/luminyra/murmur/internal/adapter/filter"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/murmur/internal/domain/feed"
)

// Source is where the settings are, as settings.Store.
type Source interface {
	Revision(ctx context.Context) (int64, error)
	Everything(ctx context.Context, known map[string]string) (settings.Everything, error)
}

// Config is what a Settings needs.
type Config struct {
	Source  Source
	Secrets stored.Sealer
	// Open returns the endpoint that the settings of a webhook describe.
	Open func(values map[string]string) (hail.Endpoint, error)
	// Limiter returns what holds an app's users to a rate.
	Limiter func(app string, action feeds.Action, r settings.Rate) (feeds.Limiter, error)
	// ConsoleApp is the app that operators sign in to, which is never served.
	ConsoleApp string
	Logger     *slog.Logger
}

// Settings are the settings in use. Its methods are safe for concurrent use.
type Settings struct {
	Config
	*stored.Follower[snapshot]
}

var _ feeds.Apps = (*Settings)(nil)

// snapshot is the settings as of a revision. It does not change.
type snapshot struct {
	apps map[string]*app
	on   []string // the IDs of those that are turned on.
	keys map[string]string
}

type app struct {
	settings.App
	// known says that the Rules can be used: they are as stored, or with a
	// Problem those from before.
	known  bool
	use    feeds.App
	limits map[feeds.Action]limit
	hook   *hook
	words  *words
}

type limit struct {
	settings.Rate
	feeds.Limiter
}

// hook is a webhook that is turned on.
type hook struct {
	settings.Webhook // the one that endpoint is of.

	endpoint hail.Endpoint
	usable   bool
	// problem is why the stored one is not in use.
	problem error
}

type words struct {
	settings.Filter
	filter  feeds.Filter
	problem error
}

// New returns settings without an app. Call Refresh before anything is served,
// and Run while murmur serves.
func New(cfg Config) *Settings {
	cfg.Logger = cmp.Or(cfg.Logger, slog.Default())
	s := &Settings{Config: cfg}
	s.Follower = &stored.Follower[snapshot]{Revision: cfg.Source.Revision, Logger: cfg.Logger, Load: s.load}
	return s
}

// now returns the settings in use, those of no app before they were loaded.
func (s *Settings) now() *snapshot {
	if now := s.Get(); now != nil {
		return now
	}
	return &snapshot{}
}

func (s *Settings) load(ctx context.Context, old *snapshot) (*snapshot, error) {
	if old == nil {
		old = &snapshot{}
	}
	known := map[string]string{}
	for id, a := range old.apps {
		if a.words != nil && a.words.problem == nil {
			known[id] = a.words.Digest
		}
	}
	all, err := s.Source.Everything(ctx, known)
	if err != nil {
		return nil, err
	}
	next := &snapshot{apps: map[string]*app{}, keys: map[string]string{}}
	for _, stored := range all.Apps {
		if stored.ID == s.ConsoleApp {
			s.Config.Logger.ErrorContext(ctx, "an app is not served: operators sign in to it, and its backend could make its users operators", slog.String("app", stored.ID))
			continue
		}
		next.apps[stored.ID] = s.app(ctx, stored, old.apps[stored.ID])
		if stored.Enabled {
			next.on = append(next.on, stored.ID)
		}
	}
	for _, k := range all.Keys {
		if next.apps[k.App] != nil {
			next.keys[k.Digest] = k.App
		}
	}
	for _, w := range all.Webhooks {
		if a := next.apps[w.App]; a != nil && a.Enabled && w.Enabled {
			var before *hook
			if o := old.apps[w.App]; o != nil {
				before = o.hook
			}
			a.hook = s.open(ctx, w, before)
		}
	}
	for _, f := range all.Filters {
		if a := next.apps[f.App]; a != nil {
			var before *words
			if o := old.apps[f.App]; o != nil {
				before = o.words
			}
			a.words = s.compile(ctx, f, before)
			a.use.Filter = a.words.filter
		}
	}
	s.Config.Logger.InfoContext(ctx, "settings in use", slog.Any("apps", next.on))
	return next, nil
}

// app returns an app to work with. One whose rules cannot be used goes on with
// those of before. Without any, it is not served until it is repaired: who may
// subscribe is not known, nor which reactions are private.
func (s *Settings) app(ctx context.Context, stored settings.App, before *app) *app {
	a := &app{App: stored, known: stored.Problem == nil, limits: map[feeds.Action]limit{}}
	log := s.Config.Logger.With(slog.String("app", a.ID))
	if a.Problem != nil {
		if before == nil || !before.known {
			log.ErrorContext(ctx, "the settings of an app cannot be used; it is not served", slog.Any("error", a.Problem))
			return a
		}
		a.known, a.Rules = true, before.Rules
		log.ErrorContext(ctx, "the settings of an app cannot be used; those from before stay in use", slog.Any("error", a.Problem))
	}
	a.use = feeds.App{Reactions: a.Reactions, UserSubscriptions: a.UserSubscriptions, AttachmentPrefix: a.AttachmentPrefix, Bounds: a.Bounds, Limits: map[feeds.Action]feeds.Limiter{}}
	if a.Reports {
		a.use.ReportKinds = a.ReportKinds
	}
	for action, r := range a.Limits {
		if r.Max == 0 {
			continue
		}
		var l limit
		if before != nil {
			l = before.limits[action]
		}
		if l.Rate != r || l.Limiter == nil {
			limiter, err := s.Limiter(a.ID, action, r)
			if err != nil {
				// The rules were checked, so this is a mistake in the program.
				log.ErrorContext(ctx, "a limit cannot be used, and is not kept to", slog.String("limit", string(action)), slog.Any("error", err))
				continue
			}
			l = limit{r, limiter}
		}
		a.limits[action], a.use.Limits[action] = l, l.Limiter
	}
	return a
}

// open opens a webhook, or returns before if it is of the same settings, or if
// these cannot be used.
func (s *Settings) open(ctx context.Context, w settings.Webhook, before *hook) *hook {
	if before != nil && before.problem == nil && w.Problem == nil && before.Revision == w.Revision && before.Sealed == w.Sealed && maps.Equal(before.Plain, w.Plain) {
		return before
	}
	err := w.Problem
	var endpoint hail.Endpoint
	if err == nil {
		var values map[string]string
		if values, err = w.Open(s.Secrets, w.Binding()); err == nil {
			endpoint, err = s.Open(values)
		}
	}
	if err == nil {
		return &hook{Webhook: w, endpoint: endpoint, usable: true}
	}
	log := s.Config.Logger.With(slog.String("app", w.App), slog.Any("error", err))
	if before != nil && before.usable {
		log.ErrorContext(ctx, "the settings of a webhook cannot be used; those from before stay in use")
		kept := *before
		kept.problem = err
		return &kept
	}
	log.ErrorContext(ctx, "the settings of a webhook cannot be used; its events wait")
	return &hook{Webhook: w, problem: err}
}

// compile makes the filter of a word list, or goes on with before when this one
// cannot be used. Without one, no text passes unchecked.
func (s *Settings) compile(ctx context.Context, f settings.Filter, before *words) *words {
	var of filter.Filter
	have := false
	if before != nil {
		of, have = before.filter.(filter.Filter)
	}
	next, err := filter.Filter{Mode: f.Mode, Words: of.Words}, f.Mode.Validate()
	if err == nil && (!have || before.Digest != f.Digest) {
		next.Words, err = settings.Compile(f.Words)
	}
	if err == nil {
		return &words{Filter: f, filter: next}
	}
	log := s.Config.Logger.With(slog.String("app", f.App), slog.Any("error", err))
	if have {
		log.ErrorContext(ctx, "the word list of an app cannot be used; the one from before stays in use")
		return &words{Filter: before.Filter, filter: of, problem: err}
	}
	log.ErrorContext(ctx, "the word list of an app cannot be used; its texts are refused")
	return &words{Filter: f, filter: filter.Unusable{}, problem: err}
}

// App implements feeds.Apps.
func (s *Settings) App(id string) feeds.App {
	if a := s.now().apps[id]; a != nil {
		return a.use
	}
	return feeds.App{}
}

// Has implements feeds.Apps.
func (s *Settings) Has(id string) bool { return s.now().apps[id] != nil }

// Serve returns nil when murmur serves an app now, feed.ErrAppUnusable when it
// cannot, and feed.ErrNotFound when it does not. machines says whether ward's
// machines may use its feed.
func (s *Settings) Serve(id string) (machines bool, err error) {
	a := s.now().apps[id]
	switch {
	case a == nil || !a.Enabled:
		return false, feed.ErrNotFound
	case !a.known:
		return false, feed.ErrAppUnusable
	}
	return a.Machines, nil
}

// Key returns the app whose key has the digest.
func (s *Settings) Key(digest string) (app string, ok bool) {
	app, ok = s.now().keys[digest]
	return app, ok
}

// On lists the apps that are turned on.
func (s *Settings) On() []string { return slices.Clone(s.now().on) }

// InUse returns an app with the rules that are in use, which are those from
// before while the stored ones cannot be used. It is false when there are none.
func (s *Settings) InUse(id string) (settings.App, bool) {
	a := s.now().apps[id]
	if a == nil || !a.known {
		return settings.App{}, false
	}
	return a.App, true
}

// WebhookProblem says why the stored webhook of an app is not in use, and
// FilterProblem why its word list is not. They are nil for one in order.
func (s *Settings) WebhookProblem(id string) error {
	if a := s.now().apps[id]; a != nil && a.hook != nil {
		return a.hook.problem
	}
	return nil
}

// FilterProblem is described at WebhookProblem.
func (s *Settings) FilterProblem(id string) error {
	if a := s.now().apps[id]; a != nil && a.words != nil {
		return a.words.problem
	}
	return nil
}

// Endpoint returns where the events of an app go. It is hail.ErrNoEndpoint for
// one that has no webhook, whose events are dropped, and another error while
// there is one that cannot be used, for which they wait.
func (s *Settings) Endpoint(_ context.Context, id string) (hail.Endpoint, error) {
	a := s.now().apps[id]
	switch {
	case a == nil || a.hook == nil:
		return hail.Endpoint{}, hail.ErrNoEndpoint
	case !a.hook.usable:
		return hail.Endpoint{}, a.hook.problem
	}
	return a.hook.endpoint, nil
}

// Accepts reports whether the webhook of an app takes events of type t, all of
// them while it cannot be used: which it takes is seen once it can.
func (s *Settings) Accepts(id, t string) bool {
	a := s.now().apps[id]
	return a != nil && a.hook != nil && (!a.hook.usable || a.hook.endpoint.Accepts(t))
}
