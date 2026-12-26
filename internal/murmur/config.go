// Package murmur assembles and runs the murmur process: its configuration,
// its adapters and the servers, relays and workers that srv runs.
package murmur

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"syscall"
	"time"

	"github.com/luminyra/cask"
	"github.com/luminyra/codec/toml"
	"github.com/luminyra/conf"
	"github.com/luminyra/conf/consul"
	discovery "github.com/luminyra/disc/consul"
	dovenats "github.com/luminyra/dove/nats"
	"github.com/luminyra/obs/telemetry"
	"github.com/luminyra/seal"
	"github.com/luminyra/seal/safe"
	"github.com/luminyra/seal/workload"
	"github.com/luminyra/sl"
	"github.com/luminyra/srv"
)

// Config is what murmur needs to start. The apps, their keys, rules, webhooks
// and word lists are in the database, where operators change them. murmur
// reloads it while it runs, but only the webhook secrets under ward.webhook take
// effect at once; a change to any other setting, tagged reload:"restart", is
// logged and waits for the next start.
type Config struct {
	// Secrets are the keys that seal what murmur keeps of others' secrets.
	Secrets safe.Config `toml:"secrets" env:"SECRETS" reload:"restart"`
	Auth    Auth        `toml:"auth" env:"AUTH" reload:"restart"`
	Ward    Ward        `toml:"ward" env:"WARD"`
	// Console serves the API of murmur's web console to its operators.
	Console       Console         `toml:"console" env:"CONSOLE" reload:"restart"`
	Audiences     Audiences       `toml:"audiences" env:"AUDIENCES" reload:"restart"`
	Subscriptions Subscriptions   `toml:"subscriptions" env:"SUBSCRIPTIONS" reload:"restart"`
	Database      cask.PoolConfig `toml:"database" env:"DATABASE" reload:"restart"`
	// NATS carries murmur's events, with events.enabled, and ward's, with
	// ward.events.enabled.
	NATS      dovenats.Connection `toml:"nats" env:"NATS" reload:"restart"`
	Events    Events              `toml:"events" env:"EVENTS" reload:"restart"`
	Webhooks  Webhooks            `toml:"webhooks" env:"WEBHOOKS" reload:"restart"`
	Cleanup   Cleanup             `toml:"cleanup" env:"CLEANUP" reload:"restart"`
	Retention Retention           `toml:"retention" env:"RETENTION" reload:"restart"`
	HTTP      HTTP                `toml:"http" env:"HTTP" reload:"restart"`
	GRPC      GRPC                `toml:"grpc" env:"GRPC" reload:"restart"`
	Internal  Internal            `toml:"internal" env:"INTERNAL" reload:"restart"`
	Log       sl.Config           `toml:"log" env:"LOG" reload:"restart"`
	Telemetry telemetry.Config    `toml:"telemetry" env:"TELEMETRY" reload:"restart"`
	Lifecycle srv.Config          `toml:"lifecycle" env:"LIFECYCLE" reload:"restart"`
	// Discovery registers murmur's gRPC address in Consul while it is ready.
	Discovery discovery.ServiceConfig `toml:"discovery" env:"DISCOVERY" reload:"restart"`
	// Identity is murmur's identity among the platform's services: both
	// listeners serve mutual TLS with it, and murmur reads ward's keys with
	// it.
	Identity workload.Config `toml:"identity" env:"IDENTITY" reload:"restart"`
}

// Scheme starts murmur's sealed values: "muenc1:<key ID>:<base64url>", the text
// form of seal/safe under murmur's own label.
const Scheme = "muenc1"

// keyring returns the keys that seal the secrets of webhooks and the apps' ward
// keys in the database: the current one seals, and it and the previous ones
// open.
func (c *Config) keyring() (*safe.Keyring, error) {
	ring, err := c.Secrets.Keyring()
	if err != nil {
		return nil, fmt.Errorf("secrets.%w", err)
	}
	return ring.WithScheme(Scheme), nil
}

// Auth says how users are authenticated: by ward's access tokens, and by the
// Identity-* headers that quay signs.
type Auth struct {
	// Issuer is ward's issuer setting. ward's keys are read from
	// <issuer>/.well-known/jwks.json, unless JWKSURL says otherwise.
	Issuer  string          `toml:"issuer" env:"ISSUER" required:"true"`
	JWKSURL string          `toml:"jwks_url" env:"JWKS_URL"`
	JWKS    seal.JWKSConfig `toml:"jwks" env:"JWKS"`
	Leeway  time.Duration   `toml:"leeway" env:"LEEWAY" default:"30s"`
	// GatewaySecrets are the secrets with which quay signs the Identity-*
	// headers, each base64 of at least 32 bytes.
	GatewaySecrets []string `toml:"gateway_secrets" env:"GATEWAY_SECRETS" secret:"true"`
}

