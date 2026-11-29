package telemetry

import (
	"context"
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel/metric"
)

type Business struct {
	logger             *slog.Logger
	meter              metric.Meter
	created, completed metric.Int64Counter
}

func NewBusiness(provider metric.MeterProvider, logger *slog.Logger) (*Business, error) {
	meter := provider.Meter("tripgo.business")
	created, err := meter.Int64Counter("tripgo.trips.created", metric.WithUnit("{trip}"))
	if err != nil {
		return nil, fmt.Errorf("created counter: %w", err)
	}
	completed, err := meter.Int64Counter("tripgo.trips.completed", metric.WithUnit("{trip}"))
	if err != nil {
		return nil, fmt.Errorf("completed counter: %w", err)
	}
	return &Business{logger: logger, meter: meter, created: created, completed: completed}, nil
}
func (b *Business) Created(ctx context.Context)   { b.created.Add(ctx, 1) }
func (b *Business) Completed(ctx context.Context) { b.completed.Add(ctx, 1) }

func (b *Business) RegisterActive(count func(context.Context) (int64, error)) error {
	gauge, err := b.meter.Int64ObservableGauge("tripgo.trips.active", metric.WithUnit("{trip}"))
	if err != nil {
		return fmt.Errorf("active gauge: %w", err)
	}
	_, err = b.meter.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		n, err := count(ctx)
		if err != nil {
			b.logger.WarnContext(ctx, "active trip observation failed", "error", err)
			return nil
		}
		o.ObserveInt64(gauge, n)
		return nil
	}, gauge)
	if err != nil {
		return fmt.Errorf("register active gauge: %w", err)
	}
	return nil
}
