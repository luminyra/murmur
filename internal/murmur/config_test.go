package murmur

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/luminyra/hail"
)

func lookup(env map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := env[k]; return v, ok }
}

const minimal = `
secrets = { key = "a2tra2tra2tra2tra2tra2tra2tra2tra2tra2tra2s=" }
auth = { issuer = "https://ward.test" }
database = { url = "postgres://murmur@localhost/murmur" }
`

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

// The console is off by default, with the roles that it would need.
func TestConsole(t *testing.T) {
	cfg, err := load(t, minimal, nil)
	if k := cfg.Console; err != nil || k.App != "" || !slices.Equal(k.AdminRoles, []string{"murmur.admin"}) || !slices.Equal(k.SettingsRoles, []string{"murmur.settings"}) || !slices.Equal(k.ViewerRoles, []string{"murmur.viewer"}) || k.ReadPosts != "all" {
		t.Errorf("defaults: %+v, %v", k, err)
	}
	cfg, err = load(t, minimal+`console = { app = "console", viewer_roles = [], cors_origins = ["https://console.example.com", "http://localhost:5173"], read_posts = "reported" }`+"\n",
		map[string]string{"MURMUR_CONSOLE_ADMIN_ROLES": "ops"})
	if err != nil || !slices.Equal(cfg.Console.AdminRoles, []string{"ops"}) || len(cfg.Console.ViewerRoles) != 0 || cfg.Console.ReadPosts != "reported" {
		t.Errorf("console: %+v, %v", cfg.Console, err)
	}
}

