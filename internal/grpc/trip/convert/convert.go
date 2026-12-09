package convert

import (
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	pb "github.com/reybug/TripGo/internal/generated/trip/v1"
	"github.com/reybug/TripGo/internal/model"
)

func Invalid(field string) error {
	return &domain.ValidationError{Field: field, Message: "invalid or missing"}
}

func ID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, Invalid("id")
	}
	return id, nil
}

func Point(p *pb.Coordinates) (domain.Coordinates, error) {
	if p == nil {
		return domain.Coordinates{}, Invalid("coordinates")
	}
	return domain.Coordinates{Latitude: p.GetLatitude(), Longitude: p.GetLongitude()}, nil
}

func Time(t *timestamppb.Timestamp) (time.Time, error) {
	if t == nil || t.CheckValid() != nil {
		return time.Time{}, Invalid("timestamp")
	}
	return t.AsTime().UTC(), nil
}

func timestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t.UTC())
}

func pointerTime(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamp(*t)
}

func point(p domain.Coordinates) *pb.Coordinates {
	return &pb.Coordinates{Latitude: p.Latitude, Longitude: p.Longitude}
}

func Trip(t model.Trip) *pb.Trip {
	s := pb.TripStatus_TRIP_STATUS_UNSPECIFIED
	switch t.Status {
	case domain.StatusActive:
		s = pb.TripStatus_TRIP_STATUS_ACTIVE
	case domain.StatusCompleted:
		s = pb.TripStatus_TRIP_STATUS_COMPLETED
	}
	return &pb.Trip{Id: t.ID.String(), UserId: t.UserID.String(), DriverId: t.DriverID.String(), StartPoint: point(t.StartPoint), EndPoint: point(t.EndPoint), Price: t.Price, Status: s, StartedAt: timestamp(t.StartedAt), FinishedAt: pointerTime(t.FinishedAt), LastPositionAt: pointerTime(t.LastPositionAt)}
}

func Position(p model.Position) *pb.Position {
	return &pb.Position{Id: p.ID, TripId: p.TripID.String(), Coordinates: point(p.Coordinates), RecordedAt: timestamp(p.RecordedAt)}
}

func Create(r *pb.CreateTripRequest) (model.CreateTrip, error) {
	if r == nil {
		return model.CreateTrip{}, Invalid("request")
	}
	user, err := ID(r.GetUserId())
	if err != nil {
		return model.CreateTrip{}, err
	}
	driver, err := ID(r.GetDriverId())
	if err != nil {
		return model.CreateTrip{}, err
	}
	start, err := Point(r.GetStartPoint())
	if err != nil {
		return model.CreateTrip{}, err
	}
	end, err := Point(r.GetEndPoint())
	if err != nil {
		return model.CreateTrip{}, err
	}
	return model.CreateTrip{UserID: user, DriverID: driver, StartPoint: start, EndPoint: end, Price: r.GetPrice()}, nil
}

func PositionData(r *pb.AddPositionRequest) (uuid.UUID, model.PositionData, error) {
	if r == nil {
		return uuid.Nil, model.PositionData{}, Invalid("request")
	}
	id, err := ID(r.GetTripId())
	if err != nil {
		return id, model.PositionData{}, err
	}
	p, err := Point(r.GetCoordinates())
	if err != nil {
		return id, model.PositionData{}, err
	}
	t, err := Time(r.GetRecordedAt())
	return id, model.PositionData{Coordinates: p, RecordedAt: t}, err
}
