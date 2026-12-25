package murmur

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/luminyra/cask"
	"github.com/luminyra/codec/toml"
	"github.com/luminyra/conf"
	"github.com/luminyra/conf/stored"
	"github.com/luminyra/errs"
	"github.com/luminyra/ioc"
	"github.com/luminyra/murmur/internal/adapter/endpoints"
	"github.com/luminyra/murmur/internal/adapter/persistence/migrations"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/obs/telemetry"
	"github.com/luminyra/sl"
	"github.com/luminyra/srv"
	"github.com/luminyra/wake"
)

// What a configuration file held before the apps moved to the database. Only
// murmur import reads it.

type legacyConfig struct {
	Apps []legacyApp `toml:"apps"`
	Ward struct {
		SecretKeys map[string]string `toml:"secret_keys"`
	} `toml:"ward"`
	Webhooks struct {
		AllowPrivateNetworks bool `toml:"allow_private_networks"`
	} `toml:"webhooks"`
}

type legacyApp struct {
	ID               string           `toml:"id"`
	Name             string           `toml:"name"`
	Keys             []string         `toml:"keys"`
	Machines         bool             `toml:"machines"`
	Subscriptions    string           `toml:"subscriptions"`
	AttachmentPrefix string           `toml:"attachment_prefix"`
	Reactions        []legacyReaction `toml:"reactions"`
	Reports          struct {
		Enabled bool     `toml:"enabled"`
		Kinds   []string `toml:"kinds"`
	} `toml:"reports"`
	Limits  map[feeds.Action]legacyRate `toml:"limits"`
	Filter  legacyFilter                `toml:"filter"`
	Webhook *legacyWebhook              `toml:"webhook"`
}

type legacyReaction struct {
	Name    string `toml:"name"`
	Private bool   `toml:"private"`
}

type legacyRate struct {
	Max    int           `toml:"max"`
	Window time.Duration `toml:"window"`
}

type legacyFilter struct {
	Mode   string        `toml:"mode"`
	Words  []string      `toml:"words"`
	Reload time.Duration `toml:"reload"`
}

type legacyWebhook struct {
	Enabled bool     `toml:"enabled"`
	URL     string   `toml:"url"`
	Secrets []string `toml:"secrets"`
	Events  []string `toml:"events"`
}

// readLegacy reads what moved out of a configuration file, whose other settings
// are none of its business.
//
// As murmur did, it replaces each ${VAR}, and has the only variable
// of what moved go before the file.
func readLegacy(path string, lookup func(string) (string, bool)) (cfg legacyConfig, err error) {
	data, err := os.ReadFile(path) //nolint:gosec // the operator names the file.
	if err != nil {
		return cfg, err
	}
	var all map[string]any
	if err := conf.Expand(toml.Unmarshal, lookup)(data, &all); err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	keep := func(from map[string]any, names ...string) map[string]any {
		out := maps.Clone(from)
		maps.DeleteFunc(out, func(name string, _ any) bool { return !slices.Contains(names, name) })
		return out
	}
	moved := keep(all, "apps", "ward", "webhooks")
	for section, name := range map[string]string{"ward": "secret_keys", "webhooks": "allow_private_networks"} {
		if table, ok := moved[section].(map[string]any); ok {
			moved[section] = keep(table, name)
		}
	}
	if data, err = toml.Marshal(moved); err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	const private = "MURMUR_WEBHOOKS_ALLOW_PRIVATE_NETWORKS"
	if v, ok := lookup(private); ok {
		if cfg.Webhooks.AllowPrivateNetworks, err = strconv.ParseBool(v); err != nil {
			return cfg, errors.New("the environment variable " + private + " must be true or false")
		}
	}
	if len(cfg.Apps) == 0 {
		return cfg, fmt.Errorf("%s has no [[apps]]: there is nothing to import", path)
	}
	return cfg, nil
}

// movedApp is an app as it goes into the database.
type movedApp struct {
	settings.App
	name, wardKey  string
	keys           []string
	hook           bool // whether it has a webhook, turned on or not.
	hookOn         bool
	plain, secrets map[string]string
	filter         *settings.Filter
	notes          []string
}