func TestValidate(t *testing.T) {
	secret := hail.NewSecret().Encode()
	gateway := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("g", 32)))
	good := strings.Replace(minimal,
		`auth = { issuer = "https://ward.test" }`, `auth = { issuer = "https://ward.test", jwks_url = "http://127.0.0.1:8081/.well-known/jwks.json", gateway_secrets = ["`+gateway+`"] }`, 1) + `
ward = { events = { enabled = true }, webhook = { secrets = ["` + secret + `"], app_secrets = { shop = ["` + secret + `"] } } }
events = { enabled = true }
discovery = { enabled = true, address = "murmur:9090" }
webhooks = { allow_networks = ["10.1.2.0/24"] }
`
	cfg, err := load(t, good, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.usesNATS() || len(cfg.Webhooks.AllowNetworks) != 1 {
		t.Errorf("%+v", cfg)
	}
	for name, c := range map[string]struct{ config, field string }{
		"no key":           {strings.Replace(minimal, "a2tra2tra2tra2tra2tra2tra2tra2tra2tra2tra2s=", "", 1), "secrets.key"},
		"short key":        {strings.Replace(minimal, "a2tra2tra2tra2tra2tra2tra2tra2tra2tra2tra2s=", "c2hvcnQ=", 1), "secrets.key"},
		"key file":         {strings.Replace(minimal, `secrets = { `, `secrets = { key_file = "/nowhere", `, 1), "secrets.key_file"},
		"an app":           {minimal + `apps = [{ id = "shop" }]` + "\n", "apps"},
		"ward keys":        {minimal + `ward = { secret_keys = { shop = "sk_1" } }` + "\n", "secret_keys"},
		"private networks": {minimal + `webhooks = { allow_private_networks = true }` + "\n", "allow_private_networks"},
		"console app":      {minimal + `console = { app = "a/b" }` + "\n", "console.app"},
		"console no app":   {minimal + `console = { cors_origins = ["https://x.test"] }` + "\n", "console.app"},
		"console no roles": {minimal + `console = { app = "c", admin_roles = [], settings_roles = [], viewer_roles = [] }` + "\n", "console.admin_roles"},
		"console role":     {minimal + `console = { app = "c", viewer_roles = [" "] }` + "\n", "console.viewer_roles[0]"},
		"console origin":   {minimal + `console = { app = "c", cors_origins = ["https://x.test/"] }` + "\n", "console.cors_origins[0]"},
		"console wildcard": {minimal + `console = { app = "c", cors_origins = ["https://*.x.test"] }` + "\n", "console.cors_origins[0]"},
		"read posts":       {minimal + `console = { app = "c", read_posts = "none" }` + "\n", "console.read_posts"},
		"report retention": {minimal + `retention = { reports = "0s" }` + "\n", "retention"},
		"issuer":           {strings.Replace(minimal, "https://ward.test", "ward", 1), "auth.issuer"},
		"issuer http":      {strings.Replace(minimal, "https://ward.test", "http://ward:8081", 1), "auth.issuer"},
		"jwks url":         {strings.Replace(minimal, `"https://ward.test" }`, `"https://ward.test", jwks_url = "nope" }`, 1), "auth.jwks_url"},
		"leeway":           {strings.Replace(minimal, `"https://ward.test" }`, `"https://ward.test", leeway = "-1s" }`, 1), "auth.leeway"},
		"gateway":          {strings.Replace(minimal, `"https://ward.test" }`, `"https://ward.test", gateway_secrets = ["c2hvcnQ="] }`, 1), "auth.gateway_secrets[0]"},
		"ward path":        {minimal + `ward = { webhook = { path = "hooks" } }` + "\n", "ward.webhook.path"},
		"ward secret":      {minimal + `ward = { webhook = { secrets = ["nope"] } }` + "\n", "ward.webhook.secrets[0]"},
		"ward app secret":  {minimal + `ward = { webhook = { app_secrets = { shop = ["nope"] } } }` + "\n", "ward.webhook.app_secrets.shop[0]"},
		"ward internal":    {minimal + `ward = { webhook = { secrets = ["` + secret + `"] } }` + "\ninternal = { disabled = true }\n", "ward.webhook"},
		"ward stream":      {minimal + `ward = { events = { enabled = true, stream = "a.b" } }` + "\n", "ward.events.stream"},
		"ward prefix":      {minimal + `ward = { events = { enabled = true, subject_prefix = "a.>" } }` + "\n", "ward.events.subject_prefix"},
		"ward group":       {minimal + `ward = { events = { enabled = true, group = "a b" } }` + "\n", "ward.events.group"},
		"members":          {minimal + "audiences = { max_members = 0 }\n", "audiences.max_members"},
		"per user":         {minimal + "subscriptions = { max_per_user = 0 }\n", "subscriptions.max_per_user"},
		"events host":      {minimal + `nats = { url = "nats" }` + "\nevents = { enabled = true }\n", "nats.url"},
		"ward host":        {minimal + `nats = { url = "nats" }` + "\nward = { events = { enabled = true } }\n", "nats.url"},
		"events prefix":    {minimal + `events = { enabled = true, subject_prefix = "a.*" }` + "\n", "events.subject_prefix"},
		"events stream":    {minimal + `events = { enabled = true, stream = "a.b" }` + "\n", "events.stream"},
		"events":           {minimal + "events = { enabled = true, concurrency = 0 }\n", "events"},
		"connections":      {strings.Replace(minimal, `localhost/murmur" }`, `localhost/murmur", max_open_conns = 2 }`, 1) + "events = { enabled = true }\n", "database.max_open_conns"},
		"webhooks":         {minimal + `webhooks = { lifetime = "-1s" }` + "\n", "webhooks"},
		"cleanup":          {minimal + "cleanup = { batch = 0 }\n", "cleanup"},
		"retention":        {minimal + `retention = { audit = "0s" }` + "\n", "retention"},
		"http":             {minimal + `http = { addr = "nope" }` + "\n", "http.addr"},
		"grpc":             {minimal + `grpc = { addr = "nope" }` + "\n", "grpc.addr"},
		"internal":         {minimal + `internal = { addr = "nope" }` + "\n", "internal.addr"},
		"discovery":        {minimal + `discovery = { enabled = true, address = "0.0.0.0:9090" }` + "\n", "discovery.address"},
	} {
		if _, err := load(t, c.config, nil); err == nil || !strings.Contains(err.Error(), c.field) {
			t.Errorf("%s: %v, want one about %s", name, err, c.field)
		} else if strings.Contains(err.Error(), secret) {
			t.Errorf("%s shows a secret", name)
		}
	}
}
