package murmur

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/luminyra/hail"
	"github.com/luminyra/murmur/internal/application/feeds"
)

func lookup(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := env[k]; return v, ok }
}

const minimal = `
apps = [{ id = "shop", keys = ["murmur_sk_0123456789abcdef0123456789abcdef"] }]
auth = { issuer = "https://ward.test" }
database = { url = "postgres://murmur@localhost/murmur" }
`

// app adds settings to the app of minimal.
func app(settings string) string {
	return strings.Replace(minimal, `keys = [`, settings+`, keys = [`, 1)
}

// load loads config, the TOML of a configuration file, with env.
func load(t *testing.T, config string, env map[string]string) (Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "murmur.toml")
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	return Load([]string{"-config", path}, lookup(env), &out)
}

func TestLoad(t *testing.T) {
	cfg, err := load(t, minimal, map[string]string{"MURMUR_CLEANUP_BATCH": "7"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Cleanup.Batch != 7 || cfg.Ward.Webhook.Path != "/hooks/ward" || cfg.Ward.Events.Enabled || cfg.Ward.Events.Stream != "WARD_EVENTS" || cfg.Events.Enabled ||
		cfg.Events.Stream != "MURMUR_EVENTS" || cfg.Audiences.MaxMembers != 100_000 || cfg.Subscriptions.MaxPerUser != 2_000 || cfg.HTTP.Addr != ":8080" || cfg.usesNATS() {
		t.Errorf("defaults: %+v", cfg)
	}
	if !slices.Equal(cfg.AppIDs(), []string{"shop"}) || !slices.Equal(cfg.names(), []string{"shop"}) || len(cfg.callers()["shop"].Keys) != 1 || cfg.callers()["shop"].Machines {
		t.Errorf("apps: %+v", cfg.callers())
	}
	if r := cfg.Apps[0].Limits.rates(); len(r) != 5 || r[feeds.Reporting] != (Rate{20, time.Hour}) || r[feeds.Posting] != (Rate{30, time.Hour}) {
		t.Errorf("limits: %+v", r)
	}
	cfg, err = load(t, app(`name = "Shop", limits = { posts = { max = 0 }, comments = { max = 5, window = "1m" } }`), nil)
	if r := cfg.Apps[0].Limits.rates(); err != nil || r[feeds.Posting].Max != 0 || r[feeds.Commenting].Max != 5 || r[feeds.Reacting].Max != 300 || cfg.names()[0] != "Shop" {
		t.Errorf("limits: %+v, %v", r, err)
	}
	// Consul, when its key is set, is a source.
	program, triggers := Program(lookup(map[string]string{"MURMUR_CONSUL_KEY": "murmur/config", "MURMUR_CONSUL_ADDR": "127.0.0.1:1"}))
	if len(program.Sources) != 1 || len(triggers) != 1 {
		t.Errorf("consul: %+v %v", program, triggers)
	}
	if program, _ := Program(nil); len(program.Sources) != 0 {
		t.Error("consul without a key")
	}
	if _, err := WatchConfig([]string{"-config", filepath.Join(t.TempDir(), "none.toml")}, lookup(nil), &bytes.Buffer{}); err == nil {
		t.Error("watched a missing file")
	}
}

// The console is off by default, with the roles that it would need, and so
// are reports.
func TestConsole(t *testing.T) {
	cfg, err := load(t, minimal, nil)
	if k := cfg.Console; err != nil || k.App != "" || !slices.Equal(k.AdminRoles, []string{"murmur.admin"}) || !slices.Equal(k.ViewerRoles, []string{"murmur.viewer"}) || k.ReadPosts != "all" {
		t.Errorf("defaults: %+v, %v", k, err)
	}
	if apps := cfg.consoleApps(); len(apps) != 1 || apps[0].Name != "shop" || apps[0].Reports || cfg.Retention.Reports != 90*24*time.Hour {
		t.Errorf("apps: %+v", apps)
	}
	cfg, err = load(t, app(`name = "Shop", reactions = [{ name = "like" }, { name = "save", private = true }], reports = { enabled = true, kinds = ["spam", "abuse"] }`)+
		`console = { app = "console", viewer_roles = [], cors_origins = ["https://console.example.com", "http://localhost:5173"], read_posts = "reported" }`+"\n",
		map[string]string{"MURMUR_CONSOLE_ADMIN_ROLES": "ops"})
	if err != nil || !slices.Equal(cfg.Console.AdminRoles, []string{"ops"}) || len(cfg.Console.ViewerRoles) != 0 || cfg.Console.ReadPosts != "reported" {
		t.Errorf("console: %+v, %v", cfg.Console, err)
	}
	if a := cfg.consoleApps()[0]; a.Name != "Shop" || !a.Reports || !slices.Equal(a.ReportKinds, []string{"spam", "abuse"}) || !slices.Equal(a.Reactions, []string{"like"}) {
		t.Errorf("app: %+v", a)
	}
}

func TestValidate(t *testing.T) {
	secret := hail.NewSecret().Encode()
	gateway := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("g", 32)))
	good := strings.Replace(app(`machines = true, subscriptions = "users", attachment_prefix = "{author}/", reactions = [{ name = "like" }, { name = "save", private = true }], `+
		`webhook = { enabled = true, url = "https://shop.example.com/hooks", secrets = ["`+secret+`"], events = ["post.created", "comment.*"] }`),
		`auth = { issuer = "https://ward.test" }`, `auth = { issuer = "https://ward.test", jwks_url = "http://127.0.0.1:8081/.well-known/jwks.json", gateway_secrets = ["`+gateway+`"] }`, 1) + `
ward = { events = { enabled = true }, webhook = { secrets = ["` + secret + `"], app_secrets = { shop = ["` + secret + `"] } } }
events = { enabled = true }
discovery = { enabled = true, address = "murmur:9090" }
`
	cfg, err := load(t, good, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ep := cfg.endpoints()["shop"]; len(ep.Secrets) != 1 || !ep.Accepts("comment.deleted") || ep.Accepts("post.deleted") || !cfg.usesNATS() {
		t.Errorf("endpoint: %+v", ep)
	}
	// A webhook not enabled is not checked, and nothing is sent to it.
	if cfg, err := load(t, app(`webhook = { url = "ftp://x", secrets = ["nope"] }`), nil); err != nil || len(cfg.endpoints()) != 0 {
		t.Errorf("a disabled webhook: %v", err)
	}

	hook := func(settings string) string { return app(`webhook = { enabled = true, ` + settings + ` }`) }
	for name, c := range map[string]struct{ config, field string }{
		"no apps":           {"auth = { issuer = \"https://ward.test\" }\ndatabase = { url = \"postgres://x/y\" }\n", "apps"},
		"app id":            {strings.Replace(minimal, `id = "shop"`, `id = "a/b"`, 1), "apps[0].id"},
		"twice":             {strings.Replace(minimal, "apps = [", `apps = [{ id = "shop", keys = ["murmur_sk_ffffffffffffffffffffffffffffffffff"] }, `, 1), "apps[1].id"},
		"no keys":           {strings.Replace(minimal, `keys = ["murmur_sk_0123456789abcdef0123456789abcdef"]`, "keys = []", 1), "apps[0].keys"},
		"short key":         {strings.Replace(minimal, "murmur_sk_0123456789abcdef0123456789abcdef", "murmur_sk_short", 1), "apps[0].keys[0]"},
		"key twice":         {strings.Replace(minimal, "murmur_sk_0123456789abcdef0123456789abcdef", `murmur_sk_0123456789abcdef0123456789abcdef", "murmur_sk_0123456789abcdef0123456789abcdef`, 1), "apps[0].keys[1]"},
		"subscriptions":     {app(`subscriptions = "both"`), "apps[0].subscriptions"},
		"attachment prefix": {app(`attachment_prefix = "{user}/"`), "apps[0].attachment_prefix"},
		"reaction":          {app(`reactions = [{ name = "Like" }]`), "apps[0].reactions[0].name"},
		"reaction twice":    {app(`reactions = [{ name = "like" }, { name = "like" }]`), "apps[0].reactions[1].name"},
		"reactions":         {app(`reactions = [` + strings.Repeat(`{ name = "a" }, `, 11) + `]`), "apps[0].reactions"},
		"limit":             {app(`limits = { posts = { max = 5 } }`), "apps[0].limits.posts"},
		"negative limit":    {app(`limits = { comments = { max = -1 } }`), "apps[0].limits.comments"},
		"filter mode":       {app(`filter = { mode = "hide" }`), "apps[0].filter.mode"},
		"filter words":      {app(`filter = { mode = "mask" }`), "apps[0].filter.words"},
		"filter reload":     {app(`filter = { reload = "-1s" }`), "apps[0].filter.reload"},
		"reports":           {app(`reports = { enabled = true }`), "apps[0].reports.kinds"},
		"report kind":       {app(`reports = { enabled = true, kinds = ["Spam"] }`), "apps[0].reports.kinds[0]"},
		"report kind twice": {app(`reports = { enabled = true, kinds = ["spam", "spam"] }`), "apps[0].reports.kinds[1]"},
		"report kinds":      {app(`reports = { kinds = [` + strings.Repeat(`"a", `, 31) + `] }`), "apps[0].reports.kinds"},
		"console app":       {minimal + `console = { app = "a/b" }` + "\n", "console.app"},
		"console own app":   {minimal + `console = { app = "shop" }` + "\n", "console.app"},
		"console no app":    {minimal + `console = { cors_origins = ["https://x.test"] }` + "\n", "console.app"},
		"console no roles":  {minimal + `console = { app = "c", admin_roles = [], viewer_roles = [] }` + "\n", "console.admin_roles"},
		"console role":      {minimal + `console = { app = "c", viewer_roles = [" "] }` + "\n", "console.viewer_roles[0]"},
		"console origin":    {minimal + `console = { app = "c", cors_origins = ["https://x.test/"] }` + "\n", "console.cors_origins[0]"},
		"console wildcard":  {minimal + `console = { app = "c", cors_origins = ["https://*.x.test"] }` + "\n", "console.cors_origins[0]"},
		"read posts":        {minimal + `console = { app = "c", read_posts = "none" }` + "\n", "console.read_posts"},
		"report retention":  {minimal + `retention = { reports = "0s" }` + "\n", "retention"},
		"webhook url":       {hook(`url = "ftp://x", secrets = ["` + secret + `"]`), "apps[0].webhook.url"},
		"webhook secrets":   {hook(`url = "https://x"`), "apps[0].webhook.secrets"},
		"webhook secret":    {hook(`url = "https://x", secrets = ["nope"]`), "apps[0].webhook.secrets[0]"},
		"webhook events":    {hook(`url = "https://x", secrets = ["` + secret + `"], events = ["user.created"]`), "apps[0].webhook.events[0]"},
		"issuer":            {strings.Replace(minimal, "https://ward.test", "ward", 1), "auth.issuer"},
		"issuer http":       {strings.Replace(minimal, "https://ward.test", "http://ward:8081", 1), "auth.issuer"},
		"jwks url":          {strings.Replace(minimal, `"https://ward.test" }`, `"https://ward.test", jwks_url = "nope" }`, 1), "auth.jwks_url"},
		"leeway":            {strings.Replace(minimal, `"https://ward.test" }`, `"https://ward.test", leeway = "-1s" }`, 1), "auth.leeway"},
		"gateway":           {strings.Replace(minimal, `"https://ward.test" }`, `"https://ward.test", gateway_secrets = ["c2hvcnQ="] }`, 1), "auth.gateway_secrets[0]"},
		"ward path":         {minimal + `ward = { webhook = { path = "hooks" } }` + "\n", "ward.webhook.path"},
		"ward secret":       {minimal + `ward = { webhook = { secrets = ["nope"] } }` + "\n", "ward.webhook.secrets[0]"},
		"ward app secret":   {minimal + `ward = { webhook = { app_secrets = { shop = ["nope"] } } }` + "\n", "ward.webhook.app_secrets.shop[0]"},
		"ward other app":    {minimal + `ward = { webhook = { app_secrets = { blog = ["` + secret + `"] } } }` + "\n", "ward.webhook.app_secrets.blog"},
		"ward internal":     {minimal + `ward = { webhook = { secrets = ["` + secret + `"] } }` + "\ninternal = { disabled = true }\n", "ward.webhook"},
		"ward stream":       {minimal + `ward = { events = { enabled = true, stream = "a.b" } }` + "\n", "ward.events.stream"},
		"ward prefix":       {minimal + `ward = { events = { enabled = true, subject_prefix = "a.>" } }` + "\n", "ward.events.subject_prefix"},
		"ward group":        {minimal + `ward = { events = { enabled = true, group = "a b" } }` + "\n", "ward.events.group"},
		"members":           {minimal + "audiences = { max_members = 0 }\n", "audiences.max_members"},
		"per user":          {minimal + "subscriptions = { max_per_user = 0 }\n", "subscriptions.max_per_user"},
		"events host":       {minimal + `nats = { url = "nats" }` + "\nevents = { enabled = true }\n", "nats.url"},
		"ward host":         {minimal + `nats = { url = "nats" }` + "\nward = { events = { enabled = true } }\n", "nats.url"},
		"events prefix":     {minimal + `events = { enabled = true, subject_prefix = "a.*" }` + "\n", "events.subject_prefix"},
		"events stream":     {minimal + `events = { enabled = true, stream = "a.b" }` + "\n", "events.stream"},
		"events":            {minimal + "events = { enabled = true, concurrency = 0 }\n", "events"},
		"connections":       {strings.Replace(minimal, `localhost/murmur" }`, `localhost/murmur", max_open_conns = 2 }`, 1) + "events = { enabled = true }\n", "database.max_open_conns"},
		"webhooks":          {minimal + `webhooks = { lifetime = "-1s" }` + "\n", "webhooks"},
		"cleanup":           {minimal + "cleanup = { batch = 0 }\n", "cleanup"},
		"retention":         {minimal + `retention = { audit = "0s" }` + "\n", "retention"},
		"http":              {minimal + `http = { addr = "nope" }` + "\n", "http.addr"},
		"grpc":              {minimal + `grpc = { addr = "nope" }` + "\n", "grpc.addr"},
		"internal":          {minimal + `internal = { addr = "nope" }` + "\n", "internal.addr"},
		"discovery":         {minimal + `discovery = { enabled = true, address = "0.0.0.0:9090" }` + "\n", "discovery.address"},
	} {
		if _, err := load(t, c.config, nil); err == nil || !strings.Contains(err.Error(), c.field) {
			t.Errorf("%s: %v, want one about %s", name, err, c.field)
		} else if strings.Contains(err.Error(), secret) {
			t.Errorf("%s shows a secret", name)
		}
	}
}
