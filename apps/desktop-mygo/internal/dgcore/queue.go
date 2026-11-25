package dgcore

import "sync"

// queue is the hand-off between a core thread and the Go delivery goroutine.
//
// push NEVER waits for the consumer and never calls it: it takes a mutex that is held only
// for a few memory operations (the consumer runs on another goroutine, without any lock of
// this queue held), possibly grows a ring buffer (one allocation, amortised), and wakes the
// delivery goroutine through a 1-slot channel.
//
// Two overflow policies (ADR 0016):
//
//   - overflowMark (events): the queue grows without a bound for practical purposes, up to a
//     high safety cap. Nothing is silently lost. If the cap is ever reached, the queue stops
//     accepting items (each rejected push is counted), and once everything accepted before
//     has been popped it yields exactly ONE in-band marker value (the overflow event), in
//     order, meaning "events were lost after the previous item: resync from the core". After
//     the marker was popped, pushes are accepted again.
//   - dropOldest (log lines): bounded; at the cap the oldest line is overwritten and counted.
type queue[T any] struct {
	mu      sync.Mutex
	buf     []T // ring buffer, len(buf) is a power of two (or 0)
	head, n int
	limit   int
	policy  overflowPolicy
	marker  T // overflowMark: the value delivered once per overflow episode

	overflowed bool   // overflowMark: cap reached, marker not yet popped
	dropped    uint64 // items lost: rejected (overflowMark) or overwritten (dropOldest)
	overflows  uint64 // overflowMark: markers queued so far (episodes)
	highWater  int
	closed     bool
	draining   bool          // closeAfterDrain was called: pop ends once nothing is left to deliver
	wake       chan struct{} // capacity 1
}

type overflowPolicy int

const (
	dropOldest overflowPolicy = iota
	overflowMark
)

const (
	minRing          = 64
	shrinkAbove      = 4096 // an emptied ring larger than this is released
	eventQueueLimit  = 100_000
	logQueueCapacity = 2048
)

func newQueue[T any](limit int, policy overflowPolicy, marker T) *queue[T] {
	return &queue[T]{limit: limit, policy: policy, marker: marker, wake: make(chan struct{}, 1)}
}

func (q *queue[T]) grow() {
	size := len(q.buf) * 2
	if size < minRing {
		size = minRing
	}
	nb := make([]T, size)
	for i := 0; i < q.n; i++ {
		nb[i] = q.buf[(q.head+i)&(len(q.buf)-1)]
	}
	q.buf, q.head = nb, 0
}

func (q *queue[T]) push(v T) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	if q.policy == overflowMark {
		if q.overflowed {
			q.dropped++
			q.mu.Unlock()
			return
		}
		if q.n >= q.limit {
			q.overflowed = true
			q.overflows++
			q.dropped++
			q.mu.Unlock()
			q.signal()
			return
		}
	} else if q.n >= q.limit { // dropOldest: make room by discarding the oldest item
		var zero T
		q.buf[q.head] = zero
		q.head = (q.head + 1) & (len(q.buf) - 1)
		q.n--
		q.dropped++
	}
	if q.n == len(q.buf) {
		q.grow()
	}
	q.buf[(q.head+q.n)&(len(q.buf)-1)] = v
	q.n++
	if q.n > q.highWater {
		q.highWater = q.n
	}
	q.mu.Unlock()
	q.signal()
}

func (q *queue[T]) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// pop blocks until an item is available or the queue is closed (close abandons what is left).
func (q *queue[T]) pop() (v T, ok bool) {
	for {
		q.mu.Lock()
		if q.closed {
			q.mu.Unlock()
			return v, false
		}
		if q.n > 0 {
			var zero T
			v = q.buf[q.head]
			q.buf[q.head] = zero
			q.head = (q.head + 1) & (len(q.buf) - 1)
			q.n--
			if q.n == 0 && len(q.buf) > shrinkAbove {
				q.buf, q.head = nil, 0
			}
			q.mu.Unlock()
			return v, true
		}
		if q.overflowed {
			q.overflowed = false
			v = q.marker
			q.mu.Unlock()
			return v, true
		}
		if q.draining {
			q.mu.Unlock()
			return v, false
		}
		q.mu.Unlock()
		<-q.wake
	}
}

// closeAfterDrain lets the consumer pop everything accepted so far (the overflow marker included, in
// order), then makes pop report "closed" instead of blocking. Nothing is abandoned: the caller bounds the
// wait itself and calls close when its deadline passes (Destroy with a drain, ADR 0016).
func (q *queue[T]) closeAfterDrain() {
	q.mu.Lock()
	q.draining = true
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// close abandons what is left (Destroy: nothing may reach the consumer afterwards).
func (q *queue[T]) close() {
	q.mu.Lock()
	q.closed = true
	q.buf, q.head, q.n = nil, 0, 0
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// QueueStats are the counters of one queue.
type QueueStats struct {
	Dropped   uint64 // items lost (events: rejected after the cap; logs: overwritten oldest)
	Overflows uint64 // events: overflow episodes (markers queued)
	HighWater int    // largest number of queued items seen
}

func (q *queue[T]) stats() QueueStats {
	q.mu.Lock()
	defer q.mu.Unlock()
	return QueueStats{Dropped: q.dropped, Overflows: q.overflows, HighWater: q.highWater}
}

func (q *queue[T]) len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.n
}
