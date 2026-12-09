package tripevents_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/reybug/TripGo/internal/model"
	"github.com/reybug/TripGo/internal/producer/tripevents"
)

func TestEvent(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[fail], func(t *testing.T) {
			ctrl := gomock.NewController(t)
			sender := NewMockpublisher(ctrl)
			observer := NewMockobserver(ctrl)
			now := time.Now().UTC()
			trip := model.Trip{ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(), Price: 1450, StartedAt: now, FinishedAt: &now}
			var sendError error
			result := "ok"
			if fail {
				sendError = errors.New("broker unavailable")
				result = "error"
			}
			sender.EXPECT().Publish(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, m model.Message) error {
				var e tripevents.Event
				if err := json.Unmarshal(m.Value, &e); err != nil {
					t.Fatal(err)
				}
				if m.Topic != "trip.events.v1" || string(m.Key) != trip.ID.String() || e.EventID == uuid.Nil || e.TripID != trip.ID || e.UserID != trip.UserID || e.DriverID != trip.DriverID || e.Price != trip.Price || !e.FinishedAt.Equal(now) || e.OccurredAt.IsZero() {
					t.Fatalf("event %+v", e)
				}
				headers := map[string]string{}
				for _, h := range m.Headers {
					headers[h.Key] = string(h.Value)
				}
				if headers["event_type"] != "trip.completed" || headers["event_id"] != e.EventID.String() || headers["content-type"] != "application/json" {
					t.Fatal(headers)
				}
				return sendError
			})
			observer.EXPECT().Published(gomock.Any(), result)
			err := tripevents.New(sender, observer, slog.New(slog.NewJSONHandler(io.Discard, nil)), "trip.events.v1").Completed(context.Background(), trip)
			if !errors.Is(err, sendError) {
				t.Fatalf("%v", err)
			}
		})
	}
}
