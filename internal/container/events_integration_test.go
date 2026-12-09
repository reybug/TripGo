//go:build integration

package container

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/reybug/TripGo/internal/consumer/tripcommands"
	domain "github.com/reybug/TripGo/internal/domain/trip"
	pb "github.com/reybug/TripGo/internal/generated/trip/v1"
	"github.com/reybug/TripGo/internal/grpc/server"
	grpcadd "github.com/reybug/TripGo/internal/grpc/trip/addposition"
	grpccreate "github.com/reybug/TripGo/internal/grpc/trip/create"
	grpcfinish "github.com/reybug/TripGo/internal/grpc/trip/finish"
	grpcget "github.com/reybug/TripGo/internal/grpc/trip/get"
	grpclist "github.com/reybug/TripGo/internal/grpc/trip/listpositions"
	"github.com/reybug/TripGo/internal/infra/kafka"
	"github.com/reybug/TripGo/internal/infra/postgres/transaction"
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
)

const testAddress = "127.0.0.1:0"

type (
	testPoint struct {
		Latitude  float64 `json:"latitude"`
		Longitude float64 `json:"longitude"`
	}
	testBusiness struct{}
)

func (testBusiness) Created(context.Context)           {}
func (testBusiness) Completed(context.Context)         {}
func (testBusiness) Saved(context.Context)             {}
func (testBusiness) Cancel(context.Context, uuid.UUID) {}

type testEvents struct{ results chan string }

func (o *testEvents) Published(context.Context, string)              {}
func (o *testEvents) Publish(context.Context, string, time.Duration) {}
func (o *testEvents) Lag(context.Context, int64)                     {}
func (o *testEvents) Consumed(_ context.Context, result string)      { o.results <- result }
func commandSetup(t *testing.T) (context.Context, *pgxpool.Pool, *create.Usecase, *createcommand.Usecase) {
	t.Helper()
	ctx, url := isolatedURL(t)
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	repo := triprepo.New(pool, 5*time.Second)
	tx := transaction.NewManager(pool, 5*time.Second)
	uc := create.New(repo, tx, testBusiness{}, slog.New(slog.NewJSONHandler(io.Discard, nil)))
	return ctx, pool, uc, createcommand.New(uc, tx, commandrepo.New(5*time.Second))
}

func TestCommandInboxTransaction(t *testing.T) {
	ctx, pool, _, uc := commandSetup(t)
	id := uuid.New()
	data := model.CreateTrip{UserID: uuid.New(), DriverID: uuid.New(), Price: 100}
	var wg sync.WaitGroup
	results := make(chan bool, 2)
	failures := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); dup, err := uc.Execute(ctx, id, data); results <- dup; failures <- err }()
	}
	wg.Wait()
	close(results)
	close(failures)
	for err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	duplicates := 0
	for duplicate := range results {
		if duplicate {
			duplicates++
		}
	}
	if duplicates != 1 {
		t.Fatal("expected exactly one duplicate", duplicates)
	}
	var trips, inbox int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM trips").Scan(&trips); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM processed_commands").Scan(&inbox); err != nil {
		t.Fatal(err)
	}
	if trips != 1 || inbox != 1 {
		t.Fatal(trips, inbox)
	}
	conflictID := uuid.New()
	if _, err := uc.Execute(ctx, conflictID, data); err == nil {
		t.Fatal("busy driver accepted")
	}
	var exists bool
	if err := pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM processed_commands WHERE command_id=$1)", conflictID).Scan(&exists); err != nil || exists {
		t.Fatal("failed command persisted", exists, err)
	}
	if _, err := pool.Exec(ctx, "CREATE FUNCTION reject_inbox() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'inbox unavailable'; END $$; CREATE TRIGGER reject_inbox BEFORE INSERT ON processed_commands FOR EACH ROW EXECUTE FUNCTION reject_inbox()"); err != nil {
		t.Fatal(err)
	}
	if _, err := uc.Execute(ctx, uuid.New(), model.CreateTrip{UserID: uuid.New(), DriverID: uuid.New(), Price: 10}); err == nil {
		t.Fatal("expected inbox failure")
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM trips").Scan(&trips); err != nil || trips != 1 {
		t.Fatal("trip did not roll back", trips, err)
	}
}

