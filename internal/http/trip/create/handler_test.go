package create_test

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
	"github.com/reybug/TripGo/internal/http/trip/create"
	"github.com/reybug/TripGo/internal/model"
)

const valid = `{"user_id":"5cb72c04-7650-45c9-a79b-bcdba0631e0c","driver_id":"8860b315-ec86-42eb-a17c-7c163d721ff5","start_point":{"latitude":0,"longitude":0},"end_point":{"latitude":0,"longitude":0},"price":0}`

func TestHandle(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{{nil, 201, ""}, {domain.ErrDriverBusy, 409, "driver_busy"}, {errors.New("secret SQL password"), 500, "internal_error"}} {
		ctrl := gomock.NewController(t)
		u := NewMockusecase(ctrl)
		id := uuid.New()
		u.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.Trip{ID: id, Status: domain.StatusActive}, tc.err)
		r := httptest.NewRequest(http.MethodPost, "/api/v1/trips", strings.NewReader(valid))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		create.New(u, spec.Components.Schemas["TripData"].Value, slog.New(slog.NewJSONHandler(io.Discard, nil))).Handle(w, r)
		if w.Code != tc.status {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if tc.code == "" {
			if w.Header().Get("Location") != "/api/v1/trips/"+id.String() {
				t.Fatal("missing Location")
			}
		} else {
			var problem api.Problem
			if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
				t.Fatal(err)
			}
			if problem.Code != tc.code || strings.Contains(w.Body.String(), "secret") {
				t.Fatalf("wrong problem %s", w.Body.String())
			}
		}
	}
}

func TestInvalidInput(t *testing.T) {
	spec, err := api.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	bodies := []string{"null", "{}", "{", valid + "{}", strings.Replace(valid, `"price":0`, `"price":-1`, 1), strings.Replace(valid, `"latitude":0`, `"latitude":91`, 1), strings.Replace(valid, `"longitude":0`, `"longitude":181`, 1), strings.Replace(valid, `"price":0`, `"extra":1,"price":0`, 1), strings.Replace(valid, `"latitude":0`, `"extra":1,"latitude":0`, 1), strings.Replace(valid, `"price":0`, `"price":null`, 1), strings.Replace(valid, `"price":0`, `"price":1.5`, 1), strings.Replace(valid, "5cb72c04-7650-45c9-a79b-bcdba0631e0c", "00000000-0000-0000-0000-000000000000", 1)}
	for _, body := range bodies {
		ctrl := gomock.NewController(t)
		u := NewMockusecase(ctrl)
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/trips", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		create.New(u, spec.Components.Schemas["TripData"].Value, slog.New(slog.NewJSONHandler(io.Discard, nil))).Handle(w, r)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "invalid_request") {
			t.Fatalf("body %s gave %d %s", body, w.Code, w.Body.String())
		}
	}
}
