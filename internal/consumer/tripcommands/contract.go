package tripcommands

import (
	"context"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type creator interface {
	Execute(context.Context, uuid.UUID, model.CreateTrip) (bool, error)
}
type publisher interface {
	Publish(context.Context, model.Message) error
}
type observer interface{ Consumed(context.Context, string) }

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=tripcommands_test
