package murmur

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/luminyra/cask"
	"github.com/luminyra/cask/postgres"
	"github.com/luminyra/disc"
	discovery "github.com/luminyra/disc/consul"
	dovenats "github.com/luminyra/dove/nats"
	"github.com/luminyra/dove/outbox"
	"github.com/luminyra/hail"
	"github.com/luminyra/ioc"
	"github.com/luminyra/murmur/event"
	"github.com/luminyra/murmur/internal/adapter/live"
	"github.com/luminyra/murmur/internal/adapter/meter"
	"github.com/luminyra/murmur/internal/adapter/outbound"
	"github.com/luminyra/murmur/internal/adapter/persistence"
	"github.com/luminyra/murmur/internal/application/console"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/obs/otelcask"
	"github.com/luminyra/obs/oteldove"
	"github.com/luminyra/obs/otelhail"
	"github.com/luminyra/obs/otelresil"
	"github.com/luminyra/obs/telemetry"
	"github.com/luminyra/resil"
	"github.com/luminyra/seal/workload"
	"github.com/luminyra/srv"
	"github.com/luminyra/wake"
	wardsdk "github.com/luminyra/ward/sdk/go"
	"github.com/luminyra/ward/sdk/go/apps"
	"github.com/luminyra/writ"
	"github.com/luminyra/writ/otelwrit"
	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/metric"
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
	c.Provide(func(c *ioc.Container) (*persistence.Store, error) { return persistence.New(c.Need[*cask.DB]()), nil })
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
	// What ward ended lately, which a token of before does not tell.
	c.Provide(func(c *ioc.Container) (*wardsdk.Ended, error) {
		return &wardsdk.Ended{TTL: c.Need[Config]().Ward.TokenTTL + time.Minute}, nil
	})
	c.Provide(func(c *ioc.Container) (*apps.Verifier, error) {
		cfg := verifierConfig(c)
		cfg.GatewaySecrets = c.Need[Config]().Auth.GatewaySecrets
		// What is wrong with it shows at the start, not at the first app.
		cfg.Apps = []string{"-"}
		if _, err := wardsdk.NewVerifier(cfg); err != nil {
			return nil, srv.UsageError(fmt.Errorf("auth: %w", err))
		}
		return &apps.Verifier{Apps: c.Need[*live.Settings]().On, Config: cfg, Ended: c.Need[*wardsdk.Ended]()}, nil
	})
	c.Provide(func(c *ioc.Container) (consoleVerifier, error) {
		// Without gateway secrets: a gateway's signed headers make no operator.
		cfg := verifierConfig(c)
		cfg.Apps = []string{c.Need[Config]().Console.App}
		v, err := wardsdk.NewVerifier(cfg)
		if err != nil {
			return consoleVerifier{}, srv.UsageError(fmt.Errorf("auth: %w", err))
		}
		return consoleVerifier{v}, nil
	})
	c.Provide(func(c *ioc.Container) (*outbound.Events, error) {
		use := c.Need[*live.Settings]()
		return &outbound.Events{
			Prefix: c.Need[Config]().Events.SubjectPrefix, Queue: c.Need[*hail.Queue](), Counter: c.Need[*meter.Metrics](),
			Accepts: func(app string, t event.Type) bool { return use.Accepts(app, string(t)) },
		}, nil
	})
	c.Provide(func(c *ioc.Container) (*feeds.Service, error) {
		cfg, db := c.Need[Config](), c.Need[*cask.DB]()
		var events *outbox.Outbox
		if cfg.Events.Enabled {
			events = c.Need[*outbox.Outbox]()
		}
		return &feeds.Service{
			Store: c.Need[*persistence.Store](), Apps: c.Need[*live.Settings](),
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
			Store: c.Need[*persistence.Store]().Console(), Apps: c.Need[*live.Settings](), ReportedOnly: cfg.Console.ReadPosts == readReported,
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

// verifierConfig is what the verifiers of ward's access tokens have alike.
func verifierConfig(c *ioc.Container) wardsdk.VerifierConfig {
	cfg := c.Need[Config]().Auth
	jwks := cfg.JWKS
	if id := c.Need[membership]().identity; id != nil {
		// ward's keys come from ward itself, over mutual TLS.
		jwks.Client = id.HTTPClient("ward")
	}
	return wardsdk.VerifierConfig{Issuer: cfg.Issuer, JWKSURL: cfg.JWKSURL, JWKS: jwks, Leeway: cfg.Leeway}
}

// limit counts what a user does across replicas, and its decisions in
// resil.calls, as otelresil names them.
type limit struct {
	shared  *resil.SharedLimiter
	policy  string
	metrics *otelresil.Metrics
}

// limits makes the limits of apps, whose counters all replicas share.
type limits struct {
	store   *resil.SQLCounterStore
	metrics *otelresil.Metrics
	timeout time.Duration
	logger  *slog.Logger
}

// limiter holds the users of an app to a rate.
func (l limits) limiter(app string, action feeds.Action, r settings.Rate) (feeds.Limiter, error) {
	policy := "murmur." + string(action)
	shared, err := resil.NewSharedLimiter(l.store, policy+"."+app, l.metrics.SharedLimiterConfig(policy, resil.SharedLimiterConfig{
		Limit: r.Max, Window: r.Window, StoreTimeout: l.timeout, OnStoreError: func(err error) {
			l.logger.Warn("rate limit counters unavailable; limiting each replica on its own", slog.Any("error", err))
		},
	}))
	if err != nil {
		return nil, fmt.Errorf("limits: %w", err)
	}
	return limit{shared, policy, l.metrics}, nil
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

// membership is murmur's place among the services: the announcer of its
// address, nil without discovery, and its identity, nil without one.
type membership struct {
	announcer *disc.Announcer
	identity  *workload.Identity
}
