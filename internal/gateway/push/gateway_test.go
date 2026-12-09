package push_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/reybug/TripGo/internal/gateway/push"
	api "github.com/reybug/TripGo/internal/generated/push"
	"github.com/reybug/TripGo/internal/model"
)

func TestGateway(t *testing.T) {
	for _, status := range []int{202, 400, 429, 503} {
		var calls atomic.Int64
		trip := model.StaleTrip{TripID: uuid.New(), DriverID: uuid.New()}
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			var body api.PushRequest
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if r.Method != http.MethodPost || r.URL.Path != "/api/v1/push" || body.RequestId == "" || body.Kind != api.REQUESTPOSITION || body.RecipientId != trip.DriverID || body.Data == nil || (*body.Data)["trip_id"] != trip.TripID.String() {
				t.Error("wrong push request")
			}
			w.WriteHeader(status)
		}))
		gateway, err := push.NewHTTP(server.URL, time.Second, time.Minute, noop.NewTracerProvider())
		if err != nil {
			t.Fatal(err)
		}
		err = gateway.RequestPosition(context.Background(), trip)
		if status == 202 {
			if err != nil {
				t.Fatal(err)
			}
		} else {
			var responseErr *push.HTTPError
			if !errors.As(err, &responseErr) || responseErr.Status != status {
				t.Fatalf("wrong HTTP error %v", err)
			}
		}
		if calls.Load() != 1 {
			t.Fatal("unexpected retry")
		}
		gateway.Close()
		server.Close()
	}
}

func TestTransportError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Close()
	gateway, err := push.NewHTTP(server.URL, time.Second, time.Minute, noop.NewTracerProvider())
	if err != nil {
		t.Fatal(err)
	}
	defer gateway.Close()
	var transport *push.TransportError
	if err = gateway.RequestPosition(context.Background(), model.StaleTrip{TripID: uuid.New(), DriverID: uuid.New()}); !errors.As(err, &transport) {
		t.Fatal(err)
	}
}
