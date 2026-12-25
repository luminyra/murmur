package murmur

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"github.com/luminyra/obs/oteldove"
	"go.opentelemetry.io/otel/metric"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/luminyra/cask"
	"github.com/luminyra/cask/postgres"
	"github.com/luminyra/comb"
	"github.com/luminyra/conf"
	"github.com/luminyra/disc"
	discovery "github.com/luminyra/disc/consul"
	dovenats "github.com/luminyra/dove/nats"
	"github.com/luminyra/dove/outbox"
	"github.com/luminyra/hail"
	"github.com/luminyra/ioc"
	"github.com/luminyra/murmur/event"
	"github.com/luminyra/murmur/internal/adapter/filter"
	"github.com/luminyra/murmur/internal/adapter/meter"
	"github.com/luminyra/murmur/internal/adapter/outbound"
	"github.com/luminyra/murmur/internal/adapter/persistence"
	"github.com/luminyra/murmur/internal/application/console"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/obs/otelcask"
	"github.com/luminyra/obs/otelhail"
	"github.com/luminyra/obs/otelresil"
	"github.com/luminyra/obs/telemetry"
	"github.com/luminyra/resil"
	"github.com/luminyra/seal/workload"
	"github.com/luminyra/srv"
	"github.com/luminyra/wake"
	wardsdk "github.com/luminyra/ward/sdk"
	"github.com/luminyra/writ"
	"github.com/luminyra/writ/otelwrit"
	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// natsConn is the NATS connection, which the container closes, with the
// gauge that records whether it is up.
type natsConn struct {
	*natsgo.Conn
	gauge metric.Registration
}

func (c natsConn) Close() error {
	err := c.gauge.Unregister()
	c.Conn.Close()
	return err
}

// wordLists are the word lists of the apps whose filter is on, by app ID.
type wordLists map[string]*comb.Live

