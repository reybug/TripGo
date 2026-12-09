package push

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "github.com/reybug/TripGo/internal/generated/push/v1"
	"github.com/reybug/TripGo/internal/model"
)

func TestGRPCGateway(t *testing.T) {
	for _, code := range []codes.Code{codes.OK, codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted} {
		t.Run(code.String(), func(t *testing.T) {
			ctrl := gomock.NewController(t)
			client := NewMockgrpcClient(ctrl)
			observer := NewMockrpcObserver(ctrl)
			trip := model.StaleTrip{TripID: uuid.New(), DriverID: uuid.New()}
			var cause error
			if code != codes.OK {
				cause = status.Error(code, "push error")
			}
			client.EXPECT().SendPush(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, request *pb.SendPushRequest, _ ...grpc.CallOption) (*pb.SendPushResponse, error) {
				deadline, ok := ctx.Deadline()
				if !ok || time.Until(deadline) > time.Second {
					t.Error("missing deadline")
				}
				if request.GetRecipientId() != trip.DriverID.String() || request.GetData()["trip_id"] != trip.TripID.String() || request.GetKind() != pb.PushKind_PUSH_KIND_REQUEST_POSITION {
					t.Error(request)
				}
				if _, err := uuid.Parse(request.GetRequestId()); err != nil {
					t.Error(err)
				}
				return &pb.SendPushResponse{}, cause
			})
			observer.EXPECT().Observe(gomock.Any(), pb.PushService_SendPush_FullMethodName, gomock.Any(), gomock.Any()).Do(func(_ context.Context, _ string, err error, _ time.Duration) {
				if status.Code(err) != code {
					t.Error(err)
				}
			})
			gateway := &Gateway{client: client, timeout: time.Second, observer: observer, logger: slog.New(slog.NewJSONHandler(io.Discard, nil))}
			if err := gateway.RequestPosition(context.Background(), trip); status.Code(err) != code {
				t.Fatal(err)
			}
		})
	}
}
