//go:build integration

package container

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	collectormetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	collectortraces "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/reybug/TripGo/internal/config"
	api "github.com/reybug/TripGo/internal/generated"
)

type collectorData struct {
	mu      sync.Mutex
	traces  []*collectortraces.ExportTraceServiceRequest
	metrics []*collectormetrics.ExportMetricsServiceRequest
}

func (c *collectorData) handle(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(400)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch r.URL.Path {
	case "/v1/traces":
		v := &collectortraces.ExportTraceServiceRequest{}
		if err = proto.Unmarshal(body, v); err == nil {
			c.traces = append(c.traces, v)
		}
	case "/v1/metrics":
		v := &collectormetrics.ExportMetricsServiceRequest{}
		if err = proto.Unmarshal(body, v); err == nil {
			c.metrics = append(c.metrics, v)
		}
	default:
		w.WriteHeader(404)
		return
	}
	if err != nil {
		w.WriteHeader(400)
		return
	}
	w.Header().Set("Content-Type", "application/x-protobuf")
	w.WriteHeader(200)
}

func isolatedURL(t *testing.T) (context.Context, string) {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Fatal("TEST_DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	name := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	identifier := pgx.Identifier{name}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+identifier); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", name)
	parsed.RawQuery = query.Encode()
	cfg, err := pgxpool.ParseConfig(parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDBFromPool(pool)
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("../../migrations"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Up(ctx)
	if e := db.Close(); e != nil {
		t.Error(e)
	}
	pool.Close()
	if err != nil {
		t.Fatal(err)
	}
	return ctx, parsed.String()
}

func TestTelemetryExport(t *testing.T) {
	ctx, dbURL := isolatedURL(t)
	data := &collectorData{}
	collector := httptest.NewServer(http.HandlerFunc(data.handle))
	defer collector.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	t.Setenv("OTEL_EXPORTER_OTLP_TIMEOUT", "100")
	t.Setenv("OTEL_METRIC_EXPORT_INTERVAL", "60000")
	cfg := config.Config{PositionCheckInterval: time.Minute, PositionStaleAfter: time.Minute, PositionWorkers: 2, PositionQueueSize: 10, PushRequestTimeout: time.Second, PushHTTPURL: collector.URL, HTTPAddr: "127.0.0.1:0", DatabaseURL: dbURL, ServiceName: "trip-service", ServiceVersion: "test", OTLPProtocol: "http/protobuf", Sampler: "always_on", MaxConns: 10, MinConns: 0, MaxConnLifetime: time.Minute, ConnectTimeout: time.Second, QueryTimeout: 5 * time.Second, ShutdownTimeout: time.Second, ReadTimeout: time.Second, ReadHeaderTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second}
	app, err := New(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := app.Shutdown(cleanup); err != nil {
			t.Error(err)
		}
	})
	server := httptest.NewServer(app.server.Handler)
	defer server.Close()
	body := map[string]any{"user_id": uuid.NewString(), "driver_id": uuid.NewString(), "start_point": map[string]float64{"latitude": 0, "longitude": 0}, "end_point": map[string]float64{"latitude": 0, "longitude": 0}, "price": 10}
	create := func() api.Trip {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/v1/trips", bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := server.Client().Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		var trip api.Trip
		if err = json.NewDecoder(response.Body).Decode(&trip); err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != 201 {
			t.Fatalf("create status %d", response.StatusCode)
		}
		return trip
	}
	trip := create()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/api/v1/trips/"+trip.Id.String()+"/finish", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	if err = response.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != 200 {
		t.Fatalf("finish status %d", response.StatusCode)
	}
	if err = app.providers.Traces.ForceFlush(ctx); err != nil {
		t.Fatal(err)
	}
	if err = app.providers.Metrics.ForceFlush(ctx); err != nil {
		t.Fatal(err)
	}
	checkExport(t, data)
	collector.Close()
	body["driver_id"] = uuid.NewString()
	if next := create(); next.Id == uuid.Nil {
		t.Fatal("collector outage prevented create")
	}
}

func checkExport(t *testing.T, data *collectorData) {
	t.Helper()
	data.mu.Lock()
	defer data.mu.Unlock()
	foundHTTP, foundDB := false, false
	for _, batch := range data.traces {
		for _, resource := range batch.ResourceSpans {
			for _, scope := range resource.ScopeSpans {
				for _, span := range scope.Spans {
					if span.Name == "POST /api/v1/trips" {
						foundHTTP = true
					}
					var collection, operation string
					for _, a := range span.Attributes {
						if a.Key == "db.collection.name" {
							collection = a.Value.GetStringValue()
						}
						if a.Key == "db.operation.name" {
							operation = a.Value.GetStringValue()
						}
					}
					if collection == "trips" && operation == "INSERT" && len(span.ParentSpanId) > 0 {
						foundDB = true
					}
				}
			}
		}
	}
	if !foundHTTP || !foundDB {
		t.Fatalf("HTTP=%v DB=%v", foundHTTP, foundDB)
	}
	names := map[string]bool{}
	for _, batch := range data.metrics {
		for _, resource := range batch.ResourceMetrics {
			for _, scope := range resource.ScopeMetrics {
				for _, metric := range scope.Metrics {
					names[metric.Name] = true
					if metric.Name == "db.client.operation.duration" {
						found := false
						for _, point := range metric.GetHistogram().DataPoints {
							for _, a := range point.Attributes {
								if a.Key == "db.collection.name" && a.Value.GetStringValue() == "trips" {
									found = true
								}
							}
						}
						if !found {
							t.Fatal("database metrics lack collection")
						}
					}
				}
			}
		}
	}
	for _, name := range []string{"http.server.request.duration", "http.server.active_requests", "db.client.operation.duration", "tripgo.trips.created", "tripgo.trips.completed", "tripgo.trips.active"} {
		if !names[name] {
			t.Fatalf("missing metric %s", name)
		}
	}
}
