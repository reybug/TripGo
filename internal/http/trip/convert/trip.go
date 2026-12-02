package convert

import (
	"github.com/reybug/TripGo/internal/domain/trip"
	api "github.com/reybug/TripGo/internal/generated"
	"github.com/reybug/TripGo/internal/model"
)

func Trip(t model.Trip) api.Trip {
	return api.Trip{Id: t.ID, UserId: t.UserID, DriverId: t.DriverID, StartPoint: api.Coordinates{Latitude: t.StartPoint.Latitude, Longitude: t.StartPoint.Longitude}, EndPoint: api.Coordinates{Latitude: t.EndPoint.Latitude, Longitude: t.EndPoint.Longitude}, Price: t.Price, Status: api.TripStatus(t.Status), StartedAt: t.StartedAt, FinishedAt: t.FinishedAt, LastPositionAt: t.LastPositionAt}
}

func Create(d api.TripData) model.CreateTrip {
	return model.CreateTrip{UserID: d.UserId, DriverID: d.DriverId, Price: d.Price, StartPoint: trip.Coordinates{Latitude: d.StartPoint.Latitude, Longitude: d.StartPoint.Longitude}, EndPoint: trip.Coordinates{Latitude: d.EndPoint.Latitude, Longitude: d.EndPoint.Longitude}}
}

func Position(p model.Position) api.TripPosition {
	return api.TripPosition{Id: p.ID, TripId: p.TripID, Coordinates: api.Coordinates{Latitude: p.Coordinates.Latitude, Longitude: p.Coordinates.Longitude}, RecordedAt: p.RecordedAt}
}
