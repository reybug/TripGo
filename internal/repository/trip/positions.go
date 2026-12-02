package trip

import (
	"context"
	"fmt"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/google/uuid"

	"github.com/reybug/TripGo/internal/model"
)

func (r *Repository) SavePosition(ctx context.Context, p model.Position) (model.Position, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	query, args, err := builder().Insert("trip_positions").Columns("trip_id", "latitude", "longitude", "recorded_at").Values(p.TripID, p.Coordinates.Latitude, p.Coordinates.Longitude, p.RecordedAt).Suffix("RETURNING id").ToSql()
	if err != nil {
		return p, fmt.Errorf("build save position: %w", err)
	}
	if err = r.executor(ctx).QueryRow(ctx, query, args...).Scan(&p.ID); err != nil {
		return p, fmt.Errorf("save position: %w", err)
	}
	return p, nil
}

func (r *Repository) UpdateLastPosition(ctx context.Context, id uuid.UUID, at time.Time) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	query, args, err := builder().Update("trips").Set("last_position_at", sq.Expr("GREATEST(last_position_at, ?)", at)).Set("updated_at", sq.Expr("now()")).Where(sq.Eq{"id": id}).ToSql()
	if err != nil {
		return fmt.Errorf("build last position: %w", err)
	}
	if _, err = r.executor(ctx).Exec(ctx, query, args...); err != nil {
		return fmt.Errorf("update last position: %w", err)
	}
	return nil
}

func (r *Repository) Positions(ctx context.Context, id uuid.UUID) ([]model.Position, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	query, args, err := builder().Select("id", "trip_id", "latitude", "longitude", "recorded_at").From("trip_positions").Where(sq.Eq{"trip_id": id}).OrderBy("recorded_at", "id").ToSql()
	if err != nil {
		return nil, fmt.Errorf("build route: %w", err)
	}
	rows, err := r.executor(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("fetch route: %w", err)
	}
	defer rows.Close()
	result := make([]model.Position, 0)
	for rows.Next() {
		var value model.Position
		if err = rows.Scan(&value.ID, &value.TripID, &value.Coordinates.Latitude, &value.Coordinates.Longitude, &value.RecordedAt); err != nil {
			return nil, fmt.Errorf("scan position: %w", err)
		}
		value.RecordedAt = value.RecordedAt.UTC()
		result = append(result, value)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("read route: %w", err)
	}
	return result, nil
}

func (r *Repository) Stale(ctx context.Context, now time.Time, age time.Duration) ([]model.StaleTrip, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	query, args, err := staleQuery(now, age).ToSql()
	if err != nil {
		return nil, fmt.Errorf("build stale trips: %w", err)
	}
	rows, err := r.executor(ctx).Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("fetch stale trips: %w", err)
	}
	defer rows.Close()
	result := make([]model.StaleTrip, 0)
	for rows.Next() {
		var value model.StaleTrip
		if err = rows.Scan(&value.TripID, &value.DriverID, &value.LastSeen); err != nil {
			return nil, fmt.Errorf("scan stale trip: %w", err)
		}
		result = append(result, value)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("read stale trips: %w", err)
	}
	return result, nil
}

func staleQuery(now time.Time, age time.Duration) sq.SelectBuilder {
	return builder().Select("id", "driver_id", "COALESCE(last_position_at, started_at)").From("trips").Where("status = 'active'").Where(sq.Expr("COALESCE(last_position_at, started_at) < ?::timestamptz - (? * interval '1 second')", now, age.Seconds())).OrderBy("COALESCE(last_position_at, started_at)", "id")
}

func (r *Repository) StillStale(ctx context.Context, value model.StaleTrip, now time.Time, age time.Duration) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	sub := staleQuery(now, age).Columns().Where(sq.Eq{"id": value.TripID}).Where(sq.Expr("COALESCE(last_position_at, started_at) = ?", value.LastSeen))
	query, args, err := builder().Select().Column(sq.Expr("EXISTS (?)", sub)).ToSql()
	if err != nil {
		return false, fmt.Errorf("build stale check: %w", err)
	}
	var exists bool
	if err = r.executor(ctx).QueryRow(ctx, query, args...).Scan(&exists); err != nil {
		return false, fmt.Errorf("check stale trip: %w", err)
	}
	return exists, nil
}
