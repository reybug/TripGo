package positions

import (
	"container/heap"
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/trace"

	"github.com/reybug/TripGo/internal/model"
)

type item struct {
	trip   model.StaleTrip
	link   trace.SpanContext
	index  int
	cancel context.CancelFunc
}
type tasks []*item

func (h tasks) Len() int { return len(h) }
func (h tasks) Less(i, j int) bool {
	if h[i].trip.LastSeen.Equal(h[j].trip.LastSeen) {
		return h[i].trip.TripID.String() < h[j].trip.TripID.String()
	}
	return h[i].trip.LastSeen.Before(h[j].trip.LastSeen)
}
func (h tasks) Swap(i, j int) { h[i], h[j] = h[j], h[i]; h[i].index = i; h[j].index = j }
func (h *tasks) Push(value any) {
	entry := value.(*item)
	entry.index = len(*h)
	*h = append(*h, entry)
}

func (h *tasks) Pop() any {
	old := *h
	entry := old[len(old)-1]
	old[len(old)-1] = nil
	*h = old[:len(old)-1]
	entry.index = -1
	return entry
}

type queue struct {
	mu       sync.Mutex
	changed  *sync.Cond
	heap     tasks
	entries  map[uuid.UUID]*item
	capacity int
	closed   bool
}

func newQueue(capacity int) *queue {
	q := &queue{capacity: capacity, entries: make(map[uuid.UUID]*item)}
	q.changed = sync.NewCond(&q.mu)
	return q
}

func (q *queue) offer(value model.StaleTrip, link trace.SpanContext) (string, *item) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return resultDropped, nil
	}
	if _, ok := q.entries[value.TripID]; ok {
		return resultDuplicate, nil
	}
	var evicted *item
	if len(q.heap) == q.capacity {
		freshest := 0
		for i := range q.heap {
			if q.heap.Less(freshest, i) {
				freshest = i
			}
		}
		if !value.LastSeen.Before(q.heap[freshest].trip.LastSeen) {
			return resultDropped, nil
		}
		evicted = heap.Remove(&q.heap, freshest).(*item)
		delete(q.entries, evicted.trip.TripID)
	}
	entry := &item{trip: value, link: link, index: -1}
	q.entries[value.TripID] = entry
	heap.Push(&q.heap, entry)
	q.changed.Signal()
	return resultQueued, evicted
}

func (q *queue) take(base context.Context, timeout time.Duration) (*item, context.Context, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.heap) == 0 && !q.closed {
		q.changed.Wait()
	}
	if len(q.heap) == 0 || base.Err() != nil {
		return nil, nil, false
	}
	entry := heap.Pop(&q.heap).(*item)
	ctx, cancel := context.WithTimeout(base, timeout)
	entry.cancel = cancel
	return entry, ctx, true
}

func (q *queue) finish(entry *item) {
	entry.cancel()
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.entries[entry.trip.TripID] == entry {
		delete(q.entries, entry.trip.TripID)
	}
}

func (q *queue) cancel(id uuid.UUID) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	entry, ok := q.entries[id]
	if !ok {
		return false
	}
	if entry.index >= 0 {
		heap.Remove(&q.heap, entry.index)
		delete(q.entries, id)
		return true
	}
	entry.cancel()
	return false
}
func (q *queue) close() { q.mu.Lock(); defer q.mu.Unlock(); q.closed = true; q.changed.Broadcast() }
func (q *queue) abort() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	for id, entry := range q.entries {
		if entry.cancel != nil {
			entry.cancel()
		} else {
			delete(q.entries, id)
		}
	}
	clear(q.heap)
	q.heap = nil
	q.changed.Broadcast()
}
func (q *queue) size() int { q.mu.Lock(); defer q.mu.Unlock(); return len(q.heap) }
