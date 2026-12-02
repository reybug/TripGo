package listpositions

import (
	"context"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type tripRepository interface {
	Fetch(context.Context, uuid.UUID, bool) (model.Trip, error)
	Positions(context.Context, uuid.UUID) ([]model.Position, error)
}

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=listpositions_test