func registerAdapters(c *ioc.Container) {
	c.Provide(func(c *ioc.Container) (*telemetry.Instruments, error) {
		cfg, o := c.Need[Config](), c.Need[Options]()
		tc := cfg.Telemetry
		// The internal listener serves /metrics.
		tc.Prometheus = tc.Prometheus || !cfg.Internal.Disabled
		ins, err := telemetry.Setup(context.Background(), tc, telemetry.WithService("murmur", o.Version), telemetry.WithErrorLogger(c.Need[baseLogger]().Logger))
		if err != nil {
			return nil, fmt.Errorf("telemetry: %w", err)
		}
		return ins, nil
	})
	c.Provide(func(c *ioc.Container) (*otelresil.Metrics, error) {
		return otelresil.New(c.Need[*telemetry.Instruments]()), nil
	})
	c.Provide(func(c *ioc.Container) (*meter.Metrics, error) {
		return meter.New(c.Need[*telemetry.Instruments]().MeterProvider()), nil
	})
	c.Provide(func(c *ioc.Container) (*cask.DB, error) {
		db, err := cask.Open(postgres.Driver, c.Need[Config]().Database, cask.Config{Dialect: cask.Postgres, Hook: otelcask.Hook(c.Need[*telemetry.Instruments]())})
		if err != nil {
			return nil, fmt.Errorf("database: %w", err)
		}
		return db, nil
	})
	c.Provide(func(c *ioc.Container) (*outbox.Outbox, error) {
		return outbox.New(c.Need[*cask.DB]().Pool(), outbox.Config{Table: "murmur_events", Dialect: outbox.Postgres})
	})
	c.Provide(func(c *ioc.Container) (*hail.Queue, error) {
		db := c.Need[*cask.DB]()
		return hail.NewQueue(db.Pool(), hail.QueueConfig{Table: "murmur_webhooks", TxOf: db.TxOf, Inject: otelhail.Inject(c.Need[*telemetry.Instruments]())})
	})
	c.Provide(func(c *ioc.Container) (*resil.SQLCounterStore, error) {
		return resil.NewSQLCounterStore(c.Need[*cask.DB]().Pool(), "murmur_limits")
	})
	c.Provide(func(c *ioc.Container) (*wake.Recorder, error) {
		store, err := wake.NewSQL(c.Need[*cask.DB](), wake.SQLConfig{Table: "murmur_audit"})
		if err != nil {
			return nil, fmt.Errorf("audit: %w", err)
		}
		return wake.New(store, wake.Options{})
	})
	c.Provide(func(c *ioc.Container) (natsConn, error) {
		// NATS may come later, and go: the outbox keeps murmur's events, the
		// stream keeps ward's, and all else goes on without it. So it is a
		// metric and lines in the log, not a condition of being ready, which
		// would take murmur out of discovery over it.
		nc, err := dovenats.Connect(c.Need[Config]().NATS, dovenats.ConnectOptions{Name: "murmur", Logger: c.Need[*slog.Logger](), Retry: true})
		if err != nil {
			return natsConn{}, fmt.Errorf("nats: %w", err)
		}
		gauge, err := oteldove.ObserveConnection(c.Need[*telemetry.Instruments](), "nats", nc)
		if err != nil {
			nc.Close()
			return natsConn{}, fmt.Errorf("nats: %w", err)
		}
		return natsConn{Conn: nc, gauge: gauge}, nil
	})
	c.Provide(func(c *ioc.Container) (jetstream.JetStream, error) {
		js, err := jetstream.New(c.Need[natsConn]().Conn)
		if err != nil {
			return nil, fmt.Errorf("nats: %w", err)
		}
		return js, nil
	})
	c.Provide(func(c *ioc.Container) (membership, error) {
		cfg, logger := c.Need[Config](), c.Need[*slog.Logger]()
		_, a, err := discovery.Join(cfg.Discovery, "murmur", nil, logger)
		if err != nil {
			return membership{}, srv.UsageError(fmt.Errorf("discovery: %w", err))
		}
		id, err := workload.New(cfg.Identity, "murmur", logger)
		if err != nil {
			return membership{}, srv.UsageError(fmt.Errorf("identity: %w", err))
		}
		return membership{announcer: a, identity: id}, nil
	})
	c.Provide(func(c *ioc.Container) (*wardsdk.Verifier, error) {
		cfg := c.Need[Config]()
		return newVerifier(c, cfg.AppIDs(), cfg.Auth.GatewaySecrets)
	})
	c.Provide(func(c *ioc.Container) (consoleVerifier, error) {
		v, err := newVerifier(c, []string{c.Need[Config]().Console.App}, nil)
		return consoleVerifier{v}, err
	})
	c.Provide(func(c *ioc.Container) (wordLists, error) { return loadWords(c.Need[Config](), c.Need[*slog.Logger]()) })
	c.Provide(func(c *ioc.Container) (*outbound.Events, error) {
		cfg := c.Need[Config]()
		endpoints := cfg.endpoints()
		return &outbound.Events{
			Prefix: cfg.Events.SubjectPrefix, Queue: c.Need[*hail.Queue](), Counter: c.Need[*meter.Metrics](),
			Accepts: func(app string, t event.Type) bool {
				ep, ok := endpoints[app]
				return ok && ep.Accepts(string(t))
			},
		}, nil
	})
	c.Provide(func(c *ioc.Container) (*feeds.Service, error) {
		cfg, db := c.Need[Config](), c.Need[*cask.DB]()
		var events *outbox.Outbox
		if cfg.Events.Enabled {
			events = c.Need[*outbox.Outbox]()
		}
		apps, err := rules(c)
		if err != nil {
			return nil, err
		}
		return &feeds.Service{
			Store: persistence.New(db), Apps: apps,
			MaxMembers: cfg.Audiences.MaxMembers, MaxSubscriptions: cfg.Subscriptions.MaxPerUser,
			Layers: layers(c),
			Commit: c.Need[*outbound.Events]().Commit(db, events),
			Audit:  c.Need[*wake.Recorder](),
			Meter:  c.Need[*meter.Metrics](),
		}, nil
	})
	c.Provide(func(c *ioc.Container) (*console.Service, error) {
		cfg, db := c.Need[Config](), c.Need[*cask.DB]()
		return &console.Service{
			Store: persistence.New(db).Console(), Apps: cfg.consoleApps(), ReportedOnly: cfg.Console.ReadPosts == readReported,
			Audit: c.Need[*wake.Recorder](), Layers: layers(c), Commit: writ.Transaction(db),
		}, nil
	})
}

// layers are the outermost layers of every use case.
func layers(c *ioc.Container) []writ.Layer {
	return []writ.Layer{
		otelwrit.Middleware(c.Need[*telemetry.Instruments](), otelwrit.RefusedWhen(feeds.Refused)),
		writ.Log(c.Need[*slog.Logger](), writ.RefusedWhen(feeds.Refused)),
	}
}

// consoleVerifier checks the access tokens of the console's app.
type consoleVerifier struct{ *wardsdk.Verifier }

// newVerifier checks ward's access tokens of apps and, with secrets, the
// identity headers that a gateway signed.
func newVerifier(c *ioc.Container, apps, secrets []string) (*wardsdk.Verifier, error) {
	cfg := c.Need[Config]().Auth
	jwks := cfg.JWKS
	if id := c.Need[membership]().identity; id != nil {
		// ward's keys come from ward itself, over mutual TLS.
		jwks.Client = id.HTTPClient("ward")
	}
	v, err := wardsdk.NewVerifier(wardsdk.VerifierConfig{
		Issuer: cfg.Issuer, Apps: apps, JWKSURL: cfg.JWKSURL, JWKS: jwks, Leeway: cfg.Leeway, GatewaySecrets: secrets,
	})
	if err != nil {
		return nil, srv.UsageError(fmt.Errorf("auth: %w", err))
	}
	return v, nil
}

