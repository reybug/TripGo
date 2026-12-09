package create

import (
	"context"

	"github.com/reybug/TripGo/internal/model"
)

type tripRepository interface {
	Save(context.Context, model.Trip) error
	History(context.Context, model.Trip, bool) error
}
type txManager interface {
	Do(context.Context, func(context.Context) error) error
}
type eventRecorder interface{ Created(context.Context) }

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=create_test
