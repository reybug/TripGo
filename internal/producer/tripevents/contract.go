package tripevents

import (
	"context"

	"github.com/reybug/TripGo/internal/model"
)

type publisher interface {
	Publish(context.Context, model.Message) error
}
type observer interface{ Published(context.Context, string) }

//go:generate go tool mockgen -source=contract.go -destination=mocks_test.go -package=tripevents_test
