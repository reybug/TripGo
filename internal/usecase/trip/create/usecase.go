package create

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	tripdomain "github.com/reybug/TripGo/internal/domain/trip"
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

func (u *Usecase) Execute(ctx context.Context, data model.CreateTrip) (model.Trip, error) {
	if err := data.Validate(); err != nil {
		return model.Trip{}, err
	}
	t := model.Trip{ID: uuid.New(), UserID: data.UserID, DriverID: data.DriverID, StartPoint: data.StartPoint, EndPoint: data.EndPoint, Price: data.Price, Status: tripdomain.StatusActive, StartedAt: time.Now().UTC().Truncate(time.Microsecond)}
	err := u.tx.Do(ctx, func(ctx context.Context) error {
		if err := u.repo.Save(ctx, t); err != nil {
			return fmt.Errorf("save trip: %w", err)
		}
		return u.repo.History(ctx, t, true)
	})
	if err != nil {
		return model.Trip{}, fmt.Errorf("create trip: %w", err)
	}
	u.events.Created(ctx)
	u.logger.InfoContext(ctx, "trip created", "trip_id", t.ID)
	return t, nil
}
