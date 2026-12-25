package murmur

import (
	"cmp"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	dovenats "github.com/luminyra/dove/nats"
	"github.com/luminyra/hail"
	"github.com/luminyra/murmur/event"
	"github.com/luminyra/murmur/internal/adapter/filter"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/murmur/internal/port/rpc"
	"github.com/luminyra/seal/box"
	"github.com/luminyra/seal/pass"
	"github.com/luminyra/veto"
)

// MinKeyLength is the shortest backend key: murmur_sk_ and 32 more
// characters.
const MinKeyLength = len(rpc.KeyPrefix) + 32

// maxReactions bounds the kinds of reaction, each of which every post in a
// list is read for.
const maxReactions = 10

// maxReportKinds bounds the kinds of report, which a case counts apart.
const maxReportKinds = 30

func at(list string, i int) string { return list + "[" + strconv.Itoa(i) + "]" }

func address(p *veto.Collector, field, addr string) {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		p.Addf(field, "must be host:port")
	}
}

func webhookSecrets(p *veto.Collector, field string, secrets []string) {
	for i, s := range secrets {
		if _, err := hail.ParseSecret(s); err != nil {
			p.Addf(at(field, i), "must be a webhook secret (whsec_..., at least 16 bytes)")
		}
	}
}

func httpURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// Validate reports every invalid setting at once, as a *veto.Error. The
// sections check themselves, in methods that conf does not call a second
// time; the rest relates one to another.
func (c *Config) Validate() error {
	var p veto.Collector
	c.validateApps(&p)
	p.Check("auth", c.Auth.validate())
	p.Check("ward", c.Ward.validate())
	p.Check("console", c.Console.validate())
	if c.Console.App != "" && slices.Contains(c.AppIDs(), c.Console.App) {
		// The backend of an app that murmur serves can give its users roles.
		p.Addf("console.app", "must be an app of its own, not one of apps")
	}
	if c.Ward.Webhook.Configured() && c.Internal.Disabled {
		p.Addf("ward.webhook", "is served on the internal listener, which is disabled")
	}
	if c.Audiences.MaxMembers < 1 {
		p.Addf("audiences.max_members", "must be positive")
	}
	if c.Subscriptions.MaxPerUser < 1 {
		p.Addf("subscriptions.max_per_user", "must be positive")
	}
	p.Check("database", c.Database.Validate())
	p.Check("events", c.Events.validate())
	if c.usesNATS() {
		p.Check("", veto.Field("nats.url", c.NATS.URL, veto.Required, dovenats.CheckURL))
	}
	if open := cmp.Or(c.Database.MaxOpenConns, 20); c.Events.Enabled && open > 0 && open <= c.Events.Concurrency {
		p.Addf("database.max_open_conns", "must be above events.concurrency")
	}
	if c.Webhooks.Lifetime <= 0 || c.Webhooks.Timeout <= 0 {
		p.Addf("webhooks", "lifetime and timeout must be positive")
	}
	if c.Cleanup.Interval <= 0 || c.Cleanup.Batch < 1 {
		p.Addf("cleanup", "interval and batch must be positive")
	}
	if r := c.Retention; r.Deleted <= 0 || r.Parts <= 0 || r.Reports <= 0 || r.Audit <= 0 {
		p.Addf("retention", "deleted, parts, reports and audit must be positive")
	}
	address(&p, "http.addr", c.HTTP.Addr)
	address(&p, "grpc.addr", c.GRPC.Addr)
	if !c.Internal.Disabled {
		address(&p, "internal.addr", c.Internal.Addr)
	}
	return p.Err()
}

// validateApps checks the apps, whose IDs and keys must differ.
func (c *Config) validateApps(p *veto.Collector) {
	if len(c.Apps) == 0 {
		p.Addf("apps", "must list at least one app")
	}
	seen, keys := map[string]bool{}, map[string]bool{}
	for i, a := range c.Apps {
		field := at("apps", i)
		p.Check(field, a.validate())
		if seen[a.ID] {
			p.Addf(field+".id", "is listed twice")
		}
		seen[a.ID] = true
		for j, k := range a.Keys {
			if keys[k] {
				p.Addf(at(field+".keys", j), "is used twice")
			}
			keys[k] = true
		}
	}
	for app := range c.Ward.Webhook.AppSecrets {
		if !seen[app] {
			p.Addf("ward.webhook.app_secrets."+app, "is of no app of apps")
		}
	}
}

