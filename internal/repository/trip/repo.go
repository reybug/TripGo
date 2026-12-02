package trip

import (
	"context"
	"errors"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	domain "github.com/reybug/TripGo/internal/domain/trip"
	"github.com/reybug/TripGo/internal/infra/postgres/transaction"
	"github.com/reybug/TripGo/internal/model"
)

type Repository struct {
	pool    *pgxpool.Pool
	timeout time.Duration
}

func New(pool *pgxpool.Pool, timeout time.Duration) *Repository {
	return &Repository{pool: pool, timeout: timeout}
}

func builder() sq.StatementBuilderType { return sq.StatementBuilder.PlaceholderFormat(sq.Dollar) }

func (r *Repository) Save(ctx context.Context, t model.Trip) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	query, args, err := builder().Insert("trips").Columns("id", "user_id", "driver_id", "start_latitude", "start_longitude", "end_latitude", "end_longitude", "price", "status", "started_at").Values(t.ID, t.UserID, t.DriverID, t.StartPoint.Latitude, t.StartPoint.Longitude, t.EndPoint.Latitude, t.EndPoint.Longitude, t.Price, t.Status, t.StartedAt).ToSql()
	if err != nil {
		return fmt.Errorf("build insert trip: %w", err)
	}
	_, err = r.executor(ctx).Exec(ctx, query, args...)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "trips_active_driver_idx" {
		return domain.ErrDriverBusy
	}
	if err != nil {
		return fmt.Errorf("insert trip: %w", err)
	}
	return nil
}

func (r *Repository) Fetch(ctx context.Context, id uuid.UUID, lock bool) (model.Trip, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	q := builder().Select("id", "user_id", "driver_id", "start_latitude", "start_longitude", "end_latitude", "end_longitude", "price", "status", "started_at", "finished_at", "last_position_at").From("trips").Where(sq.Eq{"id": id})
	if lock {
		q = q.Suffix("FOR UPDATE")
	}
	query, args, err := q.ToSql()
	if err != nil {
		return model.Trip{}, fmt.Errorf("build get trip: %w", err)
	}
	var t model.Trip
	err = r.executor(ctx).QueryRow(ctx, query, args...).Scan(&t.ID, &t.UserID, &t.DriverID, &t.StartPoint.Latitude, &t.StartPoint.Longitude, &t.EndPoint.Latitude, &t.EndPoint.Longitude, &t.Price, &t.Status, &t.StartedAt, &t.FinishedAt, &t.LastPositionAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, domain.ErrTripNotFound
	}
	if err != nil {
		return t, fmt.Errorf("get trip: %w", err)
	}
	t.StartedAt = t.StartedAt.UTC()
	if t.FinishedAt != nil {
		v := t.FinishedAt.UTC()
		t.FinishedAt = &v
	}
	if t.LastPositionAt != nil {
		v := t.LastPositionAt.UTC()
		t.LastPositionAt = &v
	}
	return t, nil
}

func (r *Repository) Update(ctx context.Context, t model.Trip) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	query, args, err := builder().Update("trips").Set("status", t.Status).Set("finished_at", t.FinishedAt).Set("updated_at", t.FinishedAt).Where(sq.Eq{"id": t.ID}).ToSql()
	if err != nil {
		return fmt.Errorf("build finish trip: %w", err)
	}
	if _, err = r.executor(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("finish trip: %w", err)
	}
	return nil
}

func (r *Repository) History(ctx context.Context, t model.Trip, created bool) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var from *domain.Status
	at := t.StartedAt
	if !created {
		s := domain.StatusActive
		from = &s
		at = *t.FinishedAt
	}
	query, args, err := builder().Insert("trip_status_history").Columns("trip_id", "from_status", "to_status", "changed_at").Values(t.ID, from, t.Status, at).ToSql()
	if err != nil {
		return fmt.Errorf("build history: %w", err)
	}
	if _, err = r.executor(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("insert history: %w", err)
	}
	return nil
}

func (r *Repository) executor(ctx context.Context) executor {
	if tx, ok := transaction.FromContext(ctx); ok {
		return tx
	}
	return r.pool
}

func (r *Repository) ActiveCount(ctx context.Context) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	query, args, err := builder().Select("count(*)").From("trips").Where(sq.Eq{"status": domain.StatusActive}).ToSql()
	if err != nil {
		return 0, fmt.Errorf("build active count: %w", err)
	}
	var count int64
	if err = r.executor(ctx).QueryRow(ctx, query, args...).Scan(&count); err != nil {
		return 0, fmt.Errorf("count active: %w", err)
	}
	return count, nil
}
