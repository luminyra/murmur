package murmur

import (
	"context"
	"log/slog"

	"github.com/luminyra/cask"
	"github.com/luminyra/ioc"
	"github.com/luminyra/murmur/internal/adapter/endpoints"
	"github.com/luminyra/murmur/internal/adapter/live"
	"github.com/luminyra/murmur/internal/adapter/persistence"
	"github.com/luminyra/murmur/internal/application/settings"
	"github.com/luminyra/obs/otelresil"
	"github.com/luminyra/resil"
	"github.com/luminyra/seal/safe"
	"github.com/luminyra/srv"
	"github.com/luminyra/wake"
	"github.com/luminyra/ward/sdk/go/apps"
	"github.com/luminyra/writ"
)

// registerSettings adds what the apps need: the use cases that change them in
// the database, and the settings in use.
func registerSettings(c *ioc.Container) {
	c.Provide(func(c *ioc.Container) (*safe.Keyring, error) {
		cfg := c.Need[Config]()
		keys, err := cfg.keyring()
		if err != nil {
			return nil, srv.UsageError(err)
		}
		return keys, nil
	})
	c.Provide(func(c *ioc.Container) (*endpoints.Endpoints, error) {
		return endpoints.New(c.Need[Config]().Webhooks.AllowNetworks)
	})
	c.Provide(func(c *ioc.Container) (*live.Settings, error) {
		rates := limits{store: c.Need[*resil.SQLCounterStore](), metrics: c.Need[*otelresil.Metrics](), timeout: c.Need[Options]().LimitTimeout, logger: c.Need[*slog.Logger]()}
		return live.New(live.Config{
			Source: c.Need[*persistence.Store]().Settings(), Secrets: c.Need[*safe.Keyring](), Open: c.Need[*endpoints.Endpoints]().Open,
			Limiter: rates.limiter, ConsoleApp: c.Need[Config]().Console.App, Logger: c.Need[*slog.Logger](),
		}), nil
	})
	c.Provide(func(c *ioc.Container) (*apps.Directory, error) {
		d := &apps.Directory{URL: c.Need[Config]().Auth.wardOrigin()}
		if id := c.Need[membership]().identity; id != nil {
			d.Client = id.HTTPClient("ward")
		}
		return d, nil
	})
	c.Provide(func(c *ioc.Container) (*settings.Service, error) {
		return &settings.Service{
			Store: c.Need[*persistence.Store]().Settings(), Secrets: c.Need[*safe.Keyring](), Endpoints: c.Need[*endpoints.Endpoints](),
			Ward: c.Need[*apps.Directory](), ConsoleApp: c.Need[Config]().Console.App, MaxSubscriptions: c.Need[Config]().Subscriptions.MaxPerUser, Changed: c.Need[*live.Settings]().Changed,
			Audit: c.Need[*wake.Recorder](), Layers: layers(c), Commit: writ.Transaction(c.Need[*cask.DB]()),
		}, nil
	})
}

// loadSettings seals again what an earlier key sealed, and reads the settings
// for the first time.
func loadSettings(ctx context.Context, store persistence.Settings, keys *safe.Keyring, use *live.Settings, logger *slog.Logger) error {
	sealed, lost, err := store.Reseal(ctx, keys)
	switch {
	case err != nil:
		return err
	case lost > 0:
		logger.ErrorContext(ctx, "stored secrets cannot be opened with the keys of [secrets]; put the key that sealed them in secrets.previous, or enter them again",
			slog.Int("count", lost))
	default:
		logger.InfoContext(ctx, "every stored secret is sealed with the current key")
	}
	if sealed > 0 {
		logger.InfoContext(ctx, "sealed the stored secrets with the current key", slog.Int("count", sealed))
	}
	return use.Refresh(ctx)
}
