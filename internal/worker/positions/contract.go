package positions

import (
	"context"
	"time"

	"github.com/reybug/TripGo/internal/model"
)

type repository interface {
	Stale(context.Context, time.Time, time.Duration) ([]model.StaleTrip, error)
	StillStale(context.Context, model.StaleTrip, time.Time, time.Duration) (bool, error)
}
type gateway interface {
	RequestPosition(context.Context, model.StaleTrip) error
}
type ticker interface {
	Ticks() <-chan time.Time
	Stop()
}
type observer interface {
	Check(context.Context, string)
	Request(context.Context, string, time.Duration)
}

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=positions_test
