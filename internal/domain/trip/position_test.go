package trip_test

import (
	"testing"
	"time"

	"github.com/reybug/TripGo/internal/domain/trip"
)

func TestPositionValidation(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, tc := range []struct {
		name    string
		data    trip.PositionData
		invalid bool
	}{
		{"valid", trip.PositionData{RecordedAt: now}, false},
		{"old", trip.PositionData{RecordedAt: now.Add(-time.Hour)}, false},
		{"boundary", trip.PositionData{RecordedAt: now.Add(time.Minute)}, false},
		{"future", trip.PositionData{RecordedAt: now.Add(time.Minute + time.Nanosecond)}, true},
		{"zero", trip.PositionData{}, true},
		{"latitude", trip.PositionData{RecordedAt: now, Coordinates: trip.Coordinates{Latitude: 91}}, true},
		{"longitude", trip.PositionData{RecordedAt: now, Coordinates: trip.Coordinates{Longitude: -181}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.data.Validate(now); (err != nil) != tc.invalid {
				t.Fatalf("error=%v invalid=%v", err, tc.invalid)
			}
		})
	}
}
