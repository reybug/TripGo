package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	"github.com/reybug/TripGo/internal/config"
	"github.com/reybug/TripGo/internal/consumer/tripcommands"
	"github.com/reybug/TripGo/internal/gateway/push"
	api "github.com/reybug/TripGo/internal/generated"
	trippb "github.com/reybug/TripGo/internal/generated/trip/v1"
	grpcmiddleware "github.com/reybug/TripGo/internal/grpc/middleware"
	grpcserver "github.com/reybug/TripGo/internal/grpc/server"
	grpcadd "github.com/reybug/TripGo/internal/grpc/trip/addposition"
	grpccreate "github.com/reybug/TripGo/internal/grpc/trip/create"
	grpcfinish "github.com/reybug/TripGo/internal/grpc/trip/finish"
	grpcget "github.com/reybug/TripGo/internal/grpc/trip/get"
	grpclist "github.com/reybug/TripGo/internal/grpc/trip/listpositions"
	"github.com/reybug/TripGo/internal/http/middleware"
	"github.com/reybug/TripGo/internal/http/server"
	createhttp "github.com/reybug/TripGo/internal/http/trip/create"
	finishhttp "github.com/reybug/TripGo/internal/http/trip/finish"
	gethttp "github.com/reybug/TripGo/internal/http/trip/get"
	listhttp "github.com/reybug/TripGo/internal/http/trip/listpositions"
	savehttp "github.com/reybug/TripGo/internal/http/trip/saveposition"
	"github.com/reybug/TripGo/internal/infra/clock"
	"github.com/reybug/TripGo/internal/infra/kafka"
	"github.com/reybug/TripGo/internal/infra/postgres"
	"github.com/reybug/TripGo/internal/infra/postgres/transaction"
	"github.com/reybug/TripGo/internal/infra/telemetry"
	"github.com/reybug/TripGo/internal/model"
	"github.com/reybug/TripGo/internal/producer/tripevents"
	commandrepo "github.com/reybug/TripGo/internal/repository/command"
	triprepo "github.com/reybug/TripGo/internal/repository/trip"
	"github.com/reybug/TripGo/internal/usecase/trip/complete"
	"github.com/reybug/TripGo/internal/usecase/trip/create"
	"github.com/reybug/TripGo/internal/usecase/trip/createcommand"
	"github.com/reybug/TripGo/internal/usecase/trip/finish"
	"github.com/reybug/TripGo/internal/usecase/trip/get"
	"github.com/reybug/TripGo/internal/usecase/trip/listpositions"
	"github.com/reybug/TripGo/internal/usecase/trip/saveposition"
	"github.com/reybug/TripGo/internal/worker/positions"
)

