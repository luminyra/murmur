// Package endpoints knows what the settings of an app's webhook mean, and which
// addresses murmur may post to: webhooks are set up by operators while murmur
// runs, who could otherwise have it call what only murmur can reach.
package endpoints

import (
	"net/http"
	"net/netip"
	"net/url"
	"slices"

	"github.com/luminyra/conf/stored"
	"github.com/luminyra/hail"
	"github.com/luminyra/murmur/event"
	"github.com/luminyra/murmur/internal/domain/feed"
	"github.com/luminyra/trans/client"
)

// Webhook is the settings of a webhook.
type Webhook struct {
	// URL is where murmur posts. It is a secret because its path or query may
	// hold one.
	URL string `toml:"url" secret:"true"`
	// Secret signs each request, as Standard Webhooks describes: a whsec_
	// secret. PreviousSecret signs too, while the endpoint moves from it.
	Secret         string `toml:"secret" secret:"true"`
	PreviousSecret string `toml:"previous_secret" secret:"true"`
	// Events are the event types the endpoint takes, such as post.created or
	// comment.*. Empty is all of them.
	Events []string `toml:"events"`
}

var shape = stored.ShapeOf[Webhook]()

// Endpoints checks and opens webhooks.
type Endpoints struct{ guard *client.Guard }

// New returns the endpoints, which may be in the internal networks of allow.
func New(allow []netip.Prefix) (*Endpoints, error) {
	guard, err := client.NewGuard(client.GuardConfig{Allow: allow, MaxRedirects: -1})
	if err != nil {
		return nil, err
	}
	return &Endpoints{guard: guard}, nil
}

// Client is what posts webhooks. It follows no redirect, and refuses an address
// in an internal network when it connects.
func (e *Endpoints) Client() *http.Client {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.MaxIdleConnsPerHost = hail.DefaultInFlight
	return e.guard.Client(base)
}

// Shape says which settings a webhook has, and which of them are secrets.
func (e *Endpoints) Shape() stored.Shape { return shape }

// Check reports the first thing wrong with values, without showing any.
func (e *Endpoints) Check(values map[string]string) error {
	_, err := e.Open(values)
	return err
}

// Open returns the endpoint that values describe.
func (e *Endpoints) Open(values map[string]string) (hail.Endpoint, error) {
	var w Webhook
	if err := stored.Fill(&w, values); err != nil {
		return hail.Endpoint{}, feed.Invalid("settings", err.Error())
	}
	u, err := url.Parse(w.URL)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return hail.Endpoint{}, feed.Invalid("url", "must be an http or https URL")
	}
	if e.guard.CheckURL(u) != nil {
		return hail.Endpoint{}, feed.InternalAddress("url")
	}
	out := hail.Endpoint{URL: w.URL, Types: w.Events}
	for _, x := range []struct{ name, value string }{{"secret", w.Secret}, {"previous_secret", w.PreviousSecret}} {
		if x.name == "previous_secret" && x.value == "" {
			continue
		}
		secret, err := hail.ParseSecret(x.value)
		if err != nil {
			return hail.Endpoint{}, feed.Invalid(x.name, "must be a webhook secret (whsec_..., at least 16 bytes)")
		}
		out.Secrets = append(out.Secrets, secret)
	}
	for _, t := range w.Events {
		if !slices.ContainsFunc(event.Types, func(known event.Type) bool { return known.Matches(t) }) {
			return hail.Endpoint{}, feed.Invalid("events", "must be event types of murmur, or a prefix such as post.*")
		}
	}
	return out, nil
}
