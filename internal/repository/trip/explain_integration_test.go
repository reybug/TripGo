//go:build integration

package trip

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func explainDatabase(t *testing.T) (context.Context, *pgxpool.Pool) {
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

func TestExplainStale(t *testing.T) {
	ctx, pool := explainDatabase(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	_, err := pool.Exec(ctx, `INSERT INTO trips (id,user_id,driver_id,start_latitude,start_longitude,end_latitude,end_longitude,price,status,started_at,finished_at)
 SELECT md5('trip-'||n)::uuid,md5('user-'||n)::uuid,md5('driver-'||n)::uuid,0,0,0,0,0,
 CASE WHEN n>5000 THEN 'completed' ELSE 'active' END,
 CASE WHEN n<=10 OR n>5000 THEN $1::timestamptz-interval '10 minutes' ELSE $1::timestamptz END,
 CASE WHEN n>5000 THEN $1::timestamptz ELSE NULL END
 FROM generate_series(1,6000) AS n`, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, "ANALYZE trips"); err != nil {
		t.Fatal(err)
	}
	query, args, err := staleQuery(now, time.Minute).Prefix("EXPLAIN (ANALYZE, BUFFERS)").ToSql()
	if err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(ctx, query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err = rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		t.Log(line)
		plan.WriteString(line)
		plan.WriteByte('\n')
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.String(), "Index Scan using trips_stale_active_idx") {
		t.Fatalf("expected index scan, got %s", plan.String())
	}
}
