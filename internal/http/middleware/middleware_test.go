package middleware_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/reybug/TripGo/internal/http/middleware"
)

func TestMiddleware(t *testing.T) {
	for _, panics := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "panic"}[panics], func(t *testing.T) {
			ctx := context.Background()
			exporter := tracetest.NewInMemoryExporter()
			tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
			reader := sdkmetric.NewManualReader()
			mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
			t.Cleanup(func() {
				if err := tp.Shutdown(ctx); err != nil {
					t.Error(err)
				}
				if err := mp.Shutdown(ctx); err != nil {
					t.Error(err)
				}
			})
			metrics, err := middleware.NewMetrics(mp)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&out, nil))
			router := chi.NewRouter()
			router.Get("/api/v1/trips/{tripId}", func(w http.ResponseWriter, _ *http.Request) {
				if panics {
					panic("test panic")
				}
				w.WriteHeader(http.StatusOK)
			})
			handler := middleware.Wrap(router, logger, tp, metrics)
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, "/api/v1/trips/12345", nil)
			r.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
			handler.ServeHTTP(w, r)
			want := 200
			if panics {
				want = 500
			}
			if w.Code != want {
				t.Fatalf("status %d", w.Code)
			}
			if panics && (!strings.Contains(w.Body.String(), "internal_error") || strings.Contains(w.Body.String(), "test panic")) {
				t.Fatalf("panic response: %s", w.Body.String())
			}
			count := 0
			for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
				var entry map[string]any
				if err := json.Unmarshal(line, &entry); err != nil {
					t.Fatal(err)
				}
				if entry["msg"] == "request handled" {
					count++
					if entry["route"] != "/api/v1/trips/{tripId}" || entry["status"] != float64(want) {
						t.Fatalf("bad log %+v", entry)
					}
				}
			}
			if count != 1 {
				t.Fatalf("request logs %d", count)
			}
			spans := exporter.GetSpans()
			if len(spans) != 1 || spans[0].Name != "GET /api/v1/trips/{tripId}" || spans[0].SpanContext.TraceID().String() != "4bf92f3577b34da6a3ce929d0e0e4736" {
				t.Fatalf("spans %+v", spans)
			}
			if panics && spans[0].Status.Code != codes.Error {
				t.Fatal("panic not marked")
			}
			checkMetrics(t, ctx, reader, want)
		})
	}
}

func checkMetrics(t *testing.T, ctx context.Context, reader *sdkmetric.ManualReader, want int) {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &data); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name == "http.server.request.duration" {
				histogram, ok := m.Data.(metricdata.Histogram[float64])
				if !ok || len(histogram.DataPoints) != 1 {
					t.Fatal("missing duration")
				}
				point := histogram.DataPoints[0]
				route, _ := point.Attributes.Value(attribute.Key("http.route"))
				status, _ := point.Attributes.Value(attribute.Key("http.response.status_code"))
				if point.Count != 1 || route.AsString() != "/api/v1/trips/{tripId}" || status.AsInt64() != int64(want) {
					t.Fatalf("bad point %+v", point)
				}
				found = true
			}
			if m.Name == "http.server.active_requests" {
				sum, ok := m.Data.(metricdata.Sum[int64])
				if !ok {
					t.Fatal("wrong active instrument")
				}
				for _, point := range sum.DataPoints {
					if point.Value != 0 {
						t.Fatal("active counter not balanced")
					}
				}
			}
		}
	}
	if !found {
		t.Fatal("duration missing")
	}
}
