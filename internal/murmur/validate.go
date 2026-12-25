package murmur

import (
	"cmp"
	"net"
	"net/url"
	"strconv"
	"strings"

	dovenats "github.com/luminyra/dove/nats"
	"github.com/luminyra/hail"
	"github.com/luminyra/murmur/internal/adapter/endpoints"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/seal/box"
	"github.com/luminyra/seal/pass"
	"github.com/luminyra/veto"
)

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
	if _, err := c.keyring(); err != nil {
		field, message, _ := strings.Cut(err.Error(), ": ") // never holds a key.
		p.Addf(field, "%s", message)
	}
	p.Check("auth", c.Auth.validate())
	p.Check("ward", c.Ward.validate())
	p.Check("console", c.Console.validate())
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
	if _, err := endpoints.New(c.Webhooks.AllowNetworks); err != nil {
		p.Addf("webhooks.allow_networks", "must be networks such as 10.1.2.0/24")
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
	if !settings.ValidAppID(k.App) {
		p.Addf("app", "must be an app ID without slashes or spaces")
	}
	for field, roles := range map[string][]string{"admin_roles": k.AdminRoles, "settings_roles": k.SettingsRoles, "viewer_roles": k.ViewerRoles} {
		for i, r := range roles {
			if strings.TrimSpace(r) == "" {
				p.Addf(at(field, i), "must name a role")
			}
		}
	}
	if len(k.AdminRoles)+len(k.SettingsRoles)+len(k.ViewerRoles) == 0 {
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
