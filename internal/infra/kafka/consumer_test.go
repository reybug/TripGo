package kafka_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"

	"github.com/reybug/TripGo/internal/infra/kafka"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }
func TestShutdownWithoutBroker(t *testing.T) {
	ctrl := gomock.NewController(t)
	handler := NewMockhandler(ctrl)
	observer := NewMocklagObserver(ctrl)
	consumer := kafka.NewConsumer(kafka.ConsumerConfig{Brokers: []string{"127.0.0.1:1"}, Topic: "commands", Group: "shutdown-test", Workers: 2, Timeout: time.Second, ReconnectInterval: time.Second, LagInterval: time.Hour}, handler, observer, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	consumer.Start(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := consumer.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}
