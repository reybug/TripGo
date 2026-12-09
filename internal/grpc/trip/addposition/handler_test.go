package addposition_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	pb "github.com/reybug/TripGo/internal/generated/trip/v1"
	transport "github.com/reybug/TripGo/internal/grpc/trip/addposition"
	"github.com/reybug/TripGo/internal/model"
)

func TestAddPosition(t *testing.T) {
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
			uc.EXPECT().Execute(gomock.Any(), gomock.Any(), gomock.Any()).Return(model.Position{TripID: id}, tc.err)
			got, err := transport.New(uc).AddPosition(context.Background(), &pb.AddPositionRequest{TripId: id.String(), Coordinates: &pb.Coordinates{}, RecordedAt: timestamppb.Now()})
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
	if _, err := transport.New(uc).AddPosition(context.Background(), nil); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("nil request: %v", err)
	}
}
