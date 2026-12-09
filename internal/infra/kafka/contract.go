package kafka

import (
	"context"
	"time"

	"github.com/reybug/TripGo/internal/model"
)

type (
	handler interface {
		Handle(context.Context, model.Message) error
	}
	lagObserver     interface{ Lag(context.Context, int64) }
	publishObserver interface {
		Publish(context.Context, string, time.Duration)
	}
)

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=kafka_test
