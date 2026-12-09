package createcommand_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/reybug/TripGo/internal/model"
	"github.com/reybug/TripGo/internal/usecase/trip/createcommand"
)

func TestInbox(t *testing.T) {
	for _, duplicate := range []bool{false, true} {
		t.Run(map[bool]string{false: "new", true: "duplicate"}[duplicate], func(t *testing.T) {
			ctrl := gomock.NewController(t)
			c := NewMockcreator(ctrl)
			tx := NewMocktxManager(ctrl)
			inbox := NewMockinbox(ctrl)
			id := uuid.New()
			tripID := uuid.New()
			data := model.CreateTrip{}
			tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, f func(context.Context) error) error { return f(ctx) })
			gomock.InOrder(inbox.EXPECT().Lock(gomock.Any(), id).Return(nil), inbox.EXPECT().Find(gomock.Any(), id).Return(duplicate, nil))
			if !duplicate {
				gomock.InOrder(c.EXPECT().Execute(gomock.Any(), data).Return(model.Trip{ID: tripID}, nil), inbox.EXPECT().Save(gomock.Any(), id, tripID).Return(nil))
			}
			got, err := createcommand.New(c, tx, inbox).Execute(context.Background(), id, data)
			if err != nil || got != duplicate {
				t.Fatal(got, err)
			}
		})
	}
}

func TestCreationFailure(t *testing.T) {
	ctrl := gomock.NewController(t)
	c := NewMockcreator(ctrl)
	tx := NewMocktxManager(ctrl)
	inbox := NewMockinbox(ctrl)
	cause := errors.New("busy")
	tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, f func(context.Context) error) error { return f(ctx) })
	inbox.EXPECT().Lock(gomock.Any(), gomock.Any()).Return(nil)
	inbox.EXPECT().Find(gomock.Any(), gomock.Any()).Return(false, nil)
	c.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.Trip{}, cause)
	_, err := createcommand.New(c, tx, inbox).Execute(context.Background(), uuid.New(), model.CreateTrip{})
	if !errors.Is(err, cause) {
		t.Fatal(err)
	}
}
