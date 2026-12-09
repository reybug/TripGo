package complete_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/reybug/TripGo/internal/model"
	"github.com/reybug/TripGo/internal/usecase/trip/complete"
)

func TestPublicationFailureKeepsSuccess(t *testing.T) {
	ctrl := gomock.NewController(t)
	f := NewMockfinisher(ctrl)
	p := NewMockpublisher(ctrl)
	id := uuid.New()
	trip := model.Trip{ID: id}
	gomock.InOrder(f.EXPECT().Execute(gomock.Any(), id).Return(trip, nil), p.EXPECT().Completed(gomock.Any(), trip).Return(errors.New("offline")))
	got, err := complete.New(f, p).Execute(context.Background(), id)
	if err != nil || got.ID != id {
		t.Fatal(got, err)
	}
}

func TestFinishFailureDoesNotPublish(t *testing.T) {
	ctrl := gomock.NewController(t)
	f := NewMockfinisher(ctrl)
	p := NewMockpublisher(ctrl)
	cause := errors.New("failure")
	f.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.Trip{}, cause)
	_, err := complete.New(f, p).Execute(context.Background(), uuid.New())
	if !errors.Is(err, cause) {
		t.Fatal(err)
	}
}
