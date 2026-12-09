package push

import (
	"context"
	"time"

	"google.golang.org/grpc"

	pb "github.com/reybug/TripGo/internal/generated/push/v1"
)

type (
	grpcClient interface {
		SendPush(context.Context, *pb.SendPushRequest, ...grpc.CallOption) (*pb.SendPushResponse, error)
	}
	rpcObserver interface {
		Observe(context.Context, string, error, time.Duration)
	}
)

//go:generate go tool mockgen -source=contract.go -destination=grpc_mocks_test.go -package=push
