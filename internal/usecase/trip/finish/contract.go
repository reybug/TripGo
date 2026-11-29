package finish

import (
	"context"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type tripRepository interface {
	Fetch(context.Context, uuid.UUID, bool) (model.Trip, error)
	Update(context.Context, model.Trip) error
	History(context.Context, model.Trip, bool) error
}
type txManager interface {
	Do(context.Context, func(context.Context) error) error
}
type eventRecorder interface{ Completed(context.Context) }

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=finish_test
