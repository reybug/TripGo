package server_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"go.uber.org/mock/gomock"

	api "github.com/reybug/TripGo/internal/generated"
	"github.com/reybug/TripGo/internal/http/server"
)

func TestProbes(t *testing.T) {
	for _, unavailable := range []bool{false, true} {
		ctrl := gomock.NewController(t)
		db := NewMockreadiness(ctrl)
		var err error
		status := 200
		if unavailable {
			err = errors.New("database unavailable")
			status = 503
		}
		db.EXPECT().Ping(gomock.Any()).DoAndReturn(func(ctx context.Context) error {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("missing ping timeout")
			}
			return err
		})
		adapter := server.New(nil, nil, nil, db, time.Second, slog.New(slog.NewJSONHandler(io.Discard, nil)))
		health := httptest.NewRecorder()
		adapter.Health(health, httptest.NewRequest(http.MethodGet, "/health", nil))
		if health.Code != 200 || !strings.Contains(health.Body.String(), `"ok"`) {
			t.Fatal("health must ignore database state")
		}
		ready := httptest.NewRecorder()
		adapter.Ready(ready, httptest.NewRequest(http.MethodGet, "/ready", nil))
		if ready.Code != status || ready.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("%d %s", ready.Code, ready.Body.String())
		}
	}
}

func TestInvalidPathID(t *testing.T) {
	adapter := server.New(nil, nil, nil, nil, time.Second, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	router := chi.NewRouter()
	api.HandlerWithOptions(adapter, api.ChiServerOptions{BaseRouter: router, ErrorHandlerFunc: adapter.Invalid})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/trips/not-a-uuid", nil))
	if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_request") {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
}
