//go:build integration

package trip_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	"github.com/reybug/TripGo/internal/infra/postgres/transaction"
	"github.com/reybug/TripGo/internal/model"
	repository "github.com/reybug/TripGo/internal/repository/trip"
)

func TestPositionFlow(t *testing.T) {
	ctx, pool := database(t)
	repo := repository.New(pool, 5*time.Second)
	tx := transaction.NewManager(pool, 5*time.Second)
	trip := validTrip()
	trip.StartedAt = time.Now().Add(-time.Hour).UTC().Truncate(time.Microsecond)
	if err := repo.Save(ctx, trip); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	var ids []int64
	for _, at := range []time.Time{now, now.Add(-time.Minute), now} {
		err := tx.Do(ctx, func(ctx context.Context) error {
			value, err := repo.SavePosition(ctx, model.Position{TripID: trip.ID, RecordedAt: at})
			if err != nil {
				return err
			}
			ids = append(ids, value.ID)
			return repo.UpdateLastPosition(ctx, trip.ID, at)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.Fetch(ctx, trip.ID, false)
	if err != nil || got.LastPositionAt == nil || !got.LastPositionAt.Equal(now) {
		t.Fatalf("monotonic timestamp %+v %v", got, err)
	}
	route, err := repo.Positions(ctx, trip.ID)
	if err != nil || len(route) != 3 {
		t.Fatalf("route %+v %v", route, err)
	}
	if route[0].ID != ids[1] || route[1].ID != ids[0] || route[2].ID != ids[2] {
		t.Fatal("route is not sorted by time then id")
	}
}

func TestPositionRollback(t *testing.T) {
	ctx, pool := database(t)
	repo := repository.New(pool, 5*time.Second)
	tx := transaction.NewManager(pool, 5*time.Second)
	trip := validTrip()
	if err := repo.Save(ctx, trip); err != nil {
		t.Fatal(err)
	}
	err := tx.Do(ctx, func(ctx context.Context) error {
		if _, err := repo.SavePosition(ctx, model.Position{TripID: trip.ID, RecordedAt: time.Now()}); err != nil {
			return err
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		return repo.UpdateLastPosition(cancelled, trip.ID, time.Now())
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("update did not fail: %v", err)
	}
	points, err := repo.Positions(ctx, trip.ID)
	if err != nil || len(points) != 0 {
		t.Fatalf("insert survived rollback %+v %v", points, err)
	}
	got, err := repo.Fetch(ctx, trip.ID, false)
	if err != nil || got.LastPositionAt != nil {
		t.Fatalf("timestamp survived rollback %+v %v", got, err)
	}
}

func TestStaleSelection(t *testing.T) {
	ctx, pool := database(t)
	repo := repository.New(pool, 5*time.Second)
	now := time.Now().UTC().Truncate(time.Microsecond)
	values := []model.Trip{validTrip(), validTrip(), validTrip(), validTrip()}
	for i := range values {
		values[i].StartedAt = now.Add(-10 * time.Minute)
		if i == 1 {
			values[i].StartedAt = now
		}
		if err := repo.Save(ctx, values[i]); err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			if err := values[i].Finish(now); err != nil {
				t.Fatal(err)
			}
			if err := repo.Update(ctx, values[i]); err != nil {
				t.Fatal(err)
			}
		}
		if i == 3 {
			if err := repo.UpdateLastPosition(ctx, values[i].ID, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	stale, err := repo.Stale(ctx, now, time.Minute)
	if err != nil || len(stale) != 1 || stale[0].TripID != values[0].ID {
		t.Fatalf("selection %+v %v", stale, err)
	}
	if ok, err := repo.StillStale(ctx, stale[0], now, time.Minute); err != nil || !ok {
		t.Fatalf("stale validation %v %v", ok, err)
	}
	if err := repo.UpdateLastPosition(ctx, values[0].ID, now); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.StillStale(ctx, stale[0], now, time.Minute); err != nil || ok {
		t.Fatalf("old snapshot sent after coordinate %v %v", ok, err)
	}
	if _, err := repo.Fetch(ctx, uuid.New(), false); !errors.Is(err, domain.ErrTripNotFound) {
		t.Fatal(err)
	}
}