// consoleApps returns what the console shows of each app.
func (c *Config) consoleApps() []console.App {
	out := make([]console.App, len(c.Apps))
	for i, a := range c.Apps {
		out[i] = console.App{ID: a.ID, Name: cmp.Or(a.Name, a.ID), Reports: a.Reports.Enabled, ReportKinds: a.Reports.Kinds}
		for _, r := range a.Reactions {
			if !r.Private {
				out[i].Reactions = append(out[i].Reactions, r.Name)
			}
		}
	}
	return out
}

// rules returns what the use cases know of each app.
func rules(c *ioc.Container) (map[string]feeds.App, error) {
	cfg, words := c.Need[Config](), c.Need[wordLists]()
	out := map[string]feeds.App{}
	for _, a := range cfg.Apps {
		app := feeds.App{UserSubscriptions: a.Subscriptions == "users", AttachmentPrefix: a.AttachmentPrefix, Limits: map[feeds.Action]feeds.Limiter{}}
		for _, r := range a.Reactions {
			app.Reactions = append(app.Reactions, feeds.Reaction{Name: r.Name, Private: r.Private})
		}
		if a.Reports.Enabled {
			app.ReportKinds = a.Reports.Kinds
		}
		if live := words[a.ID]; live != nil {
			app.Filter = filter.Filter{Live: live, Mode: a.Filter.Mode}
		}
		for action, r := range a.Limits.rates() {
			if r.Max == 0 {
				continue
			}
			l, err := newLimit(c, a.ID, action, r)
			if err != nil {
				return nil, err
			}
			app.Limits[action] = l
		}
		out[a.ID] = app
	}
	return out, nil
}

// limit counts what a user does across replicas, and its decisions in
// resil.calls, as otelresil names them.
type limit struct {
	shared  *resil.SharedLimiter
	policy  string
	metrics *otelresil.Metrics
}

func newLimit(c *ioc.Container, app string, action feeds.Action, r Rate) (limit, error) {
	logger, metrics := c.Need[*slog.Logger](), c.Need[*otelresil.Metrics]()
	policy := "murmur." + string(action)
	shared, err := resil.NewSharedLimiter(c.Need[*resil.SQLCounterStore](), policy+"."+app, metrics.SharedLimiterConfig(policy, resil.SharedLimiterConfig{
		Limit: r.Max, Window: r.Window, StoreTimeout: c.Need[Options]().LimitTimeout, OnStoreError: func(err error) {
			logger.Warn("rate limit counters unavailable; limiting each replica on its own", slog.Any("error", err))
		},
	}))
	if err != nil {
		return limit{}, fmt.Errorf("limits: %w", err)
	}
	return limit{shared, policy, metrics}, nil
}

// Allow implements feeds.Limiter.
func (l limit) Allow(ctx context.Context, key string) bool {
	ok := l.shared.Allow(ctx, key)
	var err error
	if !ok {
		err = resil.ErrLimited
	}
	_ = l.metrics.Count(ctx, l.policy, err)
	return ok
}

// loadWords loads the word lists of the apps whose filter is on.
func loadWords(cfg Config, logger *slog.Logger) (wordLists, error) {
	out := wordLists{}
	var failed []error
	for _, a := range cfg.Apps {
		if !a.Filter.enabled() {
			continue
		}
		live, err := watchWords(a.Filter)
		if err != nil {
			failed = append(failed, fmt.Errorf("app %s: filter: %w", a.ID, err))
			continue
		}
		live.OnError(func(err error) {
			logger.Error("word lists not reloaded; the previous ones stay", slog.String("app", a.ID), slog.Any("error", err))
		})
		out[a.ID] = live
	}
	if len(failed) > 0 {
		return nil, srv.UsageError(errors.Join(failed...))
	}
	return out, nil
}

func watchWords(f Filter) (*comb.Live, error) {
	load := func() (comb.List, error) {
		var patterns []string
		for _, w := range f.Words {
			abs, err := filepath.Abs(w)
			if err != nil {
				return comb.List{}, err
			}
			patterns = append(patterns, strings.TrimPrefix(filepath.ToSlash(abs), "/"))
		}
		return comb.Load(rootFS(), patterns...)
	}
	return comb.Watch(load, comb.Options{WholeWords: true}, comb.Trigger(conf.Every(cmp.Or(f.Reload, time.Minute))))
}

func rootFS() fs.FS { return os.DirFS("/") }

// CheckFiles loads the word lists of cfg, for murmur check.
func CheckFiles(cfg Config) error {
	_, err := loadWords(cfg, slog.New(slog.DiscardHandler))
	return err
}

// membership is murmur's place among the services: the announcer of its
// address, nil without discovery, and its identity, nil without one.
type membership struct {
	announcer *disc.Announcer
	identity  *workload.Identity
}
