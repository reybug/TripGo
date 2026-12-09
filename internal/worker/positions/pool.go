package positions

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/reybug/TripGo/internal/model"
)

type Config struct {
	Workers, QueueSize         int
	StaleAfter, RequestTimeout time.Duration
}
type Dependencies struct {
	Repository repository
	Gateway    gateway
	Ticker     ticker
	Observer   observer
	Tracer     trace.Tracer
	Logger     *slog.Logger
	Now        func() time.Time
}
type Pool struct {
	deps                  Dependencies
	cfg                   Config
	queue                 *queue
	active                atomic.Int64
	start                 sync.Once
	scanCancel            context.CancelFunc
	workCancel            context.CancelFunc
	scanDone, workersDone chan struct{}
}

const (
	resultQueued    = "queued"
	resultDuplicate = "duplicate"
	resultDropped   = "dropped"
	resultOK        = "ok"
	resultError     = "error"
)

func New(deps Dependencies, cfg Config) (*Pool, error) {
	if cfg.Workers <= 0 || cfg.QueueSize <= 0 || cfg.StaleAfter <= 0 || cfg.RequestTimeout <= 0 {
		return nil, fmt.Errorf("positions pool requires positive limits and timeouts")
	}
	return &Pool{deps: deps, cfg: cfg, queue: newQueue(cfg.QueueSize), scanDone: make(chan struct{}), workersDone: make(chan struct{})}, nil
}

func (p *Pool) Start(ctx context.Context) {
	p.start.Do(func() {
		scanner, cancel := context.WithCancel(ctx)
		p.scanCancel = cancel
		worker, cancel := context.WithCancel(context.WithoutCancel(ctx))
		p.workCancel = cancel
		var workers sync.WaitGroup
		for range p.cfg.Workers {
			workers.Add(1)
			go func() { defer workers.Done(); p.work(worker) }()
		}
		go func() { workers.Wait(); p.workCancel(); close(p.workersDone) }()
		go p.scan(scanner)
		p.deps.Logger.InfoContext(ctx, "positions pool started", "workers", p.cfg.Workers, "capacity", p.cfg.QueueSize)
	})
}

func (p *Pool) scan(ctx context.Context) {
	p.deps.Logger.InfoContext(ctx, "positions scanner started")
	defer close(p.scanDone)
	defer p.queue.close()
	defer p.deps.Ticker.Stop()
	defer p.deps.Logger.InfoContext(ctx, "positions scanner stopped")
	for {
		select {
		case <-ctx.Done():
			return
		case _, ok := <-p.deps.Ticker.Ticks():
			if !ok {
				return
			}
			p.check(ctx)
		}
	}
}

func (p *Pool) check(ctx context.Context) {
	ctx, span := p.deps.Tracer.Start(ctx, "positions.scan")
	defer span.End()
	trips, err := p.deps.Repository.Stale(ctx, p.deps.Now(), p.cfg.StaleAfter)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		span.RecordError(err)
		span.SetStatus(codes.Error, "stale query failed")
		p.deps.Logger.ErrorContext(ctx, "stale trip scan failed", "error", err)
		return
	}
	for _, value := range trips {
		if ctx.Err() != nil {
			return
		}
		result, evicted := p.queue.offer(value, span.SpanContext())
		p.deps.Observer.Check(ctx, result)
		if result == resultDropped {
			p.deps.Logger.WarnContext(ctx, "position queue full; trip dropped", "trip_id", value.TripID)
		}
		if evicted != nil {
			p.deps.Observer.Check(ctx, resultDropped)
			p.deps.Logger.WarnContext(ctx, "position queue full; fresher trip evicted", "trip_id", evicted.trip.TripID)
		}
	}
}

func (p *Pool) work(ctx context.Context) {
	for {
		entry, job, ok := p.queue.take(ctx, p.cfg.RequestTimeout)
		if !ok {
			return
		}
		p.process(job, entry)
		p.queue.finish(entry)
	}
}

func (p *Pool) process(ctx context.Context, entry *item) {
	p.active.Add(1)
	defer p.active.Add(-1)
	options := []trace.SpanStartOption{trace.WithNewRoot()}
	if entry.link.IsValid() {
		options = append(options, trace.WithLinks(trace.Link{SpanContext: entry.link}))
	}
	ctx, span := p.deps.Tracer.Start(ctx, "positions.process", options...)
	defer span.End()
	started := p.deps.Now()
	result, err := p.send(ctx, entry.trip)
	if err != nil {
		result = resultError
		span.RecordError(err)
		span.SetStatus(codes.Error, "position request failed")
		span.SetAttributes(attribute.String("error.type", fmt.Sprintf("%T", err)))
		p.deps.Logger.ErrorContext(ctx, "position request failed", "trip_id", entry.trip.TripID, "error", err)
	}
	p.deps.Observer.Request(ctx, result, p.deps.Now().Sub(started))
}

func (p *Pool) send(ctx context.Context, value model.StaleTrip) (string, error) {
	if ctx.Err() != nil {
		return resultDropped, nil
	}
	stale, err := p.deps.Repository.StillStale(ctx, value, p.deps.Now(), p.cfg.StaleAfter)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return resultDropped, nil
		}
		return resultError, err
	}
	if !stale || ctx.Err() != nil {
		return resultDropped, nil
	}
	err = p.deps.Gateway.RequestPosition(ctx, value)
	if errors.Is(err, context.Canceled) {
		return resultDropped, nil
	}
	if err != nil {
		return resultError, err
	}
	return resultOK, nil
}

func (p *Pool) Cancel(ctx context.Context, id uuid.UUID) {
	if p.queue.cancel(id) {
		p.deps.Observer.Request(ctx, resultDropped, 0)
	}
}
func (p *Pool) QueueSize() int { return p.queue.size() }
func (p *Pool) Active() int64  { return p.active.Load() }
func (p *Pool) Shutdown(ctx context.Context) error {
	p.scanCancel()
	select {
	case <-p.scanDone:
	case <-ctx.Done():
		p.workCancel()
		p.queue.abort()
		return ctx.Err()
	}
	select {
	case <-p.workersDone:
		p.deps.Logger.InfoContext(ctx, "positions workers stopped")
		return nil
	case <-ctx.Done():
		p.workCancel()
		p.queue.abort()
		return ctx.Err()
	}
}
