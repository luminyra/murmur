package murmur

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/luminyra/cask"
	"github.com/luminyra/conf"
	"github.com/luminyra/dove"
	dovenats "github.com/luminyra/dove/nats"
	"github.com/luminyra/dove/outbox"
	"github.com/luminyra/hail"
	"github.com/luminyra/ioc"
	adminv1 "github.com/luminyra/murmur/api/gen/go/murmur/admin/v1"
	murmurv1 "github.com/luminyra/murmur/api/gen/go/murmur/v1"
	"github.com/luminyra/murmur/internal/adapter/endpoints"
	"github.com/luminyra/murmur/internal/adapter/live"
	"github.com/luminyra/murmur/internal/adapter/persistence"
	"github.com/luminyra/murmur/internal/adapter/persistence/migrations"
	"github.com/luminyra/murmur/internal/application/console"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/murmur/internal/port/rpc"
	"github.com/luminyra/obs/oteldove"
	"github.com/luminyra/obs/otelhail"
	"github.com/luminyra/obs/otelresil"
	"github.com/luminyra/obs/oteltick"
	"github.com/luminyra/obs/oteltrans"
	"github.com/luminyra/obs/telemetry"
	"github.com/luminyra/resil"
	"github.com/luminyra/seal/safe"
	"github.com/luminyra/srv"
	"github.com/luminyra/tick"
	"github.com/luminyra/trans"
	"github.com/luminyra/trans/rest"
	"github.com/luminyra/trans/rpc/mw"
	"github.com/luminyra/wake"
	wardevent "github.com/luminyra/ward/event"
	wardsdk "github.com/luminyra/ward/sdk"
	"github.com/luminyra/ward/sdk/apps"
	"github.com/nats-io/nats.go/jetstream"
)

// Service is the assembled murmur process. srv runs it: the internal
// listener first, so that murmur answers /livez while it migrates; then the
// migrations, the relay and the webhook dispatcher, the cleanup, ward's
// events and the API server. The container closes the resources after Run
// returns.
type Service struct {
	lifecycle *srv.App
	webhook   *webhook
	logger    *slog.Logger
}

// Watch reloads live while the service runs and applies the webhook secrets
// of a new configuration. A change of any other setting is logged as one
// that waits for a restart; an invalid configuration is logged and not
// applied. Call Watch before Run.
func (s *Service) Watch(live *conf.Live[Config]) {
	live.OnChange(func(_, next *Config) {
		if err := s.webhook.apply(next.Ward.Webhook); err != nil {
			s.logger.Error("configuration not applied", slog.Any("error", err))
			return
		}
		s.logger.Info("configuration reloaded")
	})
	live.OnError(func(err error) {
		if errors.Is(err, conf.ErrRestart) {
			s.logger.Warn("configuration change takes effect after a restart", slog.Any("error", err))
			return
		}
		s.logger.Error("configuration not reloaded; the previous one stays", slog.Any("error", err))
	})
	s.lifecycle.Add(srv.Worker("config", live.Run))
}

// Run serves until ctx ends, then shuts down gracefully.
func (s *Service) Run(ctx context.Context) error { return s.lifecycle.Run(ctx) }

