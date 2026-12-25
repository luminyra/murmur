package murmur

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/luminyra/cask"
	"github.com/luminyra/ioc"
	"github.com/luminyra/murmur/internal/adapter/persistence"
	"github.com/luminyra/murmur/internal/application/feeds"
	"github.com/luminyra/obs/telemetry"
	"github.com/luminyra/sl"
	"github.com/luminyra/srv"
	"github.com/luminyra/ward/sdk/leavers"
)

// DeleteUsers looks for the users and machines of an app whom ward deleted
// without murmur hearing of it, and with -yes deletes what murmur keeps of
// them, as the event would have. args are what follows "murmur user delete":
// APP [ID...] [-yes] and the flags of the configuration.
func DeleteUsers(ctx context.Context, args []string, o Options, stdout io.Writer) (err error) {
	app, ids, yes, flags, err := leavers.Args(args)
	if err != nil {
		return srv.UsageError(fmt.Errorf("murmur user delete: %w", err))
	}
	out := o.Log
	if out == nil {
		out = os.Stderr
	}
	live, err := WatchConfig(flags, o.Lookup, out)
	if err != nil {
		return err
	}
	cfg := *live.Get()
	if !slices.Contains(cfg.AppIDs(), app) {
		return srv.UsageError(fmt.Errorf("murmur serves no app %q: name one of apps", app))
	}
	key := cfg.Ward.SecretKeys[app]
	if key == "" {
		return srv.UsageError(fmt.Errorf("asking ward who is still there takes ward.secret_keys.%s", app))
	}
	// The report is for the operator; the log keeps to what goes wrong.
	cfg.Log.Level = slog.LevelWarn
	logger := sl.New(out, cfg.Log, telemetry.LogMiddleware())
	slog.SetDefault(logger)
	c := ioc.New()
	Register(c, live, o, logger)
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		err = errors.Join(err, c.Close(ctx))
	}()
	db, err := c.Resolve[*cask.DB]()
	if err != nil {
		return err
	}
	store := persistence.New(db)
	service, err := c.Resolve[*feeds.Service]()
	if err != nil {
		return err
	}
	place, err := c.Resolve[membership]()
	if err != nil {
		return err
	}
	ward, client := cfg.Auth.wardOrigin(), (*http.Client)(nil)
	if place.identity != nil {
		client = place.identity.HTTPClient("ward")
	}
	err = leavers.Sweep{
		Ward: ward, App: app, Key: key, Client: client, IDs: ids, Yes: yes, Out: stdout,
		Known: func(ctx context.Context) ([]string, error) { return store.Users(ctx, app) },
		Describe: func(ctx context.Context, id string) (string, error) {
			kept, err := store.Kept(ctx, feeds.User{App: app, ID: id})
			if err == nil && kept == (feeds.Kept{}) {
				err = leavers.ErrUnknown
			}
			return keptWords(kept), err
		},
		Delete: func(ctx context.Context, id string) (string, error) {
			u := feeds.User{App: app, ID: id}
			kept, err := store.Kept(ctx, u)
			if err != nil {
				return "", err
			}
			// From here on they do nothing more, and the murmur that serves
			// deletes the rest in the background, as after the event.
			return keptWords(kept) + ", in the background", service.UserDeleted(ctx, u)
		},
	}.Run(ctx)
	if errors.Is(err, leavers.ErrUsage) {
		return srv.UsageError(err)
	}
	return err
}

const wellKnownKeys = "/.well-known/jwks.json"

// wardOrigin returns where ward serves HTTP: beside the keys at jwks_url,
// which is how murmur reaches ward when the issuer is not reachable from it,
// else at the issuer.
func (a Auth) wardOrigin() string {
	if origin, ok := strings.CutSuffix(a.JWKSURL, wellKnownKeys); ok {
		return origin
	}
	return a.Issuer
}

func keptWords(k feeds.Kept) string {
	return words(amount{k.Posts, "post", "posts"}, amount{k.Comments, "comment", "comments"}, amount{k.Reactions, "reaction", "reactions"},
		amount{k.Subscriptions, "subscription", "subscriptions"}, amount{k.Memberships, "membership", "memberships"},
		amount{k.Pairs, "hidden pair", "hidden pairs"}, amount{k.Reports, "report they made", "reports they made"}, amount{k.Cases, "case about them", "cases about them"})
}

// words says what is kept of a user, or was deleted.
func words(parts ...amount) string {
	var out []string
	for _, p := range parts {
		switch {
		case p.n == 1:
			out = append(out, "1 "+p.one)
		case p.n > 1:
			out = append(out, fmt.Sprintf("%d %s", p.n, p.many))
		}
	}
	return cmp.Or(strings.Join(out, ", "), "nothing")
}

type amount struct {
	n         int
	one, many string
}