// move turns the old configuration into what the database holds. dir is where
// the paths of its word lists start from. Every problem is reported, without a
// secret.
func (c legacyConfig) move(known *endpoints.Endpoints, dir string) ([]movedApp, error) {
	var problems []error
	seen, used := map[string]bool{}, map[string]bool{}
	var out []movedApp
	for i, a := range c.Apps {
		problem := func(field string, err error) {
			if err != nil {
				problems = append(problems, fmt.Errorf("apps[%d].%s: %s", i, field, public(err)))
			}
		}
		if seen[a.ID] {
			problem("id", errors.New("is listed twice"))
		}
		seen[a.ID] = true
		problem("id", settings.CreateApp{App: a.ID}.Validate())
		x := movedApp{ID: a.ID, Enabled: true, name: a.Name, wardKey: c.Ward.SecretKeys[a.ID],
			Machines: a.Machines, UserSubscriptions: a.Subscriptions == "users", AttachmentPrefix: a.AttachmentPrefix,
			Reports: a.Reports.Enabled, ReportKinds: a.Reports.Kinds, Limits: map[feeds.Action]settings.Rate{}}
		if a.Subscriptions != "" && a.Subscriptions != "users" && a.Subscriptions != "backend" {
			problem("subscriptions", errors.New("must be backend or users"))
		}
		for _, r := range a.Reactions {
			x.Reactions = append(x.Reactions, feeds.Reaction(r))
		}
		for action, r := range a.Limits {
			if !slices.Contains(settings.Actions, action) {
				problem("limits."+string(action), errors.New("is no limit of murmur"))
			}
			x.Limits[action] = settings.Rate(r)
		}
		problem("rules", x.Validate())
		problem("ward key", settings.SetWardKey{App: a.ID, Key: x.wardKey}.Validate())
		for j, k := range a.Keys {
			field := at("keys", j)
			if !strings.HasPrefix(k, settings.KeyPrefix) || len(k) < len(settings.KeyPrefix)+32 {
				problem(field, fmt.Errorf("must start with %s and be at least %d characters long", settings.KeyPrefix, len(settings.KeyPrefix)+32))
			}
			if used[k] {
				problem(field, errors.New("is used twice"))
			}
			used[k] = true
		}
		x.keys = a.Keys
		if len(a.Keys) > settings.MaxKeys {
			problem("keys", fmt.Errorf("must be at most %d", settings.MaxKeys))
		}
		problem("webhook", x.webhook(a.Webhook, known))
		problem("filter", x.words(a.Filter, dir))
		out = append(out, x)
	}
	for app := range c.Ward.SecretKeys {
		if !seen[app] {
			problems = append(problems, fmt.Errorf("ward.secret_keys.%s: is of no app of apps", app))
		}
	}
	return out, errors.Join(problems...)
}

func (x *movedApp) webhook(w *legacyWebhook, known *endpoints.Endpoints) error {
	if w == nil || w.URL == "" && len(w.Secrets) == 0 && !w.Enabled {
		return nil
	}
	if len(w.Secrets) > 2 {
		return errors.New("has more than two secrets, the current one and the one before; remove those no longer used")
	}
	hook := endpoints.Webhook{URL: w.URL, Events: w.Events}
	for i, s := range w.Secrets {
		if i == 0 {
			hook.Secret = s
		} else {
			hook.PreviousSecret = s
		}
	}
	plain, secrets := stored.Flatten(hook)
	values := maps.Clone(plain)
	maps.Copy(values, secrets)
	if err := known.Check(values); err != nil {
		if w.Enabled {
			return err
		}
		x.notes = append(x.notes, "the webhook was not enabled and is not valid, so it is left out: "+public(err))
		return nil
	}
	x.hook, x.hookOn, x.plain, x.secrets = true, w.Enabled, plain, secrets
	return nil
}

