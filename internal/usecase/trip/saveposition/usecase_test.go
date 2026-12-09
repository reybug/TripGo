package saveposition_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	"github.com/reybug/TripGo/internal/model"
	"github.com/reybug/TripGo/internal/usecase/trip/saveposition"
)

const (
	stageSuccess   = "success"
	stageMissing   = "missing"
	stageCompleted = "completed"
	stageSave      = "save"
	stageUpdate    = "update"
	stageCommit    = "commit"
	stageInvalid   = "invalid"
)

func TestExecute(t *testing.T) {
	failure := errors.New("database failed")
	for _, stage := range []string{stageSuccess, stageMissing, stageCompleted, stageSave, stageUpdate, stageCommit, stageInvalid} {
		t.Run(stage, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo := NewMocktripRepository(ctrl)
			tx := NewMocktxManager(ctrl)
			queue := NewMockcancellation(ctrl)
			metrics := NewMockmetrics(ctrl)
			now := time.Unix(1000, 0)
			id := uuid.New()
			data := model.PositionData{RecordedAt: now}
			u := saveposition.New(repo, tx, queue, metrics, func() time.Time { return now })
			if stage == stageInvalid {
				data.RecordedAt = now.Add(2 * time.Minute)
				if _, err := u.Execute(context.Background(), id, data); err == nil {
					t.Fatal("future accepted")
				}
				return
			}
			value := model.Trip{ID: id, Status: domain.StatusActive}
			var fetchErr error
			if stage == stageCompleted {
				value.Status = domain.StatusCompleted
			}
			if stage == stageMissing {
				fetchErr = domain.ErrTripNotFound
			}
			repo.EXPECT().Fetch(gomock.Any(), id, true).Return(value, fetchErr)
			if stage != stageMissing && stage != stageCompleted {
				repo.EXPECT().SavePosition(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, p model.Position) (model.Position, error) {
					if stage == stageSave {
						return p, failure
					}
					p.ID = 42
					return p, nil
				})
				if stage != stageSave {
					var updateErr error
					if stage == stageUpdate {
						updateErr = failure
					}
					repo.EXPECT().UpdateLastPosition(gomock.Any(), id, now.UTC()).Return(updateErr)
				}
			}
			tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
				err := fn(ctx)
				if err == nil && stage == stageCommit {
					return failure
				}
				return err
			})
			if stage == stageSuccess {
				queue.EXPECT().Cancel(gomock.Any(), id)
				metrics.EXPECT().Saved(gomock.Any())
			}
			got, err := u.Execute(context.Background(), id, data)
			switch stage {
			case stageSuccess:
				if err != nil || got.ID != 42 || got.TripID != id || !got.RecordedAt.Equal(now) {
					t.Fatalf("%+v %v", got, err)
				}
			case stageMissing:
				if !errors.Is(err, domain.ErrTripNotFound) {
					t.Fatal(err)
				}
			case stageCompleted:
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