func registerService(c *ioc.Container) {
	c.Provide(func(c *ioc.Container) (*Service, error) {
		cfg, logger, db := c.Need[Config](), c.Need[*slog.Logger](), c.Need[*cask.DB]()
		life := cfg.Lifecycle
		life.Logger = logger
		announcer := c.Need[membership]().announcer
		if announcer != nil && life.WithdrawTimeout == 0 {
			// The announcer withdraws the registration before the service
			// drains, within its own timeout.
			life.WithdrawTimeout = cmp.Or(cfg.Discovery.Announce.Timeout, 5*time.Second)
		}
		lifecycle, err := srv.New(life)
		if err != nil {
			return nil, srv.UsageError(err)
		}
		lifecycle.Check("postgres", db.Ping)
		use := c.Need[*live.Settings]()
		s := &Service{lifecycle: lifecycle, webhook: &webhook{events: noted(c.Need[*wardsdk.Ended](), wardEvents(c)), logger: logger}, logger: logger}
		if err := s.webhook.apply(cfg.Ward.Webhook); err != nil {
			return nil, srv.UsageError(err)
		}
		if !cfg.Ward.Events.Enabled && !cfg.Ward.Webhook.Configured() {
			logger.Warn("murmur does not hear of users whom ward deletes: set ward.events or ward.webhook")
		}

		addrs := map[string]func() net.Addr{}
		if !cfg.Internal.Disabled {
			internal := lifecycle.InternalServer(cfg.Internal.Addr, map[string]http.Handler{
				"GET /metrics":                  c.Need[*telemetry.Instruments]().PrometheusHandler(),
				"POST " + cfg.Ward.Webhook.Path: loaded(use, s.webhook),
			})
			addrs["internal"] = internal.Addr
			lifecycle.Add(srv.Serve("internal", internal))
		}
		server, err := newServer(c, lifecycle)
		if err != nil {
			return nil, err
		}
		addrs["http"], addrs["grpc"] = server.HTTPAddr, server.GRPCAddr
		dispatcher, err := newDispatcher(c)
		if err != nil {
			return nil, err
		}
		lifecycle.Add(
			srv.Hook("migrations", func(ctx context.Context) error { return db.Migrate(ctx, migrations.FS) }, nil),
			srv.Hook("settings", func(ctx context.Context) error {
				return loadSettings(ctx, c.Need[*persistence.Store]().Settings(), c.Need[*safe.Keyring](), use, logger)
			}, nil),
			srv.Worker("settings-watch", use.Run),
			srv.Serve("webhooks", dispatcher),
			srv.Worker("jobs", newJobs(c).run),
		)
		if cfg.Events.Enabled {
			lifecycle.Add(srv.Serve("events", newRelay(c)))
		}
		if cfg.Ward.Events.Enabled {
			consumer, err := newWardConsumer(c)
			if err != nil {
				return nil, fmt.Errorf("ward.events: %w", err)
			}
			lifecycle.Add(srv.Serve("ward-events", consumer))
			ended, err := newEndedConsumer(c)
			if err != nil {
				return nil, fmt.Errorf("ward.events: %w", err)
			}
			lifecycle.Add(srv.Serve("ward-ended-events", ended))
		}
		lifecycle.Add(srv.Serve("server", server))
		if announcer != nil {
			// Last, so that the registration is withdrawn first.
			lifecycle.Add(srv.Serve("announce", announcer))
		}
		started := c.Need[Options]().Started
		lifecycle.Add(srv.Hook("started", func(context.Context) error {
			bound := map[string]net.Addr{}
			for name, addr := range addrs {
				if a := addr(); a != nil {
					bound[name] = a
					logger.Info("listening", slog.String("listener", name), slog.String("address", a.String()))
				}
			}
			logger.Info("serving", slog.Any("apps", use.On()))
			if started != nil {
				started(bound)
			}
			return nil
		}, nil))
		return s, nil
	})
}

