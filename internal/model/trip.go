package model

import "github.com/reybug/TripGo/internal/domain/trip"

type (
	Trip       = trip.Trip
	CreateTrip = trip.CreateData
)

type (
	Position     = trip.Position
	PositionData = trip.PositionData
	StaleTrip    = trip.StaleTrip
)
