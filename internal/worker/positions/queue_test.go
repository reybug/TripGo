package positions

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"github.com/reybug/TripGo/internal/model"
)

func queueValue(age int) model.StaleTrip {
	return model.StaleTrip{TripID: uuid.New(), DriverID: uuid.New(), LastSeen: time.Unix(int64(age), 0)}
}

func TestQueuePriority(t *testing.T) {
	q := newQueue(3)
	old, middle, fresh := queueValue(1), queueValue(2), queueValue(3)
	for _, value := range []model.StaleTrip{middle, fresh, old} {
		if result, _ := q.offer(value, trace.SpanContext{}); result != resultQueued {
			t.Fatal(result)
		}
	}
	for _, want := range []model.StaleTrip{old, middle, fresh} {
		entry, _, ok := q.take(context.Background(), time.Second)
		if !ok || entry.trip.TripID != want.TripID {
			t.Fatal("priority order broken")
		}
		q.finish(entry)
	}
	q.close()
	if _, _, ok := q.take(context.Background(), time.Second); ok {
		t.Fatal("closed empty queue returned work")
	}
}

func TestQueueEviction(t *testing.T) {
	q := newQueue(2)
	middle, fresh, old := queueValue(2), queueValue(3), queueValue(1)
	q.offer(middle, trace.SpanContext{})
	q.offer(fresh, trace.SpanContext{})
	result, evicted := q.offer(old, trace.SpanContext{})
	if result != resultQueued || evicted == nil || evicted.trip.TripID != fresh.TripID || q.size() != 2 {
		t.Fatal("old job did not replace freshest")
	}
	if result, _ := q.offer(queueValue(4), trace.SpanContext{}); result != resultDropped {
		t.Fatal("fresh job was not dropped")
	}
	if result, _ := q.offer(middle, trace.SpanContext{}); result != resultDuplicate {
		t.Fatal("duplicate queued")
	}
	q.abort()
}

func TestQueueCancellationAndInFlight(t *testing.T) {
	q := newQueue(2)
	first, second := queueValue(1), queueValue(2)
	q.offer(first, trace.SpanContext{})
	q.offer(second, trace.SpanContext{})
	if !q.cancel(second.TripID) || q.size() != 1 {
		t.Fatal("queued item not removed")
	}
	entry, ctx, ok := q.take(context.Background(), time.Second)
	if !ok {
		t.Fatal("missing task")
	}
	if result, _ := q.offer(first, trace.SpanContext{}); result != resultDuplicate {
		t.Fatal("in-flight job duplicated")
	}
	q.cancel(first.TripID)
	if ctx.Err() == nil {
		t.Fatal("in-flight context not cancelled")
	}
	q.finish(entry)
	if result, _ := q.offer(first, trace.SpanContext{}); result != resultQueued {
		t.Fatal("completed job stayed deduplicated forever")
	}
	q.abort()
}
