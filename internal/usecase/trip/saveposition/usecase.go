package saveposition

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	"github.com/reybug/TripGo/internal/model"
)

type Usecase struct {
	repo    tripRepository
	tx      txManager
	queue   cancellation
	metrics metrics
	now     func() time.Time
}

func New(repo tripRepository, tx txManager, queue cancellation, metrics metrics, now func() time.Time) *Usecase {
	return &Usecase{repo: repo, tx: tx, queue: queue, metrics: metrics, now: now}
}

func (u *Usecase) Execute(ctx context.Context, id uuid.UUID, data model.PositionData) (model.Position, error) {
	if err := data.Validate(u.now()); err != nil {
		return model.Position{}, err
	}
	position := model.Position{TripID: id, Coordinates: data.Coordinates, RecordedAt: data.RecordedAt.UTC().Truncate(time.Microsecond)}
	err := u.tx.Do(ctx, func(ctx context.Context) error {
		trip, err := u.repo.Fetch(ctx, id, true)
		if err != nil {
			return err
		}
		if trip.Status != domain.StatusActive {
			return domain.ErrTripCompleted
		}
		position, err = u.repo.SavePosition(ctx, position)
		if err != nil {
			return err
		}
		return u.repo.UpdateLastPosition(ctx, id, position.RecordedAt)
	})
	if err != nil {
		return model.Position{}, fmt.Errorf("save position: %w", err)
	}
	u.queue.Cancel(ctx, id)
	u.metrics.Saved(ctx)
	return position, nil
}
