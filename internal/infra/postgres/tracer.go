package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
)

type Tracer struct {
	*otelpgx.Tracer
	duration metric.Float64Histogram
}
type (
	queryKey  struct{}
	queryInfo struct {
		start                 time.Time
		operation, collection string
	}
)

func NewTracer(tp trace.TracerProvider, mp metric.MeterProvider) (*Tracer, error) {
	duration, err := mp.Meter("tripgo.postgres").Float64Histogram("db.client.operation.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("database duration: %w", err)
	}
	return &Tracer{Tracer: otelpgx.NewTracer(otelpgx.WithTracerProvider(tp), otelpgx.WithMeterProvider(noop.NewMeterProvider()), otelpgx.WithDisableConnectionDetailsInAttributes(), otelpgx.WithDisableSQLStatementInAttributes(), otelpgx.WithDisableAcquireTracer()), duration: duration}, nil
}

func (t *Tracer) TraceQueryStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	info := queryInfo{start: time.Now(), operation: "OTHER", collection: "none"}
	words := strings.Fields(data.SQL)
	if len(words) > 0 {
		info.operation = strings.ToUpper(words[0])
	}
	for i, word := range words {
		if i+1 < len(words) && (strings.EqualFold(word, "FROM") || strings.EqualFold(word, "INTO") || strings.EqualFold(word, "UPDATE")) {
			table := strings.Trim(words[i+1], "\";")
			if table == "trips" || table == "trip_status_history" {
				info.collection = table
			}
		}
	}
	ctx = t.Tracer.TraceQueryStart(ctx, conn, data)
	trace.SpanFromContext(ctx).SetAttributes(attribute.String("db.operation.name", info.operation), attribute.String("db.collection.name", info.collection))
	return context.WithValue(ctx, queryKey{}, info)
}

func (t *Tracer) TraceQueryEnd(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryEndData) {
	info, ok := ctx.Value(queryKey{}).(queryInfo)
	if ok {
		errorType := ""
		if data.Err != nil {
			errorType = fmt.Sprintf("%T", data.Err)
			span := trace.SpanFromContext(ctx)
			span.SetStatus(codes.Error, "database operation failed")
			span.SetAttributes(attribute.String("error.type", errorType))
		}
		t.duration.Record(ctx, time.Since(info.start).Seconds(), metric.WithAttributes(attribute.String("db.operation.name", info.operation), attribute.String("db.collection.name", info.collection), attribute.String("error.type", errorType)))
	}
	t.Tracer.TraceQueryEnd(ctx, conn, data)
}