// words reads the word lists into one.
func (x *movedApp) words(f legacyFilter, dir string) error {
	mode := settings.Mode(cmp.Or(f.Mode, string(settings.Off)))
	if mode == settings.Off && len(f.Words) == 0 {
		return nil
	}
	var all strings.Builder
	for _, pattern := range f.Words {
		if !filepath.IsAbs(pattern) {
			pattern = filepath.Join(dir, pattern)
		}
		names, err := filepath.Glob(pattern)
		if err != nil || len(names) == 0 {
			return fmt.Errorf("%s names no file here; run this where the word lists are", pattern)
		}
		for _, name := range names {
			raw, err := os.ReadFile(name) //nolint:gosec // the operator names the file.
			if err != nil {
				return err
			}
			// A section starts anew, so that one of the file before does not go on.
			category := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
			if category == "allow" {
				category = "words" // else its words would be let through.
			}
			_, _ = fmt.Fprintf(&all, "[%s]\n%s\n", category, strings.TrimPrefix(string(raw), "\uFEFF"))
		}
	}
	c := settings.SaveFilter{App: x.ID, Mode: mode, Words: all.String()}
	if err := c.Validate(); err != nil {
		return err
	}
	x.filter = &settings.Filter{App: x.ID, Mode: mode, Words: c.Words}
	return nil
}

// public returns the message of err for people.
func public(err error) string {
	if message, ok := errs.Public.Outer(err); ok {
		return message
	}
	return err.Error()
}

// describe says what is moved, without a secret.
func (x movedApp) describe(out io.Writer) {
	_, _ = fmt.Fprintf(out, "app %s\n", x.ID)
	if x.name != "" && x.name != x.ID {
		_, _ = fmt.Fprintf(out, "  name       %q is left out: murmur shows what ward calls the app\n", x.name)
	}
	var reactions []string
	for _, r := range x.Reactions {
		reactions = append(reactions, r.Name+map[bool]string{true: " (private)"}[r.Private])
	}
	hook, words := "none", "none"
	if x.hook {
		hook = map[bool]string{true: "on", false: "off"}[x.hookOn]
	}
	if x.filter != nil {
		words = fmt.Sprintf("%s, %d bytes", x.filter.Mode, len(x.filter.Words))
	}
	for _, line := range [][2]string{
		{"keys", fmt.Sprint(len(x.keys))}, {"ward key", map[bool]string{true: "yes", false: "none"}[x.wardKey != ""]},
		{"reactions", cmp.Or(strings.Join(reactions, ", "), "none")}, {"reports", map[bool]string{true: "on", false: "off"}[x.Reports]},
		{"webhook", hook}, {"word list", words},
	} {
		_, _ = fmt.Fprintf(out, "  %-10s %s\n", line[0], line[1])
	}
	for _, n := range x.notes {
		_, _ = fmt.Fprintf(out, "  note       %s\n", n)
	}
}

// store writes x in the transaction of ctx, which made the revision.
func (x movedApp) store(ctx context.Context, s *settings.Service, revision int64) error {
	a := x.App
	a.Revision = revision
	if err := a.SealWardKey(s.Secrets, x.wardKey); err != nil {
		return err
	}
	if _, err := s.AddApp(ctx, a); err != nil {
		return err
	}
	for i, k := range x.keys {
		if _, err := s.AddKey(ctx, a.ID, at("keys", i), k); err != nil {
			return err
		}
	}
	if x.hook {
		fields := slices.Sorted(maps.Keys(x.plain))
		fields = append(fields, slices.Sorted(maps.Keys(x.secrets))...)
		if _, err := s.PutWebhook(ctx, settings.Webhook{App: a.ID, Enabled: x.hookOn, Revision: revision}, x.plain, x.secrets, fields); err != nil {
			return err
		}
	}
	if x.filter != nil {
		f := *x.filter
		f.Revision = revision
		if _, err := s.PutFilter(ctx, f, []string{"mode", "words"}); err != nil {
			return err
		}
	}
	return nil
}

const importUsage = "usage: murmur import OLD.toml [-yes] [-config murmur.toml]"

