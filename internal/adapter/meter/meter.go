// Package meter holds murmur's metrics: what happened, by app and type of
// event, and what came of the backends' changes. Every label takes its
// values from the configuration or a fixed set, never from a caller.
package meter

import (
	"context"

	"github.com/luminyra/murmur/internal/domain/feed"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
)

// scope names murmur's meter.
const scope = "github.com/luminyra/murmur"

// Metrics records murmur's metrics.
type Metrics struct{ events, changes metric.Int64Counter }

// New registers the instruments with mp, nil for none.
func New(mp metric.MeterProvider) *Metrics {
	if mp == nil {
		mp = noop.NewMeterProvider()
	}
	meter, m := mp.Meter(scope), &Metrics{}
	m.events, _ = meter.Int64Counter("murmur.events",
		metric.WithDescription("Posts and comments created and deleted, and first reactions, by app and type of event."))
	m.changes, _ = meter.Int64Counter("murmur.changes",
		metric.WithDescription("Changes that backends sent of audiences, memberships, hidden pairs and subscriptions, by kind and outcome."))
	return m
}

// Raised counts an event of app that was committed.
func (m *Metrics) Raised(ctx context.Context, app, name string) {
	m.events.Add(ctx, 1, metric.WithAttributes(attribute.String("app", app), attribute.String("type", name)))
}

// Changed implements feeds.Meter.
func (m *Metrics) Changed(ctx context.Context, kind string, o feed.Outcome) {
	m.changes.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", kind), attribute.String("outcome", o.String())))
}
