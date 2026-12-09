package trip

import (
	"math"
	"time"

	"github.com/google/uuid"
)

type PositionData struct {
	Coordinates Coordinates
	RecordedAt  time.Time
}
type Position struct {
	ID          int64
	TripID      uuid.UUID
	Coordinates Coordinates
	RecordedAt  time.Time
}
type StaleTrip struct {
	TripID, DriverID uuid.UUID
	LastSeen         time.Time
}

func (p PositionData) Validate(now time.Time) error {
	if math.IsNaN(p.Coordinates.Latitude) || math.IsInf(p.Coordinates.Latitude, 0) || p.Coordinates.Latitude < -90 || p.Coordinates.Latitude > 90 {
		return &ValidationError{Field: "coordinates.latitude", Message: "must be between -90 and 90"}
	}
	if math.IsNaN(p.Coordinates.Longitude) || math.IsInf(p.Coordinates.Longitude, 0) || p.Coordinates.Longitude < -180 || p.Coordinates.Longitude > 180 {
		return &ValidationError{Field: "coordinates.longitude", Message: "must be between -180 and 180"}
	}
	if p.RecordedAt.IsZero() || p.RecordedAt.After(now.Add(time.Minute)) {
		return &ValidationError{Field: "recorded_at", Message: "must be valid and no more than one minute in the future"}
	}
	return nil
}
