package command

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/reybug/TripGo/internal/infra/postgres/transaction"
)

type Repository struct{ timeout time.Duration }

func New(timeout time.Duration) *Repository { return &Repository{timeout: timeout} }
func (r *Repository) tx(ctx context.Context) (pgx.Tx, error) {
	tx, ok := transaction.FromContext(ctx)
	if !ok {
		return nil, errors.New("inbox requires a transaction")
	}
	return tx, nil
}

func (r *Repository) Lock(ctx context.Context, id uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", id.String())
	if err != nil {
		return fmt.Errorf("lock command: %w", err)
	}
	return nil
}

func (r *Repository) Find(ctx context.Context, id uuid.UUID) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	tx, err := r.tx(ctx)
	if err != nil {
		return false, err
	}
	var exists bool
	err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM processed_commands WHERE command_id = $1)", id).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("find command: %w", err)
	}
	return exists, nil
}

func (r *Repository) Save(ctx context.Context, id, tripID uuid.UUID) error {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO processed_commands(command_id, trip_id) VALUES ($1, $2)", id, tripID)
	if err != nil {
		return fmt.Errorf("save command: %w", err)
	}
	return nil
}
