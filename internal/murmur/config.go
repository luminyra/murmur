// Package murmur assembles and runs the murmur process: its configuration,
// its adapters and the servers, relays and workers that srv runs.
package murmur

import (
	"errors"
	"flag"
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
	"github.com/luminyra/hail"
	"github.com/luminyra/murmur/internal/adapter/filter"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/murmur/internal/port/rpc"
	"github.com/luminyra/obs/telemetry"
	"github.com/luminyra/seal"
	"github.com/luminyra/seal/workload"
	"github.com/luminyra/sl"
	"github.com/luminyra/srv"
)

// Config is the whole configuration. murmur reloads it while it runs, but
// only the webhook secrets under ward.webhook take effect at once; a change
// to any other setting, tagged reload:"restart", is logged and waits for the
// next start. The word lists reload on their own.
type Config struct {
	// Apps are the ward apps murmur serves. Each has posts, audiences and
	// rules of its own.
	Apps []App `toml:"apps" reload:"restart"`
	Auth Auth  `toml:"auth" env:"AUTH" reload:"restart"`
	Ward Ward  `toml:"ward" env:"WARD"`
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

// App is a ward app that murmur serves. Configuration tags do not reach
// inside the list of apps, so its defaults are filled in by its methods.
type App struct {
	// ID is the app's ID, the aud of its access tokens.
	ID string `toml:"id"`
	// Name is what the log and the console call the app. Empty is its ID.
	Name string `toml:"name"`
	// Keys are the murmur_sk_ keys its backends call murmur with. List the
	// old and the new one while a key rotates.
	Keys []string `toml:"keys" secret:"true"`
	// Machines lets ward's machines of the app, such as its agents, use the
	// feed as its users do.
	Machines bool `toml:"machines"`
	// Subscriptions says who writes them: backend, the default, or users,
	// each their own.
	Subscriptions string `toml:"subscriptions"`
	// AttachmentPrefix, when set, starts the key of every attachment of a
	// user's post; {author} in it is the user's ID, as in "{author}/". It
	// keeps users from posting each other's files.
	AttachmentPrefix string `toml:"attachment_prefix"`
	// Reactions are the kinds of reaction, in the order posts show them.
	Reactions []Reaction `toml:"reactions"`
	// Reports lets users report posts and comments to murmur's operators.
	Reports Reports `toml:"reports"`
	// Limits bound what one user does, across replicas.
	Limits Limits `toml:"limits"`
	// Filter checks texts against word lists.
	Filter Filter `toml:"filter"`
	// Webhook is the app's endpoint for the events it takes. Empty, or not
	// enabled, sends none.
	Webhook *AppWebhook `toml:"webhook"`
}

// Reaction is a kind of reaction of an app, which users set on a post once
// each.
type Reaction struct {
	// Name is what clients call it, in lower snake case, such as like.
	Name string `toml:"name"`
	// Private shows it to the user who set it alone, who can list the posts
	// it is on, such as those they kept. It has no count and no event.
	Private bool `toml:"private"`
}

// Reports says whether an app's users may report posts and comments.
type Reports struct {
	Enabled bool `toml:"enabled"`
	// Kinds are what they choose from, in lower snake case, such as spam.
	Kinds []string `toml:"kinds"`
}

// Limits are the rates of an app's users. One left out has its default.
type Limits struct {
	Posts         *Rate `toml:"posts"`
	Comments      *Rate `toml:"comments"`
	Reactions     *Rate `toml:"reactions"`
	Subscriptions *Rate `toml:"subscriptions"`
	Reports       *Rate `toml:"reports"`
}

// Rate is how many of something a user may do per window.
type Rate struct {
	// Max is how many. Zero is no limit.
	Max    int           `toml:"max"`
	Window time.Duration `toml:"window"`
}

// rates returns the rate of each action, the defaults filled in.
func (l Limits) rates() map[feeds.Action]Rate {
	out := map[feeds.Action]Rate{
		feeds.Posting: {30, time.Hour}, feeds.Commenting: {60, 10 * time.Minute},
		feeds.Reacting: {300, 10 * time.Minute}, feeds.Subscribing: {200, time.Hour},
		feeds.Reporting: {20, time.Hour},
	}
	for a, r := range map[feeds.Action]*Rate{feeds.Posting: l.Posts, feeds.Commenting: l.Comments, feeds.Reacting: l.Reactions, feeds.Subscribing: l.Subscriptions, feeds.Reporting: l.Reports} {
		if r != nil {
			out[a] = *r
		}
	}
	return out
}

// Filter checks the texts of an app's posts and comments against word lists.
type Filter struct {
	// Mode is off, the default, mask or reject.
	Mode filter.Mode `toml:"mode"`
	// Words are glob patterns of comb word list files.
	Words []string `toml:"words"`
	// Reload is how often the files are read again. Zero is a minute.
	Reload time.Duration `toml:"reload"`
}

// enabled reports whether the filter checks anything.
func (f Filter) enabled() bool { return f.Mode != "" && f.Mode != filter.Off }

// AppWebhook is an app's webhook endpoint.
type AppWebhook struct {
	// Enabled sends to the endpoint. One not enabled gets nothing, and its
	// other settings are not checked.
	Enabled bool   `toml:"enabled"`
	URL     string `toml:"url"`
	// Secrets sign each request, as Standard Webhooks describes: whsec_
	// secrets, each of which the endpoint may verify with.
	Secrets []string `toml:"secrets" secret:"true"`
	// Events are the event types the endpoint takes, such as post.created or
	// comment.*. Empty is all of them.
	Events []string `toml:"events"`
}

// Endpoint returns the hail endpoint of w.
func (w AppWebhook) Endpoint() hail.Endpoint {
	ep := hail.Endpoint{URL: w.URL, Types: w.Events}
	for _, s := range w.Secrets {
		if secret, err := hail.ParseSecret(s); err == nil {
			ep.Secrets = append(ep.Secrets, secret)
		}
	}
	return ep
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
	Events  WardEvents `toml:"events" env:"EVENTS" reload:"restart"`
	Webhook Webhook    `toml:"webhook" env:"WEBHOOK"`
	// SecretKeys are the apps' sk_ secret keys at ward, by app ID, with which
	// "murmur user delete" asks who was deleted. The murmur that serves does not
	// use them.
	SecretKeys map[string]string `toml:"secret_keys" secret:"true"`
}

// Console says who may use murmur's web console, which calls AdminService
// from the browser.
type Console struct {
	// App is the ward app that operators sign in to, whose access tokens
	// AdminService takes. Empty, murmur does not serve AdminService.
	App string `toml:"app" env:"APP"`
	// AdminRoles are the roles in that app that let someone read, take down
	// and settle, and ViewerRoles those that let them read, but for what is
	// not for everyone.
	AdminRoles  []string `toml:"admin_roles" env:"ADMIN_ROLES" default:"murmur.admin"`
	ViewerRoles []string `toml:"viewer_roles" env:"VIEWER_ROLES" default:"murmur.viewer"`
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
	// AllowPrivateNetworks lets the apps' webhook URLs reach private,
	// loopback and link-local addresses, for apps on murmur's own network.
	// Off, such addresses are refused against server-side request forgery.
	AllowPrivateNetworks bool `toml:"allow_private_networks" env:"ALLOW_PRIVATE_NETWORKS"`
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
	Addr           string         `toml:"addr" env:"ADDR" default:":8080"`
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

// AppIDs returns the IDs of the apps.
func (c *Config) AppIDs() []string {
	ids := make([]string, len(c.Apps))
	for i, a := range c.Apps {
		ids[i] = a.ID
	}
	return ids
}

// names returns what the log calls the apps.
func (c *Config) names() []string {
	names := make([]string, len(c.Apps))
	for i, a := range c.Apps {
		if names[i] = a.Name; names[i] == "" {
			names[i] = a.ID
		}
	}
	return names
}

// callers returns who may call for each app.
func (c *Config) callers() map[string]rpc.App {
	out := map[string]rpc.App{}
	for _, a := range c.Apps {
		out[a.ID] = rpc.App{Keys: a.Keys, Machines: a.Machines}
	}
	return out
}

// endpoints returns the enabled webhook endpoints of the apps by app ID.
// Only they are sent to.
func (c *Config) endpoints() map[string]hail.Endpoint {
	out := map[string]hail.Endpoint{}
	for _, a := range c.Apps {
		if a.Webhook != nil && a.Webhook.Enabled {
			out[a.ID] = a.Webhook.Endpoint()
		}
	}
	return out
}

// usesNATS reports whether murmur connects to NATS.
func (c *Config) usesNATS() bool { return c.Events.Enabled || c.Ward.Events.Enabled }