func appID(id string) bool { return feed.CheckID("id", id) == nil && !strings.Contains(id, "/") }

func (a App) validate() error {
	var p veto.Collector
	if !appID(a.ID) {
		p.Addf("id", "must be an app ID without slashes or spaces")
	}
	if len(a.Keys) == 0 {
		p.Addf("keys", "must list at least one key for the app's backends")
	}
	for i, k := range a.Keys {
		if !strings.HasPrefix(k, rpc.KeyPrefix) || len(k) < MinKeyLength {
			p.Addf(at("keys", i), "must start with %s and be at least %d characters long", rpc.KeyPrefix, MinKeyLength)
		}
	}
	if a.Subscriptions != "" && a.Subscriptions != "backend" && a.Subscriptions != "users" {
		p.Addf("subscriptions", "must be backend or users")
	}
	if strings.ContainsAny(strings.ReplaceAll(a.AttachmentPrefix, "{author}", ""), "{} ") {
		p.Addf("attachment_prefix", "may hold {author} and no other braces or spaces")
	}
	a.validateReactions(&p)
	p.Check("reports", a.Reports.validate())
	for action, r := range a.Limits.rates() {
		if r.Max < 0 || r.Max > 0 && r.Window < time.Second {
			p.Addf("limits."+string(action), "max must not be negative, and window at least a second")
		}
	}
	p.Check("filter", a.Filter.validate())
	if w := a.Webhook; w != nil && w.Enabled {
		p.Check("webhook", w.validate())
	}
	return p.Err()
}

func (a App) validateReactions(p *veto.Collector) {
	if len(a.Reactions) > maxReactions {
		p.Addf("reactions", "must be at most %d", maxReactions)
	}
	seen := map[string]bool{}
	for i, r := range a.Reactions {
		if feed.CheckReaction("name", r.Name) != nil {
			p.Addf(at("reactions", i)+".name", "must be 1 to 32 characters of lower snake case")
		}
		if seen[r.Name] {
			p.Addf(at("reactions", i)+".name", "is listed twice")
		}
		seen[r.Name] = true
	}
}

func (r Reports) validate() error {
	var p veto.Collector
	if r.Enabled && len(r.Kinds) == 0 {
		p.Addf("kinds", "must list the kinds of report that users choose from")
	}
	if len(r.Kinds) > maxReportKinds {
		p.Addf("kinds", "must be at most %d", maxReportKinds)
	}
	for i, k := range r.Kinds {
		if feed.CheckReportKind("kinds", k) != nil {
			p.Addf(at("kinds", i), "must be 1 to 32 characters of lower snake case")
		}
		if slices.Contains(r.Kinds[:i], k) {
			p.Addf(at("kinds", i), "is listed twice")
		}
	}
	return p.Err()
}

func (k Console) validate() error {
	var p veto.Collector
	if k.ReadPosts != readAll && k.ReadPosts != readReported {
		p.Addf("read_posts", "must be all or reported")
	}
	if k.App == "" {
		if len(k.CORSOrigins) > 0 {
			p.Addf("app", "must name the console's ward app for cors_origins to mean anything")
		}
		return p.Err()
	}
	if !appID(k.App) {
		p.Addf("app", "must be an app ID without slashes or spaces")
	}
	for field, roles := range map[string][]string{"admin_roles": k.AdminRoles, "viewer_roles": k.ViewerRoles} {
		for i, r := range roles {
			if strings.TrimSpace(r) == "" {
				p.Addf(at(field, i), "must name a role")
			}
		}
	}
	if len(k.AdminRoles)+len(k.ViewerRoles) == 0 {
		p.Addf("admin_roles", "must name a role, or no one could sign in")
	}
	for i, o := range k.CORSOrigins {
		u, err := url.Parse(o)
		if err != nil || !httpURL(o) || strings.Contains(u.Host, "*") || u.Scheme+"://"+u.Host != o || strings.ToLower(o) != o {
			p.Addf(at("cors_origins", i), "must be an origin such as https://console.example.com, without a path or wildcard")
		}
	}
	return p.Err()
}

