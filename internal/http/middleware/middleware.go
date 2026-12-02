package middleware

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"github.com/reybug/TripGo/internal/http/response"
)

type (
	stateKey     struct{}
	requestState struct {
		route  string
		writer *buffer
		ctx    context.Context
	}
)

type buffer struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (b *buffer) Header() http.Header { return b.header }
func (b *buffer) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

func (b *buffer) Write(data []byte) (int, error) {
	if b.status == 0 {
		b.status = 200
	}
	return b.body.Write(data)
}

func (b *buffer) code() int {
	if b.status == 0 {
		return 200
	}
	return b.status
}

type Metrics struct {
	duration metric.Float64Histogram
	active   metric.Int64UpDownCounter
}

func NewMetrics(mp metric.MeterProvider) (*Metrics, error) {
	meter := mp.Meter("tripgo.http")
	duration, err := meter.Float64Histogram("http.server.request.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("HTTP duration: %w", err)
	}
	active, err := meter.Int64UpDownCounter("http.server.active_requests", metric.WithUnit("{request}"))
	if err != nil {
		return nil, fmt.Errorf("HTTP active requests: %w", err)
	}
	return &Metrics{duration: duration, active: active}, nil
}

func Wrap(router *chi.Mux, logger *slog.Logger, tp trace.TracerProvider, metrics *Metrics) http.Handler {
	inner := metrics.wrap(router)
	inner = logging(inner, logger)
	inner = otelhttp.NewHandler(inner, "HTTP", otelhttp.WithTracerProvider(tp), otelhttp.WithMeterProvider(noop.NewMeterProvider()), otelhttp.WithPropagators(propagation.TraceContext{}), otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
		return r.Method + " " + r.Context().Value(stateKey{}).(*requestState).route
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		routeContext := chi.NewRouteContext()
		route := "unmatched"
		if router.Match(routeContext, r.Method, r.URL.Path) {
			route = routeContext.RoutePattern()
		}
		writer := &buffer{header: make(http.Header)}
		state := &requestState{route: route, writer: writer, ctx: r.Context()}
		r = r.WithContext(context.WithValue(r.Context(), stateKey{}, state))
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					writer.body.Reset()
					writer.header = make(http.Header)
					writer.status = 0
					response.Error(writer, r.WithContext(state.ctx), fmt.Errorf("handler panic: %v\n%s", recovered, debug.Stack()), logger)
				}
			}()
			inner.ServeHTTP(writer, r)
		}()
		for key, values := range writer.header {
			w.Header()[key] = values
		}
		w.WriteHeader(writer.code())
		if _, err := w.Write(writer.body.Bytes()); err != nil {
			logger.ErrorContext(state.ctx, "flush response", "error", err)
		}
	})
}

func logging(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := r.Context().Value(stateKey{}).(*requestState)
		state.ctx = r.Context()
		trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("http.route", state.route))
		started := time.Now()
		defer func() {
			level := slog.LevelInfo
			if state.writer.code() >= 500 {
				level = slog.LevelError
			}
			logger.Log(r.Context(), level, "request handled", "method", r.Method, "route", state.route, "status", state.writer.code(), "duration_ms", float64(time.Since(started))/float64(time.Millisecond))
		}()
		next.ServeHTTP(w, r)
	})
}

func (m *Metrics) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := r.Context().Value(stateKey{}).(*requestState)
		attrs := []attribute.KeyValue{attribute.String("http.request.method", r.Method), attribute.String("http.route", state.route)}
		m.active.Add(r.Context(), 1, metric.WithAttributes(attrs...))
		started := time.Now()
		defer func() {
			recovered := recover()
			if recovered != nil {
				state.writer.status = 500
				span := trace.SpanFromContext(r.Context())
				span.SetStatus(codes.Error, "panic")
				span.RecordError(fmt.Errorf("handler panic: %v", recovered))
				span.SetAttributes(attribute.String("error.type", "panic"))
			}
			m.active.Add(r.Context(), -1, metric.WithAttributes(attrs...))
			attrs = append(attrs, attribute.Int("http.response.status_code", state.writer.code()))
			m.duration.Record(r.Context(), time.Since(started).Seconds(), metric.WithAttributes(attrs...))
			if recovered != nil {
				panic(recovered)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
