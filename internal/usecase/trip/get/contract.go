package get

import (
	"context"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type tripRepository interface {
	Fetch(context.Context, uuid.UUID, bool) (model.Trip, error)
}

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=get_test