// loaded answers 503 until murmur knows its apps: the internal listener is up
// before the database is ready, and what is of an unknown app is dropped.
func loaded(use *live.Settings, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if use.Get() == nil {
			w.Header().Set("Retry-After", "5")
			http.Error(w, "starting", http.StatusServiceUnavailable)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// newServer serves murmur's API over gRPC and HTTP/JSON.
func newServer(c *ioc.Container, lifecycle *srv.App) (*rest.Server, error) {
	cfg, logger := c.Need[Config](), c.Need[*slog.Logger]()
	auth := &rpc.Auth{Apps: c.Need[*live.Settings](), Verifier: c.Need[*apps.Verifier]()}
	id := c.Need[membership]().identity
	var operators *rpc.Operators
	var httpMiddleware []func(http.Handler) http.Handler
	crossOrigin := http.NewCrossOriginProtection()
	if k := cfg.Console; k.App != "" {
		operators = &rpc.Operators{Verifier: c.Need[consoleVerifier]().Verifier, AdminRoles: k.AdminRoles, SettingsRoles: k.SettingsRoles, ViewerRoles: k.ViewerRoles}
		if len(k.CORSOrigins) > 0 {
			httpMiddleware = append(httpMiddleware, consoleCORS(k.CORSOrigins))
		}
		for _, o := range k.CORSOrigins {
			if err := crossOrigin.AddTrustedOrigin(o); err != nil {
				return nil, srv.UsageError(fmt.Errorf("console.cors_origins: %w", err))
			}
		}
	}
	middleware := rpc.Middleware(auth, operators, logger)
	if id != nil {
		// The calling service, such as the gateway, by its certificate or
		// service token, apart from the app or user in authorization.
		middleware = append([]mw.Server{mw.Workload(id.Authenticate)}, middleware...)
		httpMiddleware = append(httpMiddleware, id.HTTP)
		lifecycle.Add(srv.Worker("identity", id.Run))
	}
	var server *rest.Server
	server = rest.NewServer(rest.ServerOptions{
		GRPCAddr: cfg.GRPC.Addr, HTTPAddr: cfg.HTTP.Addr, Logger: logger,
		GRPCTLS: id.ServerTLS(), TLSConfig: id.ServerTLS(), HTTPMiddleware: httpMiddleware,
		Middleware: middleware,
		Gateway:    rest.Options{ForwardHeaders: rpc.ForwardHeaders, CrossOrigin: crossOrigin, BodyReadTimeout: cfg.HTTP.BodyTimeout},
		WrapGateway: func(next http.Handler) http.Handler {
			return rpc.TokenFirst(auth, func(w http.ResponseWriter, r *http.Request, err error) { server.Gateway().WriteError(w, r, err) }, next)
		},
		Ready:           lifecycle.ReadyHandler(),
		Instrumentation: oteltrans.Instrumentation(c.Need[*telemetry.Instruments]()),
		TrustedProxies:  cfg.HTTP.TrustedProxies,
	})
	service := c.Need[*feeds.Service]()
	if err := murmurv1.RegisterFeedServiceTrans(server.Gateway(), &rpc.Feed{Service: service, Auth: auth}); err != nil {
		return nil, err
	}
	if operators != nil {
		admin := &rpc.Admin{Console: c.Need[*console.Service](), Service: service, Settings: c.Need[*settings.Service](), Live: c.Need[*live.Settings]()}
		if err := adminv1.RegisterAdminServiceTrans(server.Gateway(), admin); err != nil {
			return nil, err
		}
	}
	err := murmurv1.RegisterBackendServiceTrans(server.Gateway(), &rpc.Backend{Service: service, Auth: auth})
	return server, err
}

// consoleCORS lets pages of origins call AdminService, and nothing else of
// murmur's.
func consoleCORS(origins []string) func(http.Handler) http.Handler {
	cors := trans.CORS(trans.CORSConfig{
		AllowedOrigins: origins, AllowedMethods: []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete},
		AllowedHeaders: []string{"Authorization", "Content-Type"}, MaxAge: time.Hour,
	})
	return func(next http.Handler) http.Handler {
		admin := cors(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v1/admin/") {
				admin.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// newRelay publishes the committed events of the outbox to NATS JetStream,
// each with the ID the outbox stamped as its message ID, which JetStream
// deduplicates on.
func newRelay(c *ioc.Container) *outbox.Relay {
	cfg, box := c.Need[Config](), c.Need[*outbox.Outbox]()
	pub := dovenats.NewStreamPublisher(c.Need[jetstream.JetStream](), eventStream(cfg.Events))
	return box.Relay(pub, outbox.RelayConfig{
		Interval: cfg.Events.Interval, Concurrency: cfg.Events.Concurrency, Retention: cfg.Events.Retention,
		Retry:   c.Need[*otelresil.Metrics]().Retry("events", resil.Retry{Delay: 100 * time.Millisecond, MaxDelay: 30 * time.Second}),
		Claimer: box.Claimer(), Logger: c.Need[baseLogger]().Logger,
	})
}

// eventStream is the stream of the events, over every subject under the
// prefix, kept for MaxAge. It describes the one that murmur creates: an
// existing stream is left as its owner configured it.
func eventStream(cfg Events) jetstream.StreamConfig {
	return jetstream.StreamConfig{
		Name: cfg.Stream, Description: "murmur's events: posts, comments, reactions and reports",
		Subjects: []string{cfg.SubjectPrefix + ".>"}, MaxAge: cfg.MaxAge, Storage: jetstream.FileStorage, Duplicates: 2 * time.Minute,
	}
}

// newDispatcher posts the queued events to the apps' webhook endpoints.
func newDispatcher(c *ioc.Container) (*hail.Dispatcher, error) {
	cfg, ins := c.Need[Config](), c.Need[*telemetry.Instruments]()
	sender := &hail.Sender{UserAgent: "murmur", Client: c.Need[*endpoints.Endpoints]().Client()}
	return hail.NewDispatcher(c.Need[*hail.Queue](), hail.ResolverFunc(c.Need[*live.Settings]().Endpoint), hail.DispatcherConfig{
		Lifetime: cfg.Webhooks.Lifetime, Timeout: cfg.Webhooks.Timeout, Logger: c.Need[*slog.Logger](), Send: sender.Send,
		Middleware: []hail.Middleware{otelhail.Middleware(ins)}, Extract: otelhail.Extract(ins), OnOutcome: otelhail.OnOutcome(ins, nil),
	})
}

// wardEvents act on the users, machines and apps that ward deleted.
func wardEvents(c *ioc.Container) wardsdk.Events {
	service, set, batch := c.Need[*feeds.Service](), c.Need[*settings.Service](), c.Need[Config]().Cleanup.Batch
	return wardsdk.Events{
		App: c.Need[*apps.Directory]().WhenDeleted(func(ctx context.Context, app string) error { return set.AppGone(ctx, app, batch) }, c.Need[*slog.Logger]()),
		User: func(ctx context.Context, m wardevent.Message[wardevent.UserData]) error {
			if m.Type != wardevent.UserDeleted {
				return nil
			}
			return service.UserDeleted(ctx, feeds.User{App: m.Data.AppID, ID: m.Data.User.UserID})
		},
		Machine: func(ctx context.Context, m wardevent.Message[wardevent.MachineData]) error {
			if m.Type != wardevent.MachineDeleted {
				return nil
			}
			return service.UserDeleted(ctx, feeds.User{App: m.Data.AppID, ID: m.Data.Machine.MachineID})
		},
	}
}

// newWardConsumer consumes ward's events of deletions through one durable
// that all replicas share. While ward's stream is missing, murmur serves on
// without them.
func newWardConsumer(c *ioc.Container) (*dove.Consumer, error) {
	cfg := c.Need[Config]().Ward.Events
	// user.deleted, machine.deleted and app.deleted, of every app.
	sub := dovenats.Subscription{Topic: wardevent.Filter(cfg.SubjectPrefix, "", "*.deleted"), Group: cfg.Group}
	logger := c.Need[*slog.Logger]().With(slog.String("source", "ward events"), slog.String("subject", sub.Topic))
	src, err := dovenats.NewSubscriber(dovenats.Config{
		JS: c.Need[jetstream.JetStream](), Stream: cfg.Stream, Consumer: func(c *jetstream.ConsumerConfig) { c.DeliverPolicy = jetstream.DeliverAllPolicy },
	}, sub, dovenats.SubscriberOptions{Logger: logger})
	if err != nil {
		return nil, err
	}
	return wardsdk.NewConsumer(src, wardEvents(c), dove.ConsumerConfig{
		Concurrency: 4, Logger: logger, Middleware: []dove.Middleware{oteldove.Middleware(c.Need[*telemetry.Instruments]())},
		// What a large app has takes a while; what a timeout cuts short goes on
		// with the next delivery.
		HandlerTimeout: 5 * time.Minute,
		// An event is never given up while its handling fails, such as
		// through an outage of the database: what a deleted user left would
		// stay. One that is not JSON is dropped.
		MaxAttempts: math.MaxInt32, Backoff: resil.Retry{Delay: time.Second, MaxDelay: 5 * time.Minute, Jitter: 0.2},
	}), nil
}

// noted has ended told first of what comes by a webhook, which reaches one
// replica, until that one restarts.
func noted(ended *wardsdk.Ended, e wardsdk.Events) wardsdk.Events {
	note := ended.Events()
	e.User, e.Machine, e.SessionEnded = both(note.User, e.User), both(note.Machine, e.Machine), note.SessionEnded
	e.App = both(note.App, e.App)
	return e
}

func both[M any](first, second func(context.Context, M) error) func(context.Context, M) error {
	return func(ctx context.Context, m M) error {
		if err := first(ctx, m); err != nil {
			return err
		}
		return second(ctx, m)
	}
}

// newEndedConsumer returns the consumer that tells wardsdk.Ended what ward
// ended, for this replica alone: each checks the tokens that come to it. A
// replica starts without a memory, so its durable is made anew each time and
// starts as far back as a token from before may last. That of a replica that
// is gone goes after an hour.
func newEndedConsumer(c *ioc.Container) (*dove.Consumer, error) {
	cfg, js, ended := c.Need[Config]().Ward.Events, c.Need[jetstream.JetStream](), c.Need[*wardsdk.Ended]()
	durable, topic := EndedDurable(cfg.Group, replica(cfg)), wardsdk.Subjects(cfg.SubjectPrefix, "")
	logger := c.Need[*slog.Logger]().With(slog.String("source", "ward events"), slog.String("subject", topic))
	src, err := dovenats.NewSubscriber(dovenats.Config{
		JS: js, Stream: cfg.Stream,
		Consumer: func(c *jetstream.ConsumerConfig) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			// There is none, most of the time. One that stays has the
			// subscription fail, which is logged and tried again.
			_ = js.DeleteConsumer(ctx, cfg.Stream, durable)
			since := ended.Since()
			c.DeliverPolicy, c.OptStartTime, c.InactiveThreshold = jetstream.DeliverByStartTimePolicy, &since, time.Hour
		},
	}, dovenats.Subscription{Topic: topic, Group: durable, Durable: durable}, dovenats.SubscriberOptions{Logger: logger})
	if err != nil {
		return nil, err
	}
	return wardsdk.NewConsumer(src, ended.Events(), dove.ConsumerConfig{Concurrency: 4, Logger: logger, Backoff: resil.Retry{Delay: time.Second, MaxDelay: 30 * time.Second, Jitter: 0.2}}), nil
}

// EndedDurable names the durable of newEndedConsumer, for NATS permissions.
func EndedDurable(group, replica string) string {
	return group + "-ended-" + strings.Map(func(r rune) rune {
		if r <= ' ' || r > '~' || strings.ContainsRune(`.*>/\`, r) {
			return '-'
		}
		return r
	}, replica)
}

// replica names this process among murmur's replicas: POD_NAME, or the name of
// the host.
func replica(cfg WardEvents) string {
	if cfg.Replica != "" {
		return cfg.Replica
	}
	if pod := os.Getenv("POD_NAME"); pod != "" {
		return pod
	}
	host, _ := os.Hostname()
	return cmp.Or(host, "murmur")
}

// webhook serves ward's webhooks with the secrets of the latest
// configuration, and answers 404 without any.
type webhook struct {
	events  wardsdk.Events
	logger  *slog.Logger
	handler atomic.Pointer[http.Handler]
}

// apply switches to the secrets of cfg.
func (h *webhook) apply(cfg Webhook) error {
	if !cfg.Configured() {
		h.handler.Store(nil)
		return nil
	}
	next, err := wardsdk.Webhook{Events: h.events, Secrets: cfg.Secrets, AppSecrets: cfg.AppSecrets, Logger: h.logger}.Handler()
	if err != nil {
		return err
	}
	h.handler.Store(&next)
	return nil
}

func (h *webhook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	next := h.handler.Load()
	if next == nil {
		http.NotFound(w, r)
		return
	}
	(*next).ServeHTTP(w, r)
}

// jobs are what murmur does every so often, on each replica.
type jobs struct{ *tick.Scheduler }

// jobTimeout bounds a run of a job, which the next goes on from.
const jobTimeout = 5 * time.Minute

func newJobs(c *ioc.Container) jobs {
	cfg, service, ins := c.Need[Config](), c.Need[*feeds.Service](), c.Need[*telemetry.Instruments]()
	audit, counters := c.Need[*wake.Recorder](), c.Need[*resil.SQLCounterStore]()
	s := &tick.Scheduler{Observe: oteltick.Observe(ins, nil), Logger: c.Need[*slog.Logger]()}
	for _, job := range []tick.Job{
		{Name: "murmur.forget", Schedule: interval(cfg.Cleanup.Interval), Run: func(ctx context.Context) error {
			return service.Forget(ctx, cfg.Cleanup.Batch)
		}},
		{Name: "murmur.sweep", Schedule: interval(cfg.Cleanup.Interval), Run: func(ctx context.Context) error {
			return service.Sweep(ctx, cfg.Cleanup.Batch, feeds.Keep{Tombstones: cfg.Retention.Deleted, Parts: cfg.Retention.Parts, Reports: cfg.Retention.Reports})
		}},
		{Name: "murmur.records", Schedule: interval(time.Hour), Run: func(ctx context.Context) error {
			if _, err := audit.Retain(ctx, func(string) time.Duration { return cfg.Retention.Audit }); err != nil {
				return err
			}
			_, err := counters.DeleteExpired(ctx)
			return err
		}},
	} {
		job.Timeout = jobTimeout
		s.Add(oteltick.Job(ins, job))
	}
	return jobs{s}
}

// run runs the jobs until ctx ends, which cancels those at work: they go on
// at the next start.
func (j jobs) run(ctx context.Context) error {
	if err := j.Start(ctx); err != nil {
		return err
	}
	<-ctx.Done()
	return j.Close()
}

// interval runs a job every so often from the start on. Unlike tick.Every, it
// does not run at the same instant on every replica.
type interval time.Duration

// Next implements tick.Schedule.
func (d interval) Next(after time.Time) time.Time { return after.Add(time.Duration(d)) }