func (f Filter) validate() error {
	var p veto.Collector
	switch f.Mode {
	case "", filter.Off:
	case filter.Mask, filter.Reject:
		if len(f.Words) == 0 {
			p.Addf("words", "must name word lists when the filter is on")
		}
	default:
		p.Addf("mode", "must be off, mask or reject")
	}
	if f.Reload < 0 {
		p.Addf("reload", "must not be negative")
	}
	return p.Err()
}

func (w AppWebhook) validate() error {
	var p veto.Collector
	if !httpURL(w.URL) {
		p.Addf("url", "must be an http or https URL")
	}
	if len(w.Secrets) == 0 {
		p.Addf("secrets", "must list a webhook secret (whsec_...)")
	}
	webhookSecrets(&p, "secrets", w.Secrets)
	for i, e := range w.Events {
		if !slices.ContainsFunc(event.Types, func(t event.Type) bool { return t.Matches(e) }) {
			p.Addf(at("events", i), "names no event type of murmur")
		}
	}
	return p.Err()
}

func (w Ward) validate() error {
	var p veto.Collector
	if e := w.Events; e.Enabled {
		stream(&p, "events.", e.SubjectPrefix, e.Stream)
		if !validToken(e.Group) {
			p.Addf("events.group", "must be a consumer name without '.', '*', '>' or spaces")
		}
	}
	if !strings.HasPrefix(w.Webhook.Path, "/") {
		p.Addf("webhook.path", "must start with /")
	}
	webhookSecrets(&p, "webhook.secrets", w.Webhook.Secrets)
	for app, secrets := range w.Webhook.AppSecrets {
		webhookSecrets(&p, "webhook.app_secrets."+app, secrets)
	}
	for app, key := range w.SecretKeys {
		if !strings.HasPrefix(key, "sk_") {
			p.Addf("secret_keys."+app, "must be a secret key that ward issued, starting with sk_")
		}
	}
	return p.Err()
}

func (a Auth) validate() error {
	var p veto.Collector
	if !httpURL(a.Issuer) {
		p.Addf("issuer", "must be ward's public URL, such as https://auth.example.com")
	}
	// ward's keys are read from the issuer unless jwks_url says otherwise.
	field, keys := "issuer", a.Issuer
	if a.JWKSURL != "" {
		field, keys = "jwks_url", a.JWKSURL
		if !httpURL(keys) {
			p.Addf(field, "must be an http or https URL")
		}
	}
	if u, err := url.Parse(keys); err == nil && u.Scheme == "http" && !a.JWKS.AllowHTTP && !veto.Loopback(u.Hostname()) {
		p.Addf(field, "must be https to read ward's keys, or set auth.jwks.allow_http")
	}
	p.Check("jwks", a.JWKS.Validate())
	if a.Leeway < 0 {
		p.Addf("leeway", "must not be negative")
	}
	for i, s := range a.GatewaySecrets {
		if b, err := box.DecodeBase64(s); err != nil || len(b) < pass.MinSecretSize {
			p.Addf(at("gateway_secrets", i), "must be base64 of at least %d bytes", pass.MinSecretSize)
		}
	}
	return p.Err()
}

func (e Events) validate() error {
	if !e.Enabled {
		return nil
	}
	var p veto.Collector
	stream(&p, "", e.SubjectPrefix, e.Stream)
	if e.Interval <= 0 || e.Concurrency < 1 || e.MaxAge < 0 {
		p.Addf("", "interval and concurrency must be positive")
	}
	return p.Err()
}

func stream(p *veto.Collector, section, prefix, name string) {
	if !validSubject(prefix) {
		p.Addf(section+"subject_prefix", "must be a NATS subject without wildcards")
	}
	if !validToken(name) {
		p.Addf(section+"stream", "must be a stream name without '.', '*', '>' or spaces")
	}
}

// validToken reports whether s is a non-empty NATS subject token.
func validToken(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return r <= ' ' || r == '.' || r == '*' || r == '>' || r > 0x7e
	})
}

// validSubject reports whether s is a NATS subject of literal tokens.
func validSubject(s string) bool {
	for t := range strings.SplitSeq(s, ".") {
		if !validToken(t) {
			return false
		}
	}
	return true
}
