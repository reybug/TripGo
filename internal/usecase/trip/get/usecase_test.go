package get_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	"github.com/reybug/TripGo/internal/model"
	"github.com/reybug/TripGo/internal/usecase/trip/get"
)

func TestExecute(t *testing.T) {
	for _, wantErr := range []error{nil, domain.ErrTripNotFound, errors.New("database failure")} {
		ctrl := gomock.NewController(t)
		repo := NewMocktripRepository(ctrl)
		id := uuid.New()
		want := model.Trip{ID: id}
		repo.EXPECT().Fetch(gomock.Any(), id, false).Return(want, wantErr)
		got, err := get.New(repo).Execute(context.Background(), id)
		if wantErr != nil {
			if !errors.Is(err, wantErr) {
				t.Fatal(err)
			}
		} else if err != nil || got.ID != id {
			t.Fatalf("%+v %v", got, err)
		}
	}
}
