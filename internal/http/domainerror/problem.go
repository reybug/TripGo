package domainerror

import (
	"errors"
	"net/http"
	"strings"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	api "github.com/reybug/TripGo/internal/generated"
)

func Problem(err error) (int, api.Problem) {
	status, code, title, detail := http.StatusInternalServerError, "internal_error", "Internal error", "Internal server error"
	var validation *domain.ValidationError
	switch {
	case errors.As(err, &validation):
		status, code, title, detail = 400, "invalid_request", "Invalid request", validation.Error()
	case errors.Is(err, domain.ErrDriverBusy):
		status, code, title, detail = 409, "driver_busy", "Driver busy", "Driver already has an active trip"
	case errors.Is(err, domain.ErrTripCompleted):
		status, code, title, detail = 409, "trip_completed", "Trip completed", "Trip is already completed"
	case errors.Is(err, domain.ErrTripNotFound):
		status, code, title, detail = 404, "trip_not_found", "Trip not found", "Trip was not found"
	}
	return status, api.Problem{Type: "https://tripgo.example/problems/" + strings.ReplaceAll(code, "_", "-"), Title: title, Status: int32(status), Code: code, Detail: &detail}
}
