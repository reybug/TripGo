package finish

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

type Usecase struct {
	repo   tripRepository
	tx     txManager
	events eventRecorder
	logger *slog.Logger
}

func New(repo tripRepository, tx txManager, events eventRecorder, logger *slog.Logger) *Usecase {
	return &Usecase{repo: repo, tx: tx, events: events, logger: logger}
}

func (u *Usecase) Execute(ctx context.Context, id uuid.UUID) (model.Trip, error) {
	var t model.Trip
	err := u.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		t, err = u.repo.Fetch(ctx, id, true)
		if err != nil {
			return err
		}
		if err = t.Finish(time.Now()); err != nil {
			return err
		}
		if err = u.repo.Update(ctx, t); err != nil {
			return err
		}
		return u.repo.History(ctx, t, false)
	})
	if err != nil {
		return model.Trip{}, fmt.Errorf("finish trip: %w", err)
	}
	u.events.Completed(ctx)
	u.logger.InfoContext(ctx, "trip completed", "trip_id", t.ID)
	return t, nil
}
