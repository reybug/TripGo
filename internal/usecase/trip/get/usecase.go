package get

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type Usecase struct{ repo tripRepository }

func New(repo tripRepository) *Usecase { return &Usecase{repo: repo} }
func (u *Usecase) Execute(ctx context.Context, id uuid.UUID) (model.Trip, error) {
	t, err := u.repo.Fetch(ctx, id, false)
	if err != nil {
		return model.Trip{}, fmt.Errorf("get trip: %w", err)
	}
	return t, nil
}