type positionGateway interface {
	RequestPosition(context.Context, model.StaleTrip) error
	Close()
}
type App struct {
	grpcServer *grpc.Server
	grpcAddr   string
	grpcHealth *health.Server
	consumer   *kafka.Consumer
	producer   *kafka.Producer
	positions  *positions.Pool
	push       positionGateway
	server     *http.Server
	pool       *pgxpool.Pool
	providers  *telemetry.Providers
	logger     *slog.Logger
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

	positionMetrics, err := telemetry.NewPositions(providers.Metrics)
	if err != nil {
		return nil, err
	}
	clientMetrics, err := telemetry.NewRPC(providers.Metrics, "client")
	if err != nil {
		return nil, err
	}
	var pushGateway positionGateway
	if c.PushTransport == "http" {
		pushGateway, err = push.NewHTTP(c.PushHTTPURL, c.PushRequestTimeout, c.IdleTimeout, providers.Traces)
	} else {
		pushGateway, err = push.New(c.PushGRPCAddr, c.PushRequestTimeout, providers.Traces, clientMetrics, logger)
	}
	if err != nil {
		return nil, err
	}
	ticker := clock.NewTicker(c.PositionCheckInterval)
	defer func() {
		if err != nil {
			ticker.Stop()
			pushGateway.Close()
		}
	}()
	positionPool, err := positions.New(positions.Dependencies{Repository: repo, Gateway: pushGateway, Ticker: ticker, Observer: positionMetrics, Tracer: providers.Traces.Tracer("tripgo.positions"), Logger: logger, Now: time.Now}, positions.Config{Workers: c.PositionWorkers, QueueSize: c.PositionQueueSize, StaleAfter: c.PositionStaleAfter, RequestTimeout: c.PushRequestTimeout})
	if err != nil {
		return nil, err
	}
	if err = positionMetrics.RegisterPool(positionPool.QueueSize, positionPool.Active); err != nil {
		return nil, err
	}
	eventMetrics, err := telemetry.NewEvents(providers.Metrics)
	if err != nil {
		return nil, err
	}
	producer, err := kafka.NewProducer(c.Brokers, c.BrokerTimeout, eventMetrics)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			producer.Close()
		}
	}()
	createUC := create.New(repo, tx, business, logger)
	finishUC := complete.New(finish.New(repo, tx, business, logger), tripevents.New(producer, eventMetrics, logger, c.EventsTopic))
	getUC := get.New(repo)
	saveUC := saveposition.New(repo, tx, positionPool, positionMetrics, time.Now)
	listUC := listpositions.New(repo)
	commands := tripcommands.New(createcommand.New(createUC, tx, commandrepo.New(c.QueryTimeout)), producer, eventMetrics, logger, c.DLQTopic)
	consumer := kafka.NewConsumer(kafka.ConsumerConfig{Brokers: c.Brokers, Topic: c.CommandsTopic, Group: c.ConsumerGroup, Workers: c.ConsumerWorkers, Timeout: c.BrokerTimeout, ReconnectInterval: c.ConsumerReconnectInterval, LagInterval: c.ConsumerLagInterval}, commands, eventMetrics, logger)
	rpcMetrics, err := telemetry.NewRPC(providers.Metrics, "server")
	if err != nil {
		return nil, err
	}
	grpcServer := grpc.NewServer(grpc.StatsHandler(otelgrpc.NewServerHandler(otelgrpc.WithTracerProvider(providers.Traces), otelgrpc.WithMeterProvider(metricnoop.NewMeterProvider()))), grpc.ChainUnaryInterceptor(grpcmiddleware.Observe(logger, rpcMetrics), grpcmiddleware.Recover))
	trippb.RegisterTripServiceServer(grpcServer, grpcserver.New(grpccreate.New(createUC), grpcget.New(getUC), grpcfinish.New(finishUC), grpcadd.New(saveUC), grpclist.New(listUC)))
	grpcHealth := health.NewServer()
	grpcHealth.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	grpcHealth.SetServingStatus(trippb.TripService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(grpcServer, grpcHealth)
	reflection.Register(grpcServer)
	adapter := server.New(createhttp.New(createUC, schema.Components.Schemas["TripData"].Value, logger), gethttp.New(getUC, logger), finishhttp.New(finishUC, logger), pool, c.QueryTimeout, logger)
	adapter.SetPositions(savehttp.New(saveUC, schema.Components.Schemas["PositionData"].Value, logger), listhttp.New(listUC, logger))
	router := chi.NewRouter()
	api.HandlerWithOptions(adapter, api.ChiServerOptions{BaseRouter: router, ErrorHandlerFunc: adapter.Invalid})
	metrics, err := middleware.NewMetrics(providers.Metrics)
	if err != nil {
		return nil, err
	}
	httpServer := &http.Server{Addr: c.HTTPAddr, Handler: middleware.Wrap(router, logger, providers.Traces, metrics), ReadTimeout: c.ReadTimeout, ReadHeaderTimeout: c.ReadHeaderTimeout, WriteTimeout: c.WriteTimeout, IdleTimeout: c.IdleTimeout}
	positionPool.Start(context.WithoutCancel(ctx))
	consumer.Start(context.WithoutCancel(ctx))
	return &App{grpcServer: grpcServer, grpcAddr: c.GRPCAddr, grpcHealth: grpcHealth, consumer: consumer, producer: producer, positions: positionPool, push: pushGateway, server: httpServer, pool: pool, providers: providers, logger: logger}, nil
}

func (a *App) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", a.grpcAddr)
	if err != nil {
		return fmt.Errorf("gRPC listen: %w", err)
	}
	defer func() { _ = listener.Close() }()
	a.logger.InfoContext(ctx, "servers starting", "http", a.server.Addr, "grpc", listener.Addr())
	failed := make(chan error, 2)
	go func() {
		err := a.grpcServer.Serve(listener)
		if errors.Is(err, grpc.ErrServerStopped) {
			err = nil
		}
		failed <- err
	}()
	go func() {
		err := a.server.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		failed <- err
	}()
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		return nil
	}
}

func (a *App) Shutdown(ctx context.Context) error {
	a.logger.InfoContext(ctx, "shutdown started")
	a.grpcHealth.Shutdown()
	var wg sync.WaitGroup
	failures := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := a.server.Shutdown(ctx); err != nil {
			_ = a.server.Close()
			failures <- err
		}
	}()
	go func() {
		defer wg.Done()
		done := make(chan struct{})
		go func() { a.grpcServer.GracefulStop(); close(done) }()
		select {
		case <-done:
		case <-ctx.Done():
			a.grpcServer.Stop()
			<-done
			failures <- ctx.Err()
		}
	}()
	wg.Wait()
	close(failures)
	var result error
	for err := range failures {
		result = errors.Join(result, err)
	}
	result = errors.Join(result, a.consumer.Shutdown(ctx), a.positions.Shutdown(ctx))
	a.push.Close()
	a.producer.Close()
	a.pool.Close()
	result = errors.Join(result, a.providers.Shutdown(ctx))
	if result == nil {
		a.logger.InfoContext(ctx, "shutdown completed")
	}
	return result
}
