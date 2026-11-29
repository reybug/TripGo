package trip_test

import (
	"errors"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/domain/trip"
)

func TestFinish(t *testing.T) {
	at := time.Date(2026, 11, 28, 12, 0, 0, 123456000, time.UTC)
	for _, status := range []trip.Status{trip.StatusActive, trip.StatusCompleted, "unknown"} {
		t.Run(string(status), func(t *testing.T) {
			old := at.Add(-time.Hour)
			value := trip.Trip{Status: status}
			if status == trip.StatusCompleted {
				value.FinishedAt = &old
			}
			err := value.Finish(at)
			if status == trip.StatusActive {
				if err != nil || value.Status != trip.StatusCompleted || value.FinishedAt == nil || !value.FinishedAt.Equal(at) {
					t.Fatalf("finish: %+v, %v", value, err)
				}
			} else {
				if !errors.Is(err, trip.ErrTripCompleted) || value.Status != status {
					t.Fatalf("unexpected transition: %+v %v", value, err)
				}
				if status == trip.StatusCompleted && !value.FinishedAt.Equal(old) {
					t.Fatal("completion time changed")
				}
			}
		})
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name, field string
		change      func(*trip.CreateData)
	}{
		{"valid", "", func(*trip.CreateData) {}},
		{"user", "user_id", func(d *trip.CreateData) { d.UserID = uuid.Nil }},
		{"driver", "driver_id", func(d *trip.CreateData) { d.DriverID = uuid.Nil }},
		{"price", "price", func(d *trip.CreateData) { d.Price = -1 }},
		{"latitude", "start_point.latitude", func(d *trip.CreateData) { d.StartPoint.Latitude = 91 }},
		{"longitude", "end_point.longitude", func(d *trip.CreateData) { d.EndPoint.Longitude = -181 }},
		{"nan", "end_point.latitude", func(d *trip.CreateData) { d.EndPoint.Latitude = math.NaN() }},
		{"inf", "start_point.longitude", func(d *trip.CreateData) { d.StartPoint.Longitude = math.Inf(1) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := trip.CreateData{UserID: uuid.New(), DriverID: uuid.New()}
			tc.change(&d)
			err := d.Validate()
			if tc.field == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var validation *trip.ValidationError
			if !errors.As(err, &validation) || validation.Field != tc.field || validation.Error() == "" {
				t.Fatalf("wrong validation error: %v", err)
			}
		})
	}
}
