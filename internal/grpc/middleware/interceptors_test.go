package middleware

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestRecover(t *testing.T) {
	got, err := Recover(context.Background(), nil, &grpc.UnaryServerInfo{}, func(context.Context, any) (any, error) { panic("private panic") })
	if got != nil || status.Code(err) != codes.Internal || status.Convert(err).Message() != "Internal server error" {
		t.Fatal(got, err)
	}
}
