package middleware

import (
	"context"
	"log/slog"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type observer interface {
	Observe(context.Context, string, error, time.Duration)
}

func Observe(logger *slog.Logger, m observer) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		start := time.Now()
		value, err := next(ctx, req)
		duration := time.Since(start)
		m.Observe(ctx, info.FullMethod, err, duration)
		level := slog.LevelInfo
		if status.Code(err) == codes.Internal {
			level = slog.LevelError
		}
		logger.Log(ctx, level, "gRPC request handled", "rpc.method", info.FullMethod, "rpc.grpc.status_code", status.Code(err).String(), "duration_ms", float64(duration)/float64(time.Millisecond), "error", err)
		return value, err
	}
}

func Recover(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (response any, err error) {
	defer func() {
		if recover() != nil {
			response = nil
			err = status.Error(codes.Internal, "Internal server error")
		}
	}()
	return next(ctx, req)
}