// Import moves the apps of an old configuration file into the database that the
// new one names, once. Without -yes it says what it would move and writes
// nothing. args are what follows "murmur import".
func Import(ctx context.Context, args []string, o Options, stdout io.Writer) (err error) {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return srv.UsageError(errors.New(importUsage))
	}
	path, rest := args[0], args[1:]
	yes := func(arg string) bool { return arg == "-yes" || arg == "--yes" }
	write := slices.ContainsFunc(rest, yes)
	rest = slices.DeleteFunc(slices.Clone(rest), yes)
	lookup := o.Lookup
	if lookup == nil {
		lookup = os.LookupEnv
	}
	old, err := readLegacy(path, lookup)
	if err != nil {
		return srv.UsageError(fmt.Errorf("murmur import: %w", err))
	}
	out := o.Log
	if out == nil {
		out = os.Stderr
	}
	watched, err := WatchConfig(rest, o.Lookup, out)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return fmt.Errorf("murmur import: the new configuration, without [[apps]], ward.secret_keys and webhooks.allow_private_networks and with [secrets]: %w", err)
	}
	// A command is over before a collector would see it, and must not fail
	// because there is none.
	watched.Get().Telemetry = telemetry.Config{}
	cfg := *watched.Get()
	cfg.Log.Level = slog.LevelWarn
	logger := sl.New(out, cfg.Log, telemetry.LogMiddleware())
	slog.SetDefault(logger)
	c := ioc.New()
	Register(c, watched, o, logger)
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		err = errors.Join(err, c.Close(ctx))
	}()
	known, err := c.Resolve[*endpoints.Endpoints]()
	if err != nil {
		return err
	}
	all, err := old.move(known, ".")
	if err != nil {
		return srv.UsageError(fmt.Errorf("murmur import: %w", err))
	}
	for _, x := range all {
		x.describe(stdout)
	}
	if old.Webhooks.AllowPrivateNetworks {
		_, _ = fmt.Fprintln(stdout, "note: webhooks.allow_private_networks is gone; list the networks that webhooks may be in in webhooks.allow_networks")
	}
	service, err := c.Resolve[*settings.Service]()
	if err != nil {
		return err
	}
	db, err := c.Resolve[*cask.DB]()
	if err != nil {
		return err
	}
	absent := func(ctx context.Context) error {
		have, err := service.Store.Apps(ctx)
		if err != nil {
			return fmt.Errorf("read the apps in the database: %w", err)
		}
		if len(have) > 0 {
			return srv.UsageError(errors.New("the database has apps already; an import is done once, and changes are made through the operators' API"))
		}
		return nil
	}
	if !write {
		if fresh, err := empty(ctx, db); err != nil || fresh {
			if err != nil {
				return fmt.Errorf("murmur import: %w", err)
			}
		} else if err := absent(ctx); err != nil {
			return fmt.Errorf("murmur import: %w", err)
		}
		_, _ = fmt.Fprintln(stdout, "nothing was written; run this again with -yes to import")
		return nil
	}
	if err := db.Migrate(ctx, migrations.FS); err != nil {
		return err
	}
	ctx = wake.WithOrigin(ctx, wake.Origin{Actor: wake.SystemActor("import")})
	if err := db.Tx(ctx, func(ctx context.Context) error {
		revision, err := service.Store.Touch(ctx)
		if err != nil {
			return err
		}
		if err := absent(ctx); err != nil {
			return err
		}
		for _, x := range all {
			if err := x.store(ctx, service, revision); err != nil {
				return fmt.Errorf("app %s: %s", x.ID, public(err))
			}
		}
		return nil
	}); err != nil {
		return fmt.Errorf("murmur import: nothing was written: %w", err)
	}
	_, _ = fmt.Fprintf(stdout, "imported %d apps\n", len(all))
	return nil
}

// empty reports whether murmur never ran on the database.
func empty(ctx context.Context, db *cask.DB) (bool, error) {
	return db.Get[bool](ctx, "SELECT to_regclass('settings_revision') IS NULL")
}
