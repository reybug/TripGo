package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/reybug/TripGo/internal/config"
	api "github.com/reybug/TripGo/internal/generated"
	"github.com/reybug/TripGo/internal/http/middleware"
	"github.com/reybug/TripGo/internal/http/server"
	createhttp "github.com/reybug/TripGo/internal/http/trip/create"
	finishhttp "github.com/reybug/TripGo/internal/http/trip/finish"
	gethttp "github.com/reybug/TripGo/internal/http/trip/get"
	"github.com/reybug/TripGo/internal/infra/postgres"
	"github.com/reybug/TripGo/internal/infra/postgres/transaction"
	"github.com/reybug/TripGo/internal/infra/telemetry"
	triprepo "github.com/reybug/TripGo/internal/repository/trip"
	"github.com/reybug/TripGo/internal/usecase/trip/create"
	"github.com/reybug/TripGo/internal/usecase/trip/finish"
	"github.com/reybug/TripGo/internal/usecase/trip/get"
)

type App struct {
	server    *http.Server
	pool      *pgxpool.Pool
	providers *telemetry.Providers
	logger    *slog.Logger
}

func New(ctx context.Context, c config.Config) (app *App, err error) {
	logger := telemetry.NewLogger(os.Stdout, c.LogLevel, c.ServiceName)
	providers, err := telemetry.New(ctx, c, logger)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), c.ShutdownTimeout)
			defer cancel()
			err = errors.Join(err, providers.Shutdown(cleanup))
		}
	}()
	pc, err := pgxpool.ParseConfig(c.DatabaseURL)
	if err != nil {
		return nil, errors.New("invalid DATABASE_URL")
	}
	pc.MaxConns, pc.MinConns = c.MaxConns, c.MinConns
	pc.MaxConnLifetime, pc.ConnConfig.ConnectTimeout = c.MaxConnLifetime, c.ConnectTimeout
	pc.ConnConfig.Tracer, err = postgres.NewTracer(providers.Traces, providers.Metrics)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, fmt.Errorf("database pool: %w", err)
	}
	defer func() {
		if err != nil {
			pool.Close()
		}
	}()
	ping, cancel := context.WithTimeout(ctx, c.ConnectTimeout)
	err = pool.Ping(ping)
	cancel()
	if err != nil {
		return nil, fmt.Errorf("database startup ping: %w", err)
	}
	business, err := telemetry.NewBusiness(providers.Metrics, logger)
	if err != nil {
		return nil, err
	}
	repo := triprepo.New(pool, c.QueryTimeout)
	if err = business.RegisterActive(repo.ActiveCount); err != nil {
		return nil, err
	}
	tx := transaction.NewManager(pool, c.QueryTimeout)
	schema, err := api.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("API schema: %w", err)
	}
	cHandler := createhttp.New(create.New(repo, tx, business, logger), schema.Components.Schemas["TripData"].Value, logger)
	gHandler := gethttp.New(get.New(repo), logger)
	fHandler := finishhttp.New(finish.New(repo, tx, business, logger), logger)
	adapter := server.New(cHandler, gHandler, fHandler, pool, c.QueryTimeout, logger)
	router := chi.NewRouter()
	api.HandlerWithOptions(adapter, api.ChiServerOptions{BaseRouter: router, ErrorHandlerFunc: adapter.Invalid})
	metrics, err := middleware.NewMetrics(providers.Metrics)
	if err != nil {
		return nil, err
	}
	httpServer := &http.Server{Addr: c.HTTPAddr, Handler: middleware.Wrap(router, logger, providers.Traces, metrics), ReadTimeout: c.ReadTimeout, ReadHeaderTimeout: c.ReadHeaderTimeout, WriteTimeout: c.WriteTimeout, IdleTimeout: c.IdleTimeout}
	return &App{server: httpServer, pool: pool, providers: providers, logger: logger}, nil
}

func (a *App) Run(ctx context.Context) error {
	a.logger.InfoContext(ctx, "HTTP server starting", "address", a.server.Addr)
	if err := a.server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("HTTP server: %w", err)
	}
	return nil
}

func (a *App) Shutdown(ctx context.Context) error {
	a.logger.InfoContext(ctx, "shutdown started")
	if err := a.server.Shutdown(ctx); err != nil {
		return fmt.Errorf("HTTP shutdown: %w", err)
	}
	defer a.pool.Close()
	if err := a.providers.Shutdown(ctx); err != nil {
		a.logger.ErrorContext(ctx, "telemetry shutdown", "error", err)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	a.logger.InfoContext(ctx, "shutdown completed")
	return nil
}
