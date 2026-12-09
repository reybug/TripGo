package push

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	pb "github.com/reybug/TripGo/internal/generated/push/v1"
	"github.com/reybug/TripGo/internal/model"
)

type Gateway struct {
	conn     *grpc.ClientConn
	client   grpcClient
	timeout  time.Duration
	observer rpcObserver
	logger   *slog.Logger
}

func New(address string, timeout time.Duration, tp trace.TracerProvider, o rpcObserver, l *slog.Logger) (*Gateway, error) {
	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithDisableRetry(), grpc.WithStatsHandler(otelgrpc.NewClientHandler(otelgrpc.WithTracerProvider(tp), otelgrpc.WithMeterProvider(noop.NewMeterProvider()))))
	if err != nil {
		return nil, fmt.Errorf("push gRPC client: %w", err)
	}
	return &Gateway{conn: conn, client: pb.NewPushServiceClient(conn), timeout: timeout, observer: o, logger: l}, nil
}

func (g *Gateway) RequestPosition(ctx context.Context, t model.StaleTrip) error {
	ctx, cancel := context.WithTimeout(ctx, g.timeout)
	defer cancel()
	start := time.Now()
	_, err := g.client.SendPush(ctx, &pb.SendPushRequest{RequestId: uuid.NewString(), RecipientId: t.DriverID.String(), Kind: pb.PushKind_PUSH_KIND_REQUEST_POSITION, Data: map[string]string{"trip_id": t.TripID.String()}})
	g.observer.Observe(ctx, pb.PushService_SendPush_FullMethodName, err, time.Since(start))
	if err != nil {
		g.logger.WarnContext(ctx, "push gRPC failed", "rpc.grpc.status_code", status.Code(err).String())
		return fmt.Errorf("push gRPC: %w", err)
	}
	return nil
}

func (g *Gateway) Close() {
	if err := g.conn.Close(); err != nil {
		g.logger.Warn("close push gRPC connection", "error", err)
	}
}
