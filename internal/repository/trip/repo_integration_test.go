//go:build integration

package trip_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"go.opentelemetry.io/otel/metric/noop"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	"github.com/reybug/TripGo/internal/infra/postgres/transaction"
	"github.com/reybug/TripGo/internal/infra/telemetry"
	"github.com/reybug/TripGo/internal/model"
	repository "github.com/reybug/TripGo/internal/repository/trip"
	"github.com/reybug/TripGo/internal/usecase/trip/create"
	"github.com/reybug/TripGo/internal/usecase/trip/finish"
)

func database(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL is required; use a test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	schema := pgx.Identifier{"test_" + strings.ReplaceAll(uuid.NewString(), "-", "")}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	var pool *pgxpool.Pool
	t.Cleanup(func() {
		if pool != nil {
			pool.Close()
		}
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := admin.Exec(cleanup, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
		admin.Close()
	})
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err = pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, os.DirFS("../../../migrations"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = provider.Up(ctx)
	if closeErr := sqlDB.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	return ctx, pool
}

func validTrip() model.Trip {
	return model.Trip{ID: uuid.New(), UserID: uuid.New(), DriverID: uuid.New(), Status: domain.StatusActive, StartedAt: time.Now().UTC().Truncate(time.Microsecond)}
}

func TestRepository(t *testing.T) {
	ctx, pool := database(t)
	repo := repository.New(pool, 5*time.Second)
	tx := transaction.NewManager(pool, 5*time.Second)
	value := validTrip()
	if err := tx.Do(ctx, func(ctx context.Context) error {
		if err := repo.Save(ctx, value); err != nil {
			return err
		}
		return repo.History(ctx, value, true)
	}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Fetch(ctx, value.ID, false)
	if err != nil || got.ID != value.ID || got.DriverID != value.DriverID {
		t.Fatalf("%+v %v", got, err)
	}
	busy := validTrip()
	busy.DriverID = value.DriverID
	if err := repo.Save(ctx, busy); !errors.Is(err, domain.ErrDriverBusy) {
		t.Fatalf("driver conflict: %v", err)
	}
	if _, err := repo.Fetch(ctx, uuid.New(), false); !errors.Is(err, domain.ErrTripNotFound) {
		t.Fatal(err)
	}
	if err := tx.Do(ctx, func(ctx context.Context) error {
		locked, err := repo.Fetch(ctx, value.ID, true)
		if err != nil {
			return err
		}
		if err = locked.Finish(time.Now()); err != nil {
			return err
		}
		if err = repo.Update(ctx, locked); err != nil {
			return err
		}
		return repo.History(ctx, locked, false)
	}); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Fetch(ctx, value.ID, false)
	if err != nil || got.Status != domain.StatusCompleted || got.FinishedAt == nil {
		t.Fatalf("finish %+v %v", got, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM trip_status_history WHERE trip_id=$1", value.ID).Scan(&count); err != nil || count != 2 {
		t.Fatalf("history=%d %v", count, err)
	}
}

func TestAtomicRollback(t *testing.T) {
	ctx, pool := database(t)
	repo := repository.New(pool, 5*time.Second)
	tx := transaction.NewManager(pool, 5*time.Second)
	value := validTrip()
	err := tx.Do(ctx, func(ctx context.Context) error {
		if err := repo.Save(ctx, value); err != nil {
			return err
		}
		broken := value
		broken.Status = "invalid"
		return repo.History(ctx, broken, true)
	})
	if err == nil {
		t.Fatal("expected history error")
	}
	if _, err := repo.Fetch(ctx, value.ID, false); !errors.Is(err, domain.ErrTripNotFound) {
		t.Fatalf("trip survived: %v", err)
	}
}

func TestConcurrentOperations(t *testing.T) {
	ctx, pool := database(t)
	repo := repository.New(pool, 5*time.Second)
	tx := transaction.NewManager(pool, 5*time.Second)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	metrics, err := telemetry.NewBusiness(noop.NewMeterProvider(), logger)
	if err != nil {
		t.Fatal(err)
	}
	creator, finisher := create.New(repo, tx, metrics, logger), finish.New(repo, tx, metrics, logger)
	input := model.CreateTrip{UserID: uuid.New(), DriverID: uuid.New()}
	type result struct {
		trip model.Trip
		err  error
	}
	results := make(chan result, 20)
	var workers sync.WaitGroup
	for range 20 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			value, err := creator.Execute(ctx, input)
			results <- result{trip: value, err: err}
		}()
	}
	workers.Wait()
	close(results)
	success, busy := 0, 0
	var id uuid.UUID
	for r := range results {
		switch {
		case r.err == nil:
			success++
			id = r.trip.ID
		case errors.Is(r.err, domain.ErrDriverBusy):
			busy++
		default:
			t.Fatal(r.err)
		}
	}
	if success != 1 || busy != 19 {
		t.Fatalf("created=%d busy=%d", success, busy)
	}
	errorsCh := make(chan error, 20)
	for range 20 {
		workers.Add(1)
		go func() { defer workers.Done(); _, err := finisher.Execute(ctx, id); errorsCh <- err }()
	}
	workers.Wait()
	close(errorsCh)
	success, completed := 0, 0
	for err := range errorsCh {
		switch {
		case err == nil:
			success++
		case errors.Is(err, domain.ErrTripCompleted):
			completed++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || completed != 19 {
		t.Fatalf("finished=%d completed=%d", success, completed)
	}
}

func TestTransactionLifecycle(t *testing.T) {
	ctx, pool := database(t)
	repo := repository.New(pool, 5*time.Second)
	tx := transaction.NewManager(pool, 5*time.Second)
	value := validTrip()
	failure := errors.New("cancel whole operation")
	err := tx.Do(ctx, func(ctx context.Context) error {
		outer, ok := transaction.FromContext(ctx)
		if !ok {
			t.Fatal("transaction absent")
		}
		if err := repo.Save(ctx, value); err != nil {
			return err
		}
		return tx.Do(ctx, func(inner context.Context) error {
			nested, ok := transaction.FromContext(inner)
			if !ok || nested != outer {
				t.Error("nested transaction differs")
			}
			return failure
		})
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if _, err := repo.Fetch(ctx, value.ID, false); !errors.Is(err, domain.ErrTripNotFound) {
		t.Fatal("nested rollback failed")
	}
	value = validTrip()
	func() {
		defer func() {
			if recover() != "test panic" {
				t.Error("panic was swallowed")
			}
		}()
		_ = tx.Do(ctx, func(ctx context.Context) error {
			if err := repo.Save(ctx, value); err != nil {
				t.Fatal(err)
			}
			panic("test panic")
		})
	}()
	if _, err := repo.Fetch(ctx, value.ID, false); !errors.Is(err, domain.ErrTripNotFound) {
		t.Fatal("panic rollback failed")
	}
	value = validTrip()
	err = tx.Do(ctx, func(ctx context.Context) error {
		if err := repo.Save(ctx, value); err != nil {
			return err
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		return repo.History(cancelled, value, true)
	})
	if err == nil {
		t.Fatal("cancellation was ignored")
	}
	if _, err := repo.Fetch(ctx, value.ID, false); !errors.Is(err, domain.ErrTripNotFound) {
		t.Fatal("cancelled rollback failed")
	}
}
