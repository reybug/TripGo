package saveposition_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	api "github.com/reybug/TripGo/internal/generated"
	"github.com/reybug/TripGo/internal/http/trip/saveposition"
	"github.com/reybug/TripGo/internal/model"
)

const valid = `{"coordinates":{"latitude":59.93,"longitude":30.33},"recorded_at":"2026-11-30T10:00:00Z"}`

func TestHandle(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{{nil, 201, ""}, {domain.ErrTripNotFound, 404, "trip_not_found"}, {domain.ErrTripCompleted, 409, "trip_completed"}, {&domain.ValidationError{Field: "recorded_at", Message: "future"}, 400, "invalid_request"}, {errors.New("private SQL"), 500, "internal_error"}} {
		ctrl := gomock.NewController(t)
		u := NewMockusecase(ctrl)
		id := uuid.New()
		u.EXPECT().Execute(gomock.Any(), id, gomock.Any()).Return(model.Position{ID: 42, TripID: id, RecordedAt: time.Now().UTC()}, tc.err)
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/trips/"+id.String()+"/positions", strings.NewReader(valid))
		r.Header.Set("Content-Type", "application/json")
		saveposition.New(u, spec.Components.Schemas["PositionData"].Value, slog.New(slog.NewJSONHandler(io.Discard, nil))).Handle(w, r, id)
		if w.Code != tc.status {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if tc.code != "" {
			var problem api.Problem
			if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
				t.Fatal(err)
			}
			if problem.Code != tc.code || strings.Contains(w.Body.String(), "private SQL") {
				t.Fatal(w.Body.String())
			}
		} else {
			var point api.TripPosition
			if err := json.Unmarshal(w.Body.Bytes(), &point); err != nil {
				t.Fatal(err)
			}
			if point.Id != 42 || point.TripId != id {
				t.Fatalf("wrong position %+v", point)
			}
		}
	}
}

func TestInvalidBody(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"null", "{}", "{", strings.Replace(valid, "59.93", "91", 1), strings.Replace(valid, "30.33", "181", 1), strings.Replace(valid, `"latitude":59.93`, `"extra":0,"latitude":59.93`, 1), strings.Replace(valid, "2026-11-30T10:00:00Z", "not-a-time", 1), valid + "{}"} {
		ctrl := gomock.NewController(t)
		u := NewMockusecase(ctrl)
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/positions", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		saveposition.New(u, spec.Components.Schemas["PositionData"].Value, slog.New(slog.NewJSONHandler(io.Discard, nil))).Handle(w, r, uuid.New())
		if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_request") {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
}