// Ward is how murmur hears of users and machines whom ward deleted, whose
// posts, comments, reactions, memberships and subscriptions it then deletes.
type Ward struct {
	// TokenTTL is ward's tokens.access_ttl: for so long murmur remembers what
	// ward ended, and refuses the tokens from before.
	TokenTTL time.Duration `toml:"token_ttl" env:"TOKEN_TTL" default:"15m" reload:"restart"`
	Events   WardEvents    `toml:"events" env:"EVENTS" reload:"restart"`
	Webhook  Webhook       `toml:"webhook" env:"WEBHOOK"`
}

// Console says who may use murmur's web console, which calls AdminService
// from the browser.
type Console struct {
	// App is the ward app that operators sign in to, whose access tokens
	// AdminService takes. Empty, murmur does not serve AdminService.
	App string `toml:"app" env:"APP"`
	// AdminRoles are the roles in that app that let someone read, take down
	// and settle, SettingsRoles those that let them change which apps murmur
	// serves and how, and make keys for their backends, and ViewerRoles those
	// that only let them read. Neither of the first two includes the other, and
	// what is not for everyone is for the first alone.
	AdminRoles    []string `toml:"admin_roles" env:"ADMIN_ROLES" default:"murmur.admin"`
	SettingsRoles []string `toml:"settings_roles" env:"SETTINGS_ROLES" default:"murmur.settings"`
	ViewerRoles   []string `toml:"viewer_roles" env:"VIEWER_ROLES" default:"murmur.viewer"`
	// CORSOrigins are the origins that the console is served from, such as
	// https://console.example.com. Pages of others cannot call AdminService.
	CORSOrigins []string `toml:"cors_origins" env:"CORS_ORIGINS"`
	// ReadPosts says of which posts and comments operators get the text: all,
	// or reported, those alone that a user reported.
	ReadPosts string `toml:"read_posts" env:"READ_POSTS" default:"all"`
}

// The values of Console.ReadPosts.
const (
	readAll      = "all"
	readReported = "reported"
)

// WardEvents reads ward's events over NATS JetStream.
type WardEvents struct {
	Enabled bool `toml:"enabled" env:"ENABLED"`
	// Stream is ward's stream.
	Stream string `toml:"stream" env:"STREAM" default:"WARD_EVENTS"`
	// SubjectPrefix is ward's nats.subject_prefix.
	SubjectPrefix string `toml:"subject_prefix" env:"SUBJECT_PREFIX" default:"ward.events"`
	// Group names the durable consumer that murmur's replicas share.
	Group string `toml:"group" env:"GROUP" default:"murmur"`
	// Replica names this process among murmur's replicas, each of which has a
	// consumer of its own, <group>-ended-<replica>. Empty is POD_NAME, or the
	// name of the host.
	Replica string `toml:"replica" env:"REPLICA"`
}

// Webhook receives ward's webhooks on the internal listener.
type Webhook struct {
	// Path is where ward posts.
	Path string `toml:"path" env:"PATH" default:"/hooks/ward" reload:"restart"`
	// Secrets are the whsec_ secrets of webhooks that take the events of
	// every app murmur serves. Secrets and AppSecrets reload at once.
	Secrets []string `toml:"secrets" env:"SECRETS" secret:"true"`
	// AppSecrets are the whsec_ secrets of each app's own webhooks, by app
	// ID.
	AppSecrets map[string][]string `toml:"app_secrets" secret:"true"`
}

// Configured reports whether there is a secret.
func (w Webhook) Configured() bool { return len(w.Secrets)+len(w.AppSecrets) > 0 }

// Audiences bounds the audiences.
type Audiences struct {
	// MaxMembers is the most members of one.
	MaxMembers int `toml:"max_members" env:"MAX_MEMBERS" default:"100000"`
}

// Subscriptions bounds the subscriptions.
type Subscriptions struct {
	// MaxPerUser is the most authors that a user subscribes to. The
	// following list reads the newest posts of each.
	MaxPerUser int `toml:"max_per_user" env:"MAX_PER_USER" default:"2000"`
}

// Webhooks tunes the dispatcher of apps' webhooks.
type Webhooks struct {
	// Lifetime is how long a webhook that keeps failing is tried.
	Lifetime time.Duration `toml:"lifetime" env:"LIFETIME" default:"24h"`
	Timeout  time.Duration `toml:"timeout" env:"TIMEOUT" default:"10s"`
	// AllowNetworks are the internal networks that webhooks may be in, for apps
	// on murmur's own network. murmur refuses every other address that is not
	// public, since webhooks are set up while it runs: whoever may do that could
	// otherwise have murmur call what only murmur can reach.
	AllowNetworks []netip.Prefix `toml:"allow_networks" env:"ALLOW_NETWORKS"`
}

