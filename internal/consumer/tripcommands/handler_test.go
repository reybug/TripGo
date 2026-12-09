package tripcommands_test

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

	"github.com/reybug/TripGo/internal/consumer/tripcommands"
	"github.com/reybug/TripGo/internal/model"
)

func valid(t *testing.T) (uuid.UUID, model.Message) {
	t.Helper()
	id, driver := uuid.New(), uuid.New()
	b, err := json.Marshal(map[string]any{"command_id": id, "user_id": uuid.New(), "driver_id": driver, "start_point": map[string]any{"latitude": 1, "longitude": 2}, "end_point": map[string]any{"latitude": 3, "longitude": 4}, "price": 100, "issued_at": time.Now().UTC(), "future_field": "ignored"})
	if err != nil {
		t.Fatal(err)
	}
	return id, model.Message{Topic: "trip.commands.v1", Partition: 2, Offset: 10, Key: []byte(driver.String()), Value: b, Headers: []model.Header{{Key: "content-type", Value: []byte("application/json")}}}
}

func TestCommandResults(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		t.Run(map[bool]string{false: "created", true: "duplicate"}[duplicate], func(t *testing.T) {
			ctrl := gomock.NewController(t)
			c := NewMockcreator(ctrl)
			p := NewMockpublisher(ctrl)
			o := NewMockobserver(ctrl)
			id, m := valid(t)
			c.EXPECT().Execute(gomock.Any(), id, gomock.Any()).Return(duplicate, nil)
			result := "ok"
			if duplicate {
				result = "duplicate"
			}
			o.EXPECT().Consumed(gomock.Any(), result)
			if err := tripcommands.New(c, p, o, slog.New(slog.NewJSONHandler(io.Discard, nil)), "dlq").Handle(context.Background(), m); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDLQThenNextCommand(t *testing.T) {
	ctrl := gomock.NewController(t)
	c := NewMockcreator(ctrl)
	p := NewMockpublisher(ctrl)
	o := NewMockobserver(ctrl)
	id, next := valid(t)
	_, bad := valid(t)
	bad.Value = []byte("{broken")
	p.EXPECT().Publish(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, m model.Message) error {
		if m.Topic != "dlq" || string(m.Value) != string(bad.Value) || string(m.Key) != string(bad.Key) {
			t.Fatal("DLQ changed payload")
		}
		h := map[string]string{}
		for _, v := range m.Headers {
			h[v.Key] = string(v.Value)
		}
		for _, name := range []string{"dlq.reason", "dlq.error", "dlq.original_topic", "dlq.original_partition", "dlq.original_offset", "dlq.occurred_at", "content-type"} {
			if h[name] == "" {
				t.Fatalf("missing %s", name)
			}
		}
		if h["dlq.original_topic"] != bad.Topic || h["dlq.original_partition"] != "2" || h["dlq.original_offset"] != "10" {
			t.Fatal(h)
		}
		return nil
	})
	o.EXPECT().Consumed(gomock.Any(), "dlq")
	c.EXPECT().Execute(gomock.Any(), id, gomock.Any()).Return(false, nil)
	o.EXPECT().Consumed(gomock.Any(), "ok")
	h := tripcommands.New(c, p, o, slog.New(slog.NewJSONHandler(io.Discard, nil)), "dlq")
	if err := h.Handle(context.Background(), bad); err != nil {
		t.Fatal(err)
	}
	if err := h.Handle(context.Background(), next); err != nil {
		t.Fatal(err)
	}
}

func TestDLQFailureDoesNotAcknowledge(t *testing.T) {
	ctrl := gomock.NewController(t)
	c := NewMockcreator(ctrl)
	p := NewMockpublisher(ctrl)
	o := NewMockobserver(ctrl)
	_, m := valid(t)
	c.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Any()).Return(false, errors.New("database failure"))
	cause := errors.New("broker failure")
	p.EXPECT().Publish(gomock.Any(), gomock.Any()).Return(cause)
	if err := tripcommands.New(c, p, o, slog.New(slog.NewJSONHandler(io.Discard, nil)), "dlq").Handle(context.Background(), m); !errors.Is(err, cause) {
		t.Fatal(err)
	}
}

func TestInvalidCommands(t *testing.T) {
	_, m := valid(t)
	if _, _, err := tripcommands.Decode(m.Value, []byte(uuid.NewString())); err == nil {
		t.Fatal("wrong key accepted")
	}
	for _, body := range []string{"null", "{}", "[]", "{", `{"command_id":"invalid"}`} {
		if _, _, err := tripcommands.Decode([]byte(body), nil); err == nil {
			t.Fatal(body)
		}
	}
}
