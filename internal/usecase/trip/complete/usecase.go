package complete

import (
	"context"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type Usecase struct {
	finish finisher
	events publisher
}

func New(f finisher, p publisher) *Usecase { return &Usecase{finish: f, events: p} }
func (u *Usecase) Execute(ctx context.Context, id uuid.UUID) (model.Trip, error) {
	t, err := u.finish.Execute(ctx, id)
	if err != nil {
		return model.Trip{}, err
	}
	_ = u.events.Completed(ctx, t)
	return t, nil
}
