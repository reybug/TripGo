package domainerror_test

import (
	"errors"
	"fmt"
	"testing"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	"github.com/reybug/TripGo/internal/http/domainerror"
)

func TestProblem(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{domain.ErrDriverBusy, 409, "driver_busy"},
		{domain.ErrTripNotFound, 404, "trip_not_found"},
		{domain.ErrTripCompleted, 409, "trip_completed"},
		{&domain.ValidationError{Field: "price", Message: "negative"}, 400, "invalid_request"},
		{errors.New("password=secret SQL INSERT"), 500, "internal_error"},
	} {
		status, body := domainerror.Problem(fmt.Errorf("wrapped: %w", tc.err))
		if status != tc.status || int(body.Status) != tc.status || body.Code != tc.code || body.Title == "" || body.Type == "" {
			t.Fatalf("wrong mapping %+v", body)
		}
		if status == 500 && (body.Detail == nil || *body.Detail != "Internal server error") {
			t.Fatal("internal detail leaked")
		}
	}
}
