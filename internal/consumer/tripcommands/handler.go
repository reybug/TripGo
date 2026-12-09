package tripcommands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/google/uuid"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	"github.com/reybug/TripGo/internal/model"
)

type point struct {
	Latitude  *float64 `json:"latitude"`
	Longitude *float64 `json:"longitude"`
}
type Command struct {
	CommandID  uuid.UUID `json:"command_id"`
	UserID     uuid.UUID `json:"user_id"`
	DriverID   uuid.UUID `json:"driver_id"`
	StartPoint *point    `json:"start_point"`
	EndPoint   *point    `json:"end_point"`
	Price      *int64    `json:"price"`
	IssuedAt   time.Time `json:"issued_at"`
}

func Decode(raw, key []byte) (uuid.UUID, model.CreateTrip, error) {
	var c Command
	if err := json.Unmarshal(raw, &c); err != nil {
		return uuid.Nil, model.CreateTrip{}, fmt.Errorf("invalid command JSON: %w", err)
	}
	if c.CommandID == uuid.Nil || c.IssuedAt.IsZero() || c.Price == nil || c.StartPoint == nil || c.EndPoint == nil {
		return uuid.Nil, model.CreateTrip{}, errors.New("missing command fields")
	}
	if c.StartPoint.Latitude == nil || c.StartPoint.Longitude == nil || c.EndPoint.Latitude == nil || c.EndPoint.Longitude == nil {
		return uuid.Nil, model.CreateTrip{}, errors.New("missing point fields")
	}
	if string(key) != c.DriverID.String() {
		return uuid.Nil, model.CreateTrip{}, errors.New("command key must equal driver_id")
	}
	d := model.CreateTrip{UserID: c.UserID, DriverID: c.DriverID, StartPoint: domain.Coordinates{Latitude: *c.StartPoint.Latitude, Longitude: *c.StartPoint.Longitude}, EndPoint: domain.Coordinates{Latitude: *c.EndPoint.Latitude, Longitude: *c.EndPoint.Longitude}, Price: *c.Price}
	if err := d.Validate(); err != nil {
		return uuid.Nil, model.CreateTrip{}, err
	}
	return c.CommandID, d, nil
}

type Handler struct {
	create   creator
	sender   publisher
	observer observer
	logger   *slog.Logger
	dlq      string
}

func New(c creator, p publisher, o observer, l *slog.Logger, dlq string) *Handler {
	return &Handler{create: c, sender: p, observer: o, logger: l, dlq: dlq}
}

func (h *Handler) Handle(ctx context.Context, m model.Message) error {
	id, data, err := Decode(m.Value, m.Key)
	reason := "validation"
	if err == nil {
		var duplicate bool
		duplicate, err = h.create.Execute(ctx, id, data)
		if err == nil {
			result := "ok"
			if duplicate {
				result = "duplicate"
			}
			h.observer.Consumed(ctx, result)
			return nil
		}
		reason = "processing"
	}
	return h.deadLetter(ctx, m, reason, err)
}

func (h *Handler) deadLetter(ctx context.Context, m model.Message, reason string, cause error) error {
	headers := make([]model.Header, 0, len(m.Headers)+6)
	for _, header := range m.Headers {
		headers = append(headers, model.Header{Key: header.Key, Value: append([]byte(nil), header.Value...)})
	}
	headers = append(headers, []model.Header{
		{Key: "dlq.reason", Value: []byte(reason)},
		{Key: "dlq.error", Value: []byte(cause.Error())},
		{Key: "dlq.original_topic", Value: []byte(m.Topic)},
		{Key: "dlq.original_partition", Value: []byte(strconv.FormatInt(int64(m.Partition), 10))},
		{Key: "dlq.original_offset", Value: []byte(strconv.FormatInt(m.Offset, 10))},
		{Key: "dlq.occurred_at", Value: []byte(time.Now().UTC().Format(time.RFC3339Nano))},
	}...)
	if err := h.sender.Publish(ctx, model.Message{Topic: h.dlq, Key: m.Key, Value: m.Value, Headers: headers}); err != nil {
		h.logger.ErrorContext(ctx, "DLQ publication failed; offset not committed", "topic", m.Topic, "partition", m.Partition, "offset", m.Offset, "error", err)
		return fmt.Errorf("publish DLQ: %w", err)
	}
	h.logger.ErrorContext(ctx, "command sent to DLQ", "reason", reason, "topic", m.Topic, "partition", m.Partition, "offset", m.Offset, "error", cause)
	h.observer.Consumed(ctx, "dlq")
	return nil
}
