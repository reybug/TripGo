package finish_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	"github.com/reybug/TripGo/internal/model"
	"github.com/reybug/TripGo/internal/usecase/trip/finish"
)

const completedStage = "completed"

const (
	stageSuccess = "success"
	stageMissing = "missing"
	stageUpdate  = "update"
	stageHistory = "history"
	stageCommit  = "commit"
)

func TestExecute(t *testing.T) {
	failure := errors.New("database failure")
	for _, stage := range []string{stageSuccess, stageMissing, completedStage, stageUpdate, stageHistory, stageCommit} {
		t.Run(stage, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo, tx, events := NewMocktripRepository(ctrl), NewMocktxManager(ctrl), NewMockeventRecorder(ctrl)
			id := uuid.New()
			value := model.Trip{ID: id, Status: domain.StatusActive}
			var fetchErr error
			if stage == stageMissing {
				fetchErr = domain.ErrTripNotFound
			}
			if stage == completedStage {
				value.Status = domain.StatusCompleted
			}
			repo.EXPECT().Fetch(gomock.Any(), id, true).Return(value, fetchErr)
			if stage != stageMissing && stage != completedStage {
				repo.EXPECT().Update(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, v model.Trip) error {
					if v.Status != domain.StatusCompleted || v.FinishedAt == nil {
						t.Error("invalid update")
					}
					if stage == stageUpdate {
						return failure
					}
					return nil
				})
				if stage != stageUpdate {
					repo.EXPECT().History(gomock.Any(), gomock.Any(), false).DoAndReturn(func(_ context.Context, _ model.Trip, _ bool) error {
						if stage == stageHistory {
							return failure
						}
						return nil
					})
				}
			}
			tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
				err := fn(ctx)
				if stage == stageCommit && err == nil {
					return failure
				}
				return err
			})
			if stage == stageSuccess {
				events.EXPECT().Completed(gomock.Any())
			}
			before := time.Now().Add(-time.Second)
			got, err := finish.New(repo, tx, events, slog.New(slog.NewJSONHandler(io.Discard, nil))).Execute(context.Background(), id)
			switch stage {
			case stageSuccess:
				if err != nil || got.ID != id || got.Status != domain.StatusCompleted || got.FinishedAt == nil || got.FinishedAt.Before(before) {
					t.Fatalf("%+v %v", got, err)
				}
			case stageMissing:
				if !errors.Is(err, domain.ErrTripNotFound) {
					t.Fatal(err)
				}
			case completedStage:
				if !errors.Is(err, domain.ErrTripCompleted) {
					t.Fatal(err)
				}
			default:
				if !errors.Is(err, failure) {
					t.Fatal(err)
				}
			}
		})
	}
}
