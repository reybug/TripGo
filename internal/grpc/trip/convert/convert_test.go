package convert_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	pb "github.com/reybug/TripGo/internal/generated/trip/v1"
	"github.com/reybug/TripGo/internal/grpc/trip/convert"
	"github.com/reybug/TripGo/internal/model"
)

func TestConversion(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	id := uuid.New()
	value := model.Trip{ID: id, UserID: uuid.New(), DriverID: uuid.New(), StartPoint: domain.Coordinates{Latitude: 1, Longitude: 2}, EndPoint: domain.Coordinates{Latitude: 3, Longitude: 4}, Price: 123, Status: domain.StatusCompleted, StartedAt: now, FinishedAt: &now, LastPositionAt: &now}
	trip := convert.Trip(value)
	if trip.GetId() != id.String() || trip.GetPrice() != 123 || trip.GetStatus() != pb.TripStatus_TRIP_STATUS_COMPLETED || !trip.GetFinishedAt().AsTime().Equal(now) || !trip.GetLastPositionAt().AsTime().Equal(now) {
		t.Fatalf("trip %+v", trip)
	}
	data, err := convert.Create(&pb.CreateTripRequest{UserId: trip.GetUserId(), DriverId: trip.GetDriverId(), StartPoint: trip.GetStartPoint(), EndPoint: trip.GetEndPoint(), Price: trip.GetPrice()})
	if err != nil || data.UserID != value.UserID || data.DriverID != value.DriverID || data.StartPoint != value.StartPoint || data.EndPoint != value.EndPoint || data.Price != value.Price {
		t.Fatalf("create %+v %v", data, err)
	}
	position := model.Position{ID: 99, TripID: id, Coordinates: value.StartPoint, RecordedAt: now}
	point := convert.Position(position)
	gotID, got, err := convert.PositionData(&pb.AddPositionRequest{TripId: point.GetTripId(), Coordinates: point.GetCoordinates(), RecordedAt: point.GetRecordedAt()})
	if err != nil || gotID != id || got.Coordinates != position.Coordinates || !got.RecordedAt.Equal(now) || point.GetId() != 99 {
		t.Fatalf("position %+v %v", got, err)
	}
	empty := convert.Trip(model.Trip{})
	if empty.GetStartedAt() != nil || empty.GetFinishedAt() != nil || empty.GetLastPositionAt() != nil || empty.GetStatus() != pb.TripStatus_TRIP_STATUS_UNSPECIFIED {
		t.Fatal("zero times must be absent")
	}
	if convert.Trip(model.Trip{Status: domain.StatusActive}).GetStatus() != pb.TripStatus_TRIP_STATUS_ACTIVE {
		t.Fatal("active status")
	}
	for _, ts := range []*timestamppb.Timestamp{nil, {Seconds: 253402300800}} {
		if _, err = convert.Time(ts); err == nil {
			t.Fatal("invalid timestamp accepted")
		}
	}
	if _, err = convert.Point(nil); err == nil {
		t.Fatal("nil point")
	}
	if _, err = convert.ID(uuid.Nil.String()); err == nil {
		t.Fatal("nil ID")
	}
}
