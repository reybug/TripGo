package telemetry

import (
	"context"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"google.golang.org/grpc/status"
)

type RPC struct{ duration metric.Float64Histogram }

func NewRPC(mp metric.MeterProvider, side string) (*RPC, error) {
	h, err := mp.Meter("tripgo.rpc").Float64Histogram("rpc."+side+".duration", metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}
	return &RPC{duration: h}, nil
}

func (r *RPC) Observe(ctx context.Context, method string, err error, d time.Duration) {
	r.duration.Record(ctx, d.Seconds(), metric.WithAttributes(attribute.String("rpc.method", method), attribute.String("rpc.grpc.status_code", status.Code(err).String())))
}
