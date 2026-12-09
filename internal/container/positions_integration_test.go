//go:build integration

package container

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/config"
	api "github.com/reybug/TripGo/internal/generated"
	pushapi "github.com/reybug/TripGo/internal/generated/push"
)

func positionRequest(t *testing.T, ctx context.Context, client *http.Client, method, address string, body any) (int, []byte) {
	t.Helper()
	var raw []byte
	var err error
	if body != nil {
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err = io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, raw
}

func TestPositionsHTTPAndPush(t *testing.T) {
	ctx, dbURL := isolatedURL(t)
	collector := httptest.NewServer(http.HandlerFunc((&collectorData{}).handle))
	defer collector.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)
	t.Setenv("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
	t.Setenv("OTEL_EXPORTER_OTLP_TIMEOUT", "100")
	received := make(chan pushapi.PushRequest, 20)
	push := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body pushapi.PushRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		select {
		case received <- body:
		default:
		}
		w.WriteHeader(202)
	}))
	defer push.Close()
	cfg := config.Config{
		PushTransport: "http", GRPCAddr: testAddress, Brokers: []string{"127.0.0.1:1"}, BrokerTimeout: time.Second, ConsumerWorkers: 1, ConsumerReconnectInterval: time.Second, ConsumerLagInterval: time.Second, EventsTopic: "trip.events.v1", CommandsTopic: "trip.commands.v1", DLQTopic: "trip.commands.v1.dlq", ConsumerGroup: "lab04-integration",
		PositionCheckInterval: 20 * time.Millisecond, PositionStaleAfter: 100 * time.Millisecond, PositionWorkers: 2, PositionQueueSize: 10, PushRequestTimeout: time.Second, PushHTTPURL: push.URL, HTTPAddr: testAddress, DatabaseURL: dbURL, ServiceName: "trip-service", ServiceVersion: "test", OTLPProtocol: "http/protobuf", Sampler: "always_on", MaxConns: 10, MaxConnLifetime: time.Minute, ConnectTimeout: time.Second, QueryTimeout: 5 * time.Second, ShutdownTimeout: 2 * time.Second, ReadTimeout: time.Second, ReadHeaderTimeout: time.Second, WriteTimeout: time.Second, IdleTimeout: time.Second,
	}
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
	input := api.TripData{UserId: uuid.New(), DriverId: uuid.New(), Price: 100}
	status, raw := positionRequest(t, ctx, server.Client(), http.MethodPost, server.URL+"/api/v1/trips", input)
	if status != 201 {
		t.Fatalf("create %d %s", status, raw)
	}
	var trip api.Trip
	if err = json.Unmarshal(raw, &trip); err != nil {
		t.Fatal(err)
	}
	select {
	case push := <-received:
		if push.Kind != pushapi.REQUESTPOSITION || push.RecipientId != input.DriverId || push.Data == nil || (*push.Data)["trip_id"] != trip.Id.String() {
			t.Fatalf("wrong push %+v", push)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stale trip not requested")
	}
	path := server.URL + "/api/v1/trips/" + trip.Id.String()
	fresh := time.Now().UTC().Add(30 * time.Second).Truncate(time.Microsecond)
	for _, at := range []time.Time{fresh, fresh.Add(-time.Minute)} {
		status, raw = positionRequest(t, ctx, server.Client(), http.MethodPost, path+"/positions", api.PositionData{Coordinates: api.Coordinates{Latitude: 59.93, Longitude: 30.33}, RecordedAt: at})
		if status != 201 {
			t.Fatalf("position %d %s", status, raw)
		}
	}
	status, raw = positionRequest(t, ctx, server.Client(), http.MethodGet, path, nil)
	if err = json.Unmarshal(raw, &trip); err != nil {
		t.Fatal(err)
	}
	if status != 200 || trip.LastPositionAt == nil || !trip.LastPositionAt.Equal(fresh) {
		t.Fatalf("last position %d %s", status, raw)
	}
	status, raw = positionRequest(t, ctx, server.Client(), http.MethodGet, path+"/positions", nil)
	var route api.TripPositionsResponse
	if err = json.Unmarshal(raw, &route); err != nil {
		t.Fatal(err)
	}
	if status != 200 || len(route.Positions) != 2 || !route.Positions[0].RecordedAt.Before(route.Positions[1].RecordedAt) {
		t.Fatalf("route %d %s", status, raw)
	}
	status, _ = positionRequest(t, ctx, server.Client(), http.MethodPost, path+"/positions", api.PositionData{RecordedAt: time.Now().Add(2 * time.Minute)})
	if status != 400 {
		t.Fatal("future accepted")
	}
	status, _ = positionRequest(t, ctx, server.Client(), http.MethodPost, path+"/finish", nil)
	if status != 200 {
		t.Fatal("finish failed")
	}
	status, _ = positionRequest(t, ctx, server.Client(), http.MethodPost, path+"/positions", api.PositionData{RecordedAt: time.Now()})
	if status != 409 {
		t.Fatal("completed trip accepted position")
	}
}
