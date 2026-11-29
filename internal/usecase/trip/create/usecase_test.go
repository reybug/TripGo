package create_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	"github.com/reybug/TripGo/internal/model"
	"github.com/reybug/TripGo/internal/usecase/trip/create"
)

const busyStage = "busy"

const (
	stageSuccess = "success"
	stageHistory = "history"
	stageCommit  = "commit"
	stageInvalid = "invalid"
)

func TestExecute(t *testing.T) {
	failure := errors.New("storage failed")
	for _, stage := range []string{stageSuccess, busyStage, stageHistory, stageCommit, stageInvalid} {
		t.Run(stage, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo, tx, events := NewMocktripRepository(ctrl), NewMocktxManager(ctrl), NewMockeventRecorder(ctrl)
			input := model.CreateTrip{UserID: uuid.New(), DriverID: uuid.New(), Price: 100}
			u := create.New(repo, tx, events, slog.New(slog.NewJSONHandler(io.Discard, nil)))
			if stage == stageInvalid {
				input.Price = -1
				_, err := u.Execute(context.Background(), input)
				var validation *domain.ValidationError
				if !errors.As(err, &validation) {
					t.Fatalf("expected validation: %v", err)
				}
				return
			}
			var saved model.Trip
			repo.EXPECT().Save(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, value model.Trip) error {
				saved = value
				if stage == busyStage {
					return domain.ErrDriverBusy
				}
				return nil
			})
			if stage != busyStage {
				repo.EXPECT().History(gomock.Any(), gomock.Any(), true).DoAndReturn(func(_ context.Context, value model.Trip, _ bool) error {
					if value.ID != saved.ID {
						t.Error("history for another trip")
					}
					if stage == stageHistory {
						return failure
					}
					return nil
				})
			}
			tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
				err := fn(ctx)
				if stage == stageCommit && err == nil {
					return failure
				}
				return err
			})
			if stage == stageSuccess {
				events.EXPECT().Created(gomock.Any())
			}
			got, err := u.Execute(context.Background(), input)
			switch stage {
			case stageSuccess:
				if err != nil || got.ID == uuid.Nil || got.UserID != input.UserID || got.DriverID != input.DriverID || got.Status != domain.StatusActive || got.FinishedAt != nil || got.StartedAt.IsZero() {
					t.Fatalf("result=%+v error=%v", got, err)
				}
			case busyStage:
				if !errors.Is(err, domain.ErrDriverBusy) {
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
