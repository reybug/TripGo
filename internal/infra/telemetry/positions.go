package telemetry

import (
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

type Positions struct {
	meter                   metric.Meter
	saved, checks, requests metric.Int64Counter
	duration                metric.Float64Histogram
}

func NewPositions(provider metric.MeterProvider) (*Positions, error) {
	m := provider.Meter("tripgo.positions")
	saved, err := m.Int64Counter("tripgo.positions.saved")
	if err != nil {
		return nil, fmt.Errorf("saved counter: %w", err)
	}
	checks, err := m.Int64Counter("tripgo.stale_checks")
	if err != nil {
		return nil, fmt.Errorf("checks counter: %w", err)
	}
	requests, err := m.Int64Counter("tripgo.position_requests")
	if err != nil {
		return nil, fmt.Errorf("request counter: %w", err)
	}
	duration, err := m.Float64Histogram("tripgo.position_requests.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("request duration: %w", err)
	}
	return &Positions{meter: m, saved: saved, checks: checks, requests: requests, duration: duration}, nil
}
func (p *Positions) Saved(ctx context.Context) { p.saved.Add(ctx, 1) }
func (p *Positions) Check(ctx context.Context, result string) {
	p.checks.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

func (p *Positions) Request(ctx context.Context, result string, duration time.Duration) {
	attrs := metric.WithAttributes(attribute.String("result", result))
	p.requests.Add(ctx, 1, attrs)
	p.duration.Record(ctx, duration.Seconds(), attrs)
}

func (p *Positions) RegisterPool(size func() int, active func() int64) error {
	queue, err := p.meter.Int64ObservableGauge("tripgo.position_requests.queue.size")
	if err != nil {
		return fmt.Errorf("queue gauge: %w", err)
	}
	workers, err := p.meter.Int64ObservableGauge("tripgo.position_requests.workers.active")
	if err != nil {
		return fmt.Errorf("worker gauge: %w", err)
	}
	_, err = p.meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		o.ObserveInt64(queue, int64(size()))
		o.ObserveInt64(workers, active())
		return nil
	}, queue, workers)
	if err != nil {
		return fmt.Errorf("pool callback: %w", err)
	}
	return nil
}
