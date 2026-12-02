package listpositions_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	api "github.com/reybug/TripGo/internal/generated"
	"github.com/reybug/TripGo/internal/http/trip/listpositions"
	"github.com/reybug/TripGo/internal/model"
)

func TestHandle(t *testing.T) {
	for _, empty := range []bool{false, true} {
		ctrl := gomock.NewController(t)
		u := NewMockusecase(ctrl)
		id := uuid.New()
		values := []model.Position{{ID: 1, TripID: id}}
		if empty {
			values = nil
		}
		u.EXPECT().Execute(gomock.Any(), id).Return(values, nil)
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/positions", nil)
		listpositions.New(u, slog.New(slog.NewJSONHandler(io.Discard, nil))).Handle(w, r, id)
		var body api.TripPositionsResponse
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if w.Code != 200 || body.Positions == nil || len(body.Positions) != len(values) {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
}
