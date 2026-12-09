package telemetry

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type Events struct {
	published, consumed metric.Int64Counter
	duration            metric.Float64Histogram
	lag                 metric.Int64Gauge
}

func NewEvents(mp metric.MeterProvider) (*Events, error) {
	m := mp.Meter("tripgo.events")
	v := &Events{}
	var err error
	if v.published, err = m.Int64Counter("tripgo.events.published"); err != nil {
		return nil, err
	}
	if v.consumed, err = m.Int64Counter("tripgo.commands.consumed"); err != nil {
		return nil, err
	}
	if v.duration, err = m.Float64Histogram("messaging.publish.duration", metric.WithUnit("s")); err != nil {
		return nil, err
	}
	if v.lag, err = m.Int64Gauge("tripgo.consumer.lag"); err != nil {
		return nil, err
	}
	return v, nil
}

func (e *Events) Published(ctx context.Context, result string) {
	e.published.Add(ctx, 1, metric.WithAttributes(attribute.String("event_type", "trip.completed"), attribute.String("result", result)))
}

func (e *Events) Consumed(ctx context.Context, result string) {
	e.consumed.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

func (e *Events) Publish(ctx context.Context, topic string, d time.Duration) {
	e.duration.Record(ctx, d.Seconds(), metric.WithAttributes(attribute.String("messaging.destination.name", topic)))
}
func (e *Events) Lag(ctx context.Context, n int64) { e.lag.Record(ctx, n) }
