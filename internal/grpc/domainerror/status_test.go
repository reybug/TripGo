package domainerror_test

import (
	"context"
	"fmt"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/reybug/TripGo/internal/grpc/domainerror"
)

func TestCancellation(t *testing.T) {
	if domainerror.Map(nil) != nil {
		t.Fatal("nil changed")
	}
	for _, tc := range []struct {
		err  error
		code codes.Code
	}{{context.Canceled, codes.Canceled}, {context.DeadlineExceeded, codes.DeadlineExceeded}} {
		if got := status.Code(domainerror.Map(fmt.Errorf("wrapped: %w", tc.err))); got != tc.code {
			t.Fatal(got)
		}
	}
}
