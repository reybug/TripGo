package saveposition

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type tripRepository interface {
	Fetch(context.Context, uuid.UUID, bool) (model.Trip, error)
	SavePosition(context.Context, model.Position) (model.Position, error)
	UpdateLastPosition(context.Context, uuid.UUID, time.Time) error
}
type txManager interface {
	Do(context.Context, func(context.Context) error) error
}
type cancellation interface {
	Cancel(context.Context, uuid.UUID)
}
type metrics interface{ Saved(context.Context) }

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=saveposition_test