func TestGRPCAndHTTPUseSameTrip(t *testing.T) {
	ctx, pool, c, _ := commandSetup(t)
	repo := triprepo.New(pool, time.Second)
	tx := transaction.NewManager(pool, time.Second)
	listener := bufconn.Listen(1 << 20)
	srv := grpc.NewServer()
	pb.RegisterTripServiceServer(srv, server.New(grpccreate.New(c), grpcget.New(get.New(repo)), grpcfinish.New(finish.New(repo, tx, testBusiness{}, slog.Default())), grpcadd.New(saveposition.New(repo, tx, testBusiness{}, testBusiness{}, time.Now)), grpclist.New(listpositions.New(repo))))
	go func() { _ = srv.Serve(listener) }()
	defer srv.GracefulStop()
	conn, err := grpc.NewClient("passthrough:///test", grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := pb.NewTripServiceClient(conn)
	trip, err := client.CreateTrip(ctx, &pb.CreateTripRequest{UserId: uuid.NewString(), DriverId: uuid.NewString(), StartPoint: &pb.Coordinates{Latitude: 1}, EndPoint: &pb.Coordinates{Longitude: 2}, Price: 123})
	if err != nil {
		t.Fatal(err)
	}
	got, err := get.New(repo).Execute(ctx, uuid.MustParse(trip.GetId()))
	if err != nil || got.Price != trip.GetPrice() || got.DriverID.String() != trip.GetDriverId() {
		t.Fatal(got, err)
	}
	point, err := client.AddPosition(ctx, &pb.AddPositionRequest{TripId: trip.GetId(), Coordinates: &pb.Coordinates{Latitude: 3, Longitude: 4}, RecordedAt: timestamppb.Now()})
	if err != nil {
		t.Fatal(err)
	}
	route, err := client.ListPositions(ctx, &pb.ListPositionsRequest{TripId: trip.GetId()})
	if err != nil || len(route.GetPositions()) != 1 || route.GetPositions()[0].GetId() != point.GetId() {
		t.Fatal(route, err)
	}
	finished, err := client.FinishTrip(ctx, &pb.FinishTripRequest{TripId: trip.GetId()})
	if err != nil || finished.GetStatus() != pb.TripStatus_TRIP_STATUS_COMPLETED {
		t.Fatal(finished, err)
	}
	got, err = repo.Fetch(ctx, uuid.MustParse(trip.GetId()), false)
	if err != nil || got.Status != domain.StatusCompleted {
		t.Fatal(got, err)
	}
}

func TestRealBrokerCommandsAndEvent(t *testing.T) {
	brokers := os.Getenv("TEST_BROKER_BROKERS")
	if brokers == "" {
		t.Skip("TEST_BROKER_BROKERS is required for real Kafka integration")
	}
	_, pool, createUC, commandUC := commandSetup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client, err := kgo.NewClient(kgo.SeedBrokers(strings.Split(brokers, ",")...))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	admin := kadm.NewClient(client)
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	commands, events, dlq, group := "lab04-commands-"+suffix, "lab04-events-"+suffix, "lab04-dlq-"+suffix, "lab04-group-"+suffix
	topics := []string{commands, events, dlq}
	created, err := admin.CreateTopics(ctx, 3, 1, nil, topics...)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range created {
		if v.Err != nil {
			t.Fatal(v.Err)
		}
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		_, _ = admin.DeleteTopics(cleanup, topics...)
		_, _ = admin.DeleteGroups(cleanup, group)
	}()
	observer := &testEvents{results: make(chan string, 16)}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	producer, err := kafka.NewProducer(strings.Split(brokers, ","), 5*time.Second, observer)
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close()
	consumer := kafka.NewConsumer(kafka.ConsumerConfig{Brokers: strings.Split(brokers, ","), Topic: commands, Group: group, Workers: 4, Timeout: 5 * time.Second, ReconnectInterval: time.Second, LagInterval: time.Second}, tripcommands.New(commandUC, producer, observer, logger, dlq), observer, logger)
	consumer.Start(ctx)
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if err := consumer.Shutdown(cleanup); err != nil {
			t.Error(err)
		}
	}()
	commandID, driver := uuid.New(), uuid.New()
	raw, err := json.Marshal(map[string]any{"command_id": commandID, "user_id": uuid.New(), "driver_id": driver, "start_point": testPoint{Latitude: 1, Longitude: 2}, "end_point": testPoint{Latitude: 3, Longitude: 4}, "price": 100, "issued_at": time.Now().UTC()})
	if err != nil {
		t.Fatal(err)
	}
	records := []*kgo.Record{{Topic: commands, Key: []byte(driver.String()), Value: raw}, {Topic: commands, Key: []byte(driver.String()), Value: raw}, {Topic: commands, Key: []byte(driver.String()), Value: []byte("{broken")}, {Topic: commands, Key: []byte(driver.String()), Value: raw}}
	for _, record := range records {
		if err := client.ProduceSync(ctx, record).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	outcomes := map[string]int{}
	for range 4 {
		select {
		case v := <-observer.results:
			outcomes[v]++
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if outcomes["ok"] != 1 || outcomes["duplicate"] != 2 || outcomes["dlq"] != 1 {
		t.Fatal(outcomes)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM trips").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	reader, err := kgo.NewClient(kgo.SeedBrokers(strings.Split(brokers, ",")...), kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{dlq: {0: kgo.NewOffset().AtStart(), 1: kgo.NewOffset().AtStart(), 2: kgo.NewOffset().AtStart()}, events: {0: kgo.NewOffset().AtStart(), 1: kgo.NewOffset().AtStart(), 2: kgo.NewOffset().AtStart()}}))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	trip, err := createUC.Execute(ctx, model.CreateTrip{UserID: uuid.New(), DriverID: uuid.New(), Price: 1450})
	if err != nil {
		t.Fatal(err)
	}
	repo := triprepo.New(pool, time.Second)
	finishUC := complete.New(finish.New(repo, transaction.NewManager(pool, time.Second), testBusiness{}, logger), tripevents.New(producer, observer, logger, events))
	if _, err = finishUC.Execute(ctx, trip.ID); err != nil {
		t.Fatal(err)
	}
	assertBrokerRecords(t, ctx, reader, dlq, events, trip.ID)
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		lags, err := admin.Lag(ctx, group)
		if err == nil && lags.Error() == nil {
			if lags[group].Lag.Total() == 0 {
				break
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("offsets not committed", ctx.Err())
		case <-ticker.C:
		}
	}
	t.Logf("Kafka: valid=1 duplicate=2 dlq=1; trips=1; event trip_id=%s; group lag=0", trip.ID)
}

func assertBrokerRecords(t *testing.T, ctx context.Context, reader *kgo.Client, dlq, events string, tripID uuid.UUID) {
	t.Helper()
	seenEvent, seenDLQ := false, false
	for !seenEvent || !seenDLQ {
		fetches := reader.PollRecords(ctx, 10)
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		if errs := fetches.Errors(); len(errs) > 0 {
			t.Fatal(errs)
		}
		fetches.EachRecord(func(record *kgo.Record) {
			if record.Topic == dlq {
				seenDLQ = true
				if string(record.Value) != "{broken" {
					t.Error("DLQ changed original payload")
				}
				headers := map[string]string{}
				for _, h := range record.Headers {
					headers[h.Key] = string(h.Value)
				}
				for _, key := range []string{"dlq.reason", "dlq.error", "dlq.original_topic", "dlq.original_partition", "dlq.original_offset", "dlq.occurred_at"} {
					if headers[key] == "" {
						t.Error("missing", key)
					}
				}
			}
			if record.Topic == events {
				seenEvent = true
				var event tripevents.Event
				if err := json.Unmarshal(record.Value, &event); err != nil {
					t.Error(err)
				}
				if event.TripID != tripID || string(record.Key) != tripID.String() {
					t.Error("wrong event")
				}
			}
		})
	}
}
