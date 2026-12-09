package complete

import (
	"context"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type finisher interface {
	Execute(context.Context, uuid.UUID) (model.Trip, error)
}
type publisher interface {
	Completed(context.Context, model.Trip) error
}

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=complete_test
