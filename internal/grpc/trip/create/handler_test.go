package create_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	pb "github.com/reybug/TripGo/internal/generated/trip/v1"
	transport "github.com/reybug/TripGo/internal/grpc/trip/create"
	"github.com/reybug/TripGo/internal/model"
)

func TestCreateTrip(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code codes.Code
	}{
		{"success", nil, codes.OK},
		{"invalid", &domain.ValidationError{Field: "test", Message: "invalid"}, codes.InvalidArgument},
		{"not found", domain.ErrTripNotFound, codes.NotFound},
		{"completed", domain.ErrTripCompleted, codes.FailedPrecondition},
		{"busy", domain.ErrDriverBusy, codes.AlreadyExists},
		{"internal", errors.New("private SQL details"), codes.Internal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := uuid.New()
			uc := NewMockusecase(gomock.NewController(t))
			uc.EXPECT().Execute(gomock.Any(), gomock.Any()).Return(model.Trip{ID: id}, tc.err)
			got, err := transport.New(uc).CreateTrip(context.Background(), &pb.CreateTripRequest{UserId: id.String(), DriverId: id.String(), StartPoint: &pb.Coordinates{}, EndPoint: &pb.Coordinates{}, Price: 100})
			if status.Code(err) != tc.code {
				t.Fatalf("code %v: %v", status.Code(err), err)
			}
			if tc.err == nil && got == nil {
				t.Fatal("missing result")
			}
			if tc.code == codes.Internal && status.Convert(err).Message() != "Internal server error" {
				t.Fatal("internal details exposed")
			}
		})
	}
	uc := NewMockusecase(gomock.NewController(t))
	if _, err := transport.New(uc).CreateTrip(context.Background(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil request: %v", err)
	}
}
