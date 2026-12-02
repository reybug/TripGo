package listpositions_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	"github.com/reybug/TripGo/internal/model"
	"github.com/reybug/TripGo/internal/usecase/trip/listpositions"
)

func TestExecute(t *testing.T) {
	for _, missing := range []bool{false, true} {
		ctrl := gomock.NewController(t)
		repo := NewMocktripRepository(ctrl)
		id := uuid.New()
		var fetchErr error
		if missing {
			fetchErr = domain.ErrTripNotFound
		}
		repo.EXPECT().Fetch(gomock.Any(), id, false).Return(model.Trip{ID: id}, fetchErr)
		want := []model.Position{{ID: 42, TripID: id}}
		if !missing {
			repo.EXPECT().Positions(gomock.Any(), id).Return(want, nil)
		}
		got, err := listpositions.New(repo).Execute(context.Background(), id)
		if missing {
			if !errors.Is(err, domain.ErrTripNotFound) {
				t.Fatal(err)
			}
		} else if err != nil || len(got) != 1 || got[0].ID != 42 {
			t.Fatalf("%+v %v", got, err)
		}
	}
}
