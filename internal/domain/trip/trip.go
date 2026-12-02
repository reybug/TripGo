package trip

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
)

type Status string

const (
	StatusActive    Status = "active"
	StatusCompleted Status = "completed"
)

var (
	ErrTripNotFound  = errors.New("trip not found")
	ErrTripCompleted = errors.New("trip already completed")
	ErrDriverBusy    = errors.New("driver already has an active trip")
)

type ValidationError struct{ Field, Message string }

func (e *ValidationError) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Message) }

type Coordinates struct{ Latitude, Longitude float64 }

type CreateData struct {
	UserID, DriverID     uuid.UUID
	StartPoint, EndPoint Coordinates
	Price                int64
}

func (d CreateData) Validate() error {
	if d.UserID == uuid.Nil {
		return &ValidationError{Field: "user_id", Message: "must be a non-empty UUID"}
	}
	if d.DriverID == uuid.Nil {
		return &ValidationError{Field: "driver_id", Message: "must be a non-empty UUID"}
	}
	if d.Price < 0 {
		return &ValidationError{Field: "price", Message: "must be non-negative"}
	}
	for _, point := range []struct {
		name  string
		value Coordinates
	}{{"start_point", d.StartPoint}, {"end_point", d.EndPoint}} {
		if math.IsNaN(point.value.Latitude) || math.IsInf(point.value.Latitude, 0) || point.value.Latitude < -90 || point.value.Latitude > 90 {
			return &ValidationError{Field: point.name + ".latitude", Message: "must be between -90 and 90"}
		}
		if math.IsNaN(point.value.Longitude) || math.IsInf(point.value.Longitude, 0) || point.value.Longitude < -180 || point.value.Longitude > 180 {
			return &ValidationError{Field: point.name + ".longitude", Message: "must be between -180 and 180"}
		}
	}
	return nil
}

type Trip struct {
	ID, UserID, DriverID uuid.UUID
	StartPoint, EndPoint Coordinates
	Price                int64
	Status               Status
	StartedAt            time.Time
	FinishedAt           *time.Time
	LastPositionAt       *time.Time
}

func (t *Trip) Finish(at time.Time) error {
	if t.Status != StatusActive {
		return ErrTripCompleted
	}
	t.Status = StatusCompleted
	at = at.UTC().Truncate(time.Microsecond)
	t.FinishedAt = &at
	return nil
}
