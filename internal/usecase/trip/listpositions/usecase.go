package listpositions

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type Usecase struct{ repo tripRepository }

func New(repo tripRepository) *Usecase { return &Usecase{repo: repo} }
func (u *Usecase) Execute(ctx context.Context, id uuid.UUID) ([]model.Position, error) {
	if _, err := u.repo.Fetch(ctx, id, false); err != nil {
		return nil, fmt.Errorf("get route trip: %w", err)
	}
	result, err := u.repo.Positions(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get route: %w", err)
	}
	return result, nil
}
