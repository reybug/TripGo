package positions_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"

	"github.com/reybug/TripGo/internal/model"
	"github.com/reybug/TripGo/internal/worker/positions"
)

const (
	resultQueued    = "queued"
	resultDuplicate = "duplicate"
	resultDropped   = "dropped"
	resultOK        = "ok"
	resultError     = "error"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

type manualTicker struct {
	ticks   chan time.Time
	stopped chan struct{}
	once    sync.Once
}

func (t *manualTicker) Ticks() <-chan time.Time { return t.ticks }
func (t *manualTicker) Stop()                   { t.once.Do(func() { close(t.stopped) }) }

type fixture struct {
	repo            *Mockrepository
	push            *Mockgateway
	pool            *positions.Pool
	ticker          *manualTicker
	checks, results chan string
	ctx             context.Context
	cancel          context.CancelFunc
}

func setup(t *testing.T, workers, capacity int, tracers ...trace.Tracer) *fixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	f := &fixture{repo: NewMockrepository(ctrl), push: NewMockgateway(ctrl), ticker: &manualTicker{ticks: make(chan time.Time, 8), stopped: make(chan struct{})}, checks: make(chan string, 100), results: make(chan string, 100)}
	metrics := NewMockobserver(ctrl)
	metrics.EXPECT().Check(gomock.Any(), gomock.Any()).Do(func(_ context.Context, result string) { f.checks <- result }).AnyTimes()
	metrics.EXPECT().Request(gomock.Any(), gomock.Any(), gomock.Any()).Do(func(_ context.Context, result string, _ time.Duration) { f.results <- result }).AnyTimes()
	f.repo.EXPECT().StillStale(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(true, nil).AnyTimes()
	tracer := noop.NewTracerProvider().Tracer("test")
	if len(tracers) > 0 {
		tracer = tracers[0]
	}
	var err error
	f.pool, err = positions.New(positions.Dependencies{Repository: f.repo, Gateway: f.push, Ticker: f.ticker, Observer: metrics, Tracer: tracer, Logger: slog.New(slog.NewJSONHandler(io.Discard, nil)), Now: func() time.Time { return time.Unix(1000, 0) }}, positions.Config{Workers: workers, QueueSize: capacity, StaleAfter: time.Minute, RequestTimeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	f.ctx, f.cancel = context.WithCancel(context.Background())
	f.pool.Start(f.ctx)
	t.Cleanup(func() {
		f.cancel()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := f.pool.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	return f
}

func waitResult(t *testing.T, ch <-chan string) string {
	t.Helper()
	select {
	case result := <-ch:
		return result
	case <-time.After(3 * time.Second):
		t.Fatal("event not received")
		return ""
	}
}

func job() model.StaleTrip {
	return model.StaleTrip{TripID: uuid.New(), DriverID: uuid.New(), LastSeen: time.Unix(1, 0)}
}

func TestDuplicateAndCoordinateCancellation(t *testing.T) {
	f := setup(t, 1, 4)
	first, second := job(), job()
	second.LastSeen = time.Unix(2, 0)
	started, release := make(chan struct{}), make(chan struct{})
	f.repo.EXPECT().Stale(gomock.Any(), gomock.Any(), gomock.Any()).Return([]model.StaleTrip{first, second}, nil)
	f.push.EXPECT().RequestPosition(gomock.Any(), first).DoAndReturn(func(ctx context.Context, _ model.StaleTrip) error {
		close(started)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	f.ticker.ticks <- time.Unix(1000, 0)
	for range 2 {
		if waitResult(t, f.checks) != resultQueued {
			t.Fatal("not queued")
		}
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not start")
	}
	f.repo.EXPECT().Stale(gomock.Any(), gomock.Any(), gomock.Any()).Return([]model.StaleTrip{second}, nil)
	f.ticker.ticks <- time.Unix(1030, 0)
	if waitResult(t, f.checks) != resultDuplicate {
		t.Fatal("duplicate admitted")
	}
	f.pool.Cancel(f.ctx, second.TripID)
	if f.pool.QueueSize() != 0 {
		t.Fatal("cancelled item remains queued")
	}
	if waitResult(t, f.results) != resultDropped {
		t.Fatal("cancellation not counted")
	}
	close(release)
	if waitResult(t, f.results) != resultOK {
		t.Fatal("first job failed")
	}
}

func TestPushErrorDoesNotKillWorker(t *testing.T) {
	f := setup(t, 1, 4)
	first, second := job(), job()
	f.repo.EXPECT().Stale(gomock.Any(), gomock.Any(), gomock.Any()).Return([]model.StaleTrip{first, second}, nil)
	f.push.EXPECT().RequestPosition(gomock.Any(), gomock.Any()).Return(errors.New("push unavailable"))
	f.push.EXPECT().RequestPosition(gomock.Any(), gomock.Any()).Return(nil)
	f.ticker.ticks <- time.Unix(1000, 0)
	if waitResult(t, f.results) != resultError || waitResult(t, f.results) != resultOK {
		t.Fatal("worker did not continue")
	}
}

func TestFixedWorkerCountAndDrain(t *testing.T) {
	f := setup(t, 3, 10)
	values := make([]model.StaleTrip, 8)
	for i := range values {
		values[i] = job()
	}
	f.repo.EXPECT().Stale(gomock.Any(), gomock.Any(), gomock.Any()).Return(values, nil)
	started := make(chan struct{}, 8)
	release := make(chan struct{})
	var active, maximum atomic.Int64
	f.push.EXPECT().RequestPosition(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, _ model.StaleTrip) error {
		n := active.Add(1)
		defer active.Add(-1)
		for current := maximum.Load(); n > current; current = maximum.Load() {
			if maximum.CompareAndSwap(current, n) {
				break
			}
		}
		started <- struct{}{}
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}).Times(8)
	f.ticker.ticks <- time.Unix(1000, 0)
	for range 3 {
		select {
		case <-started:
		case <-time.After(3 * time.Second):
			t.Fatal("workers did not start")
		}
	}
	if f.pool.Active() != 3 {
		t.Fatal("wrong active count")
	}
	for range 8 {
		waitResult(t, f.checks)
	}
	f.cancel()
	close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := f.pool.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	for range 8 {
		if waitResult(t, f.results) != resultOK {
			t.Fatal("queued task lost during drain")
		}
	}
	if maximum.Load() != 3 || f.pool.Active() != 0 || f.pool.QueueSize() != 0 {
		t.Fatal("worker bound or drain failed")
	}
}

func TestScannerStopsOnCancellation(t *testing.T) {
	f := setup(t, 2, 2)
	f.cancel()
	select {
	case <-f.ticker.stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("scanner not stopped")
	}
}

func TestOverflowEvictsFreshestWithoutBlocking(t *testing.T) {
	f := setup(t, 1, 1)
	first, old, fresh, newer := job(), job(), job(), job()
	first.LastSeen = time.Unix(0, 0)
	old.LastSeen = time.Unix(1, 0)
	fresh.LastSeen = time.Unix(2, 0)
	newer.LastSeen = time.Unix(3, 0)
	started, release := make(chan struct{}), make(chan struct{})
	f.repo.EXPECT().Stale(gomock.Any(), gomock.Any(), gomock.Any()).Return([]model.StaleTrip{first}, nil)
	f.push.EXPECT().RequestPosition(gomock.Any(), first).DoAndReturn(func(ctx context.Context, _ model.StaleTrip) error {
		close(started)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	f.push.EXPECT().RequestPosition(gomock.Any(), old).Return(nil)
	f.ticker.ticks <- time.Unix(1000, 0)
	waitResult(t, f.checks)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not start")
	}
	f.repo.EXPECT().Stale(gomock.Any(), gomock.Any(), gomock.Any()).Return([]model.StaleTrip{fresh, old, newer}, nil)
	f.ticker.ticks <- time.Unix(1030, 0)
	counts := map[string]int{}
	for range 4 {
		counts[waitResult(t, f.checks)]++
	}
	if counts[resultQueued] != 2 || counts[resultDropped] != 2 || f.pool.QueueSize() != 1 {
		t.Fatalf("bad overflow metrics %+v", counts)
	}
	close(release)
	for range 2 {
		if waitResult(t, f.results) != resultOK {
			t.Fatal("wrong processed job")
		}
	}
}

func TestProcessingUsesSpanLink(t *testing.T) {
	ctx := context.Background()
	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	t.Cleanup(func() {
		if err := provider.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	f := setup(t, 1, 2, provider.Tracer("test"))
	value := job()
	f.repo.EXPECT().Stale(gomock.Any(), gomock.Any(), gomock.Any()).Return([]model.StaleTrip{value}, nil)
	f.push.EXPECT().RequestPosition(gomock.Any(), value).Return(nil)
	f.ticker.ticks <- time.Unix(1000, 0)
	if waitResult(t, f.results) != resultOK {
		t.Fatal("job failed")
	}
	stop, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err := f.pool.Shutdown(stop); err != nil {
		t.Fatal(err)
	}
	var scan, process *tracetest.SpanStub
	spans := exporter.GetSpans()
	for i := range spans {
		switch spans[i].Name {
		case "positions.scan":
			scan = &spans[i]
		case "positions.process":
			process = &spans[i]
		}
	}
	if scan == nil || process == nil || len(process.Links) != 1 || process.Parent.IsValid() || process.SpanContext.TraceID() == scan.SpanContext.TraceID() {
		t.Fatal("processing is not an independent linked span")
	}
	if process.Links[0].SpanContext.SpanID() != scan.SpanContext.SpanID() {
		t.Fatal("link does not reference scan")
	}
}

func TestShutdownDeadlineCancelsInFlight(t *testing.T) {
	f := setup(t, 1, 2)
	value := job()
	started := make(chan struct{})
	f.repo.EXPECT().Stale(gomock.Any(), gomock.Any(), gomock.Any()).Return([]model.StaleTrip{value}, nil)
	f.push.EXPECT().RequestPosition(gomock.Any(), value).DoAndReturn(func(ctx context.Context, _ model.StaleTrip) error { close(started); <-ctx.Done(); return ctx.Err() })
	f.ticker.ticks <- time.Unix(1000, 0)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("worker did not start")
	}
	stop, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.pool.Shutdown(stop); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancelled shutdown: %v", err)
	}
}

func TestScansAreSerialized(t *testing.T) {
	f := setup(t, 1, 2)
	started, release := make(chan struct{}), make(chan struct{})
	completed := make(chan struct{}, 2)
	var running, maximum, calls atomic.Int64
	f.repo.EXPECT().Stale(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, _ time.Time, _ time.Duration) ([]model.StaleTrip, error) {
		n := running.Add(1)
		defer running.Add(-1)
		for old := maximum.Load(); n > old; old = maximum.Load() {
			if maximum.CompareAndSwap(old, n) {
				break
			}
		}
		if calls.Add(1) == 1 {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		completed <- struct{}{}
		return nil, nil
	}).Times(2)
	f.ticker.ticks <- time.Unix(1000, 0)
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("scan did not start")
	}
	f.ticker.ticks <- time.Unix(1030, 0)
	close(release)
	for range 2 {
		select {
		case <-completed:
		case <-time.After(3 * time.Second):
			t.Fatal("scan did not finish")
		}
	}
	if maximum.Load() != 1 {
		t.Fatal("overlapping scans")
	}
}