// Events publishes murmur's events to NATS JetStream.
type Events struct {
	Enabled bool `toml:"enabled" env:"ENABLED"`
	// SubjectPrefix comes before the app and the type in each subject.
	SubjectPrefix string `toml:"subject_prefix" env:"SUBJECT_PREFIX" default:"murmur.events"`
	// Stream is created over <subject_prefix>.> when it is missing.
	Stream      string        `toml:"stream" env:"STREAM" default:"MURMUR_EVENTS"`
	MaxAge      time.Duration `toml:"max_age" env:"MAX_AGE" default:"168h"`
	Interval    time.Duration `toml:"interval" env:"INTERVAL" default:"500ms"`
	Concurrency int           `toml:"concurrency" env:"CONCURRENCY" default:"2"`
	Retention   time.Duration `toml:"retention" env:"RETENTION" default:"1h"`
}

// Cleanup deletes in the background what is out of sight already, or was a
// deleted user's.
type Cleanup struct {
	Interval time.Duration `toml:"interval" env:"INTERVAL" default:"10s"`
	// Batch is how many rows one transaction deletes.
	Batch int `toml:"batch" env:"BATCH" default:"200"`
}

// Retention says how long records are kept.
type Retention struct {
	// Deleted is how long the IDs of a deleted post or comment, without its
	// content, and of a deleted user are remembered, so that a late retry
	// does not post again.
	Deleted time.Duration `toml:"deleted" env:"DELETED" default:"720h"`
	// Parts is how long the parts of a replacement of an audience's members
	// wait for the others.
	Parts time.Duration `toml:"parts" env:"PARTS" default:"24h"`
	// Reports is how long settled cases are kept, with the copy of what was
	// reported. Open ones stay until they are settled.
	Reports time.Duration `toml:"reports" env:"REPORTS" default:"2160h"`
	// Audit is how long the records are kept of what backends and operators
	// took down, and of what operators settled and read.
	Audit time.Duration `toml:"audit" env:"AUDIT" default:"8760h"`
}

// HTTP serves the HTTP/JSON API.
type HTTP struct {
	Addr string `toml:"addr" env:"ADDR" default:":8080"`
	// BodyTimeout bounds how long a request may take to send its body.
	BodyTimeout    time.Duration  `toml:"body_timeout" env:"BODY_TIMEOUT" default:"10s"`
	TrustedProxies []netip.Prefix `toml:"trusted_proxies" env:"TRUSTED_PROXIES"`
}

// GRPC serves the gRPC API.
type GRPC struct {
	Addr string `toml:"addr" env:"ADDR" default:":9090"`
}

// Internal serves /metrics, /livez, /readyz and ward's webhooks, which
// clients must not reach.
type Internal struct {
	Addr     string `toml:"addr" env:"ADDR" default:":9100"`
	Disabled bool   `toml:"disabled" env:"DISABLED"`
}

// Decode decodes a TOML document strictly.
func Decode(data []byte, v any) error { return toml.Unmarshal(data, v) }

// Program returns how murmur loads its configuration: from a Consul key when
// MURMUR_CONSUL_KEY is set, then the file that -config or MURMUR_CONFIG
// names, then MURMUR_ variables; and the triggers that reload it besides
// SIGHUP.
func Program(lookup func(string) (string, bool)) (conf.Program, []conf.Trigger) {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	program := conf.Program{Name: "murmur", Decode: Decode, Keys: "toml", Env: true, Lookup: lookup}
	key, ok := lookup("MURMUR_CONSUL_KEY")
	if !ok || key == "" {
		return program, nil
	}
	kv := consul.KVConfig{Key: key}
	kv.Addr, _ = lookup("MURMUR_CONSUL_ADDR")
	kv.Token, _ = lookup("MURMUR_CONSUL_TOKEN")
	program.Sources = []conf.Source{consul.KV(kv, Decode)}
	return program, []conf.Trigger{consul.Changes(kv)}
}

// Load reads and validates the configuration once, for murmur check.
func Load(args []string, lookup func(string) (string, bool), out io.Writer) (Config, error) {
	program, _ := Program(lookup)
	program.Output = out
	cfg, err := program.Load[Config](args)
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		return cfg, srv.UsageError(err)
	}
	return cfg, err
}

// WatchConfig loads the configuration and watches it.
func WatchConfig(args []string, lookup func(string) (string, bool), out io.Writer) (*conf.Live[Config], error) {
	program, triggers := Program(lookup)
	program.Output = out
	live, err := program.Watch[Config](args, append(triggers, conf.Signal(syscall.SIGHUP))...)
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		return nil, srv.UsageError(err)
	}
	return live, err
}

// usesNATS reports whether murmur connects to NATS.
func (c *Config) usesNATS() bool { return c.Events.Enabled || c.Ward.Events.Enabled }
