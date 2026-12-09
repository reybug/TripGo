package tripevents

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type Event struct {
	EventID    uuid.UUID  `json:"event_id"`
	EventType  string     `json:"event_type"`
	TripID     uuid.UUID  `json:"trip_id"`
	UserID     uuid.UUID  `json:"user_id"`
	DriverID   uuid.UUID  `json:"driver_id"`
	Price      int64      `json:"price"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
	OccurredAt time.Time  `json:"occurred_at"`
}
type Producer struct {
	sender   publisher
	observer observer
	logger   *slog.Logger
	topic    string
}

func New(p publisher, o observer, l *slog.Logger, topic string) *Producer {
	return &Producer{sender: p, observer: o, logger: l, topic: topic}
}

func (p *Producer) Completed(ctx context.Context, t model.Trip) error {
	event := Event{EventID: uuid.New(), EventType: "trip.completed", TripID: t.ID, UserID: t.UserID, DriverID: t.DriverID, Price: t.Price, StartedAt: t.StartedAt.UTC(), FinishedAt: t.FinishedAt, OccurredAt: time.Now().UTC()}
	body, err := json.Marshal(event)
	if err == nil {
		err = p.sender.Publish(ctx, model.Message{Topic: p.topic, Key: []byte(t.ID.String()), Value: body, Headers: []model.Header{{Key: "event_type", Value: []byte(event.EventType)}, {Key: "event_id", Value: []byte(event.EventID.String())}, {Key: "content-type", Value: []byte("application/json")}}})
	}
	result := "ok"
	if err != nil {
		result = "error"
		p.logger.ErrorContext(ctx, "trip event publication failed", "trip_id", t.ID, "event_id", event.EventID, "error", err)
	}
	p.observer.Published(ctx, result)
	return err
}
