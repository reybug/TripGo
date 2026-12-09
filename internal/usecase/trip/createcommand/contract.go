package createcommand

import (
	"context"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type creator interface {
	Execute(context.Context, model.CreateTrip) (model.Trip, error)
}
type txManager interface {
	Do(context.Context, func(context.Context) error) error
}
type inbox interface {
	Lock(context.Context, uuid.UUID) error
	Find(context.Context, uuid.UUID) (bool, error)
	Save(context.Context, uuid.UUID, uuid.UUID) error
}

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=createcommand_test
