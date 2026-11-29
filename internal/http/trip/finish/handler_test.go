package finish_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	api "github.com/reybug/TripGo/internal/generated"
	"github.com/reybug/TripGo/internal/http/trip/finish"
	"github.com/reybug/TripGo/internal/model"
)

func TestHandle(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{{nil, 200, ""}, {domain.ErrTripNotFound, 404, "trip_not_found"}, {domain.ErrTripCompleted, 409, "trip_completed"}, {errors.New("private SQL password"), 500, "internal_error"}} {
		ctrl := gomock.NewController(t)
		u := NewMockusecase(ctrl)
		id := uuid.New()
		u.EXPECT().Execute(gomock.Any(), id).Return(model.Trip{ID: id, Status: domain.StatusActive}, tc.err)
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/trips/"+id.String(), nil)
		finish.New(u, slog.New(slog.NewJSONHandler(io.Discard, nil))).Handle(w, r, id)
		if w.Code != tc.status {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if tc.code != "" {
			var problem api.Problem
			if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
				t.Fatal(err)
			}
			if problem.Code != tc.code || w.Header().Get("Content-Type") != "application/problem+json" || strings.Contains(w.Body.String(), "private SQL") {
				t.Fatalf("wrong error %s", w.Body.String())
			}
		} else {
			var result api.Trip
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Id != id {
				t.Fatal("wrong trip")
			}
		}
	}
}
