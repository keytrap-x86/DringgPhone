package dgcore

import (
	"sync"
	"testing"
	"time"
)

// No core library needed.

func drain[T any](q *queue[T], n int) []T {
	out := make([]T, 0, n)
	for i := 0; i < n; i++ {
		v, ok := q.pop()
		if !ok {
			break
		}
		out = append(out, v)
	}
	return out
}

func TestQueueOrderPreserved(t *testing.T) {
	q := newQueue(1000, overflowMark, -1)
	for i := 0; i < 500; i++ {
		q.push(i)
	}
	for i, v := range drain(q, 500) {
		if v != i {
			t.Fatalf("pos %d = %d", i, v)
		}
	}
	// Interleaved push/pop across ring wrap-arounds.
	next, want := 0, 0
	for round := 0; round < 200; round++ {
		for i := 0; i < 37; i++ {
			q.push(next)
			next++
		}
		for i := 0; i < 37; i++ {
			v, _ := q.pop()
			if v != want {
				t.Fatalf("round %d: got %d want %d", round, v, want)
			}
			want++
		}
	}
}

func TestQueueGrowsBeyondOldCapWithoutLoss(t *testing.T) {
	const n = 20_000 // the old queue dropped at 4096
	q := newQueue(eventQueueLimit, overflowMark, -1)
	for i := 0; i < n; i++ {
		q.push(i)
	}
	st := q.stats()
	if st.Dropped != 0 || st.Overflows != 0 || st.HighWater != n || q.len() != n {
		t.Fatalf("stats %+v len %d", st, q.len())
	}
	for i, v := range drain(q, n) {
		if v != i {
			t.Fatalf("pos %d = %d", i, v)
		}
	}
	if q.len() != 0 || q.buf != nil {
		t.Fatalf("drained queue keeps %d items, buffer %d (should be released)", q.len(), len(q.buf))
	}
}

func TestQueueCapReachedGivesExactlyOneMarkerInOrderThenRecovers(t *testing.T) {
	const limit = 10
	q := newQueue(limit, overflowMark, -1)
	for i := 0; i < limit; i++ {
		q.push(i)
	}
	for i := 100; i < 105; i++ { // 5 rejected
		q.push(i)
	}
	if st := q.stats(); st.Dropped != 5 || st.Overflows != 1 || st.HighWater != limit {
		t.Fatalf("stats after overflow %+v", st)
	}
	// Consume some, push more while the marker is still pending: still rejected.
	got := drain(q, 3)
	q.push(200)
	q.push(201)
	if st := q.stats(); st.Dropped != 7 || st.Overflows != 1 {
		t.Fatalf("pushes before the marker was consumed must be rejected: %+v", st)
	}
	got = append(got, drain(q, limit-3+1)...) // the 7 left + the marker
	want := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, -1}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	// Recovery: accepted again, and no second marker.
	q.push(300)
	q.push(301)
	if got := drain(q, 2); got[0] != 300 || got[1] != 301 {
		t.Fatalf("after recovery %v", got)
	}
	if st := q.stats(); st.Dropped != 7 || st.Overflows != 1 || q.len() != 0 {
		t.Fatalf("final stats %+v len %d", st, q.len())
	}
	// A second episode yields a second marker.
	for i := 0; i < limit+1; i++ {
		q.push(i)
	}
	got = drain(q, limit+1)
	if got[limit] != -1 || q.stats().Overflows != 2 {
		t.Fatalf("second episode %v %+v", got, q.stats())
	}
}

// A consumer parked in pop on an empty queue is woken by the overflow itself and gets the marker.
func TestQueueOverflowWakesParkedConsumer(t *testing.T) {
	q := newQueue(0, overflowMark, -1)
	done := make(chan int, 1)
	go func() { v, _ := q.pop(); done <- v }()
	time.Sleep(10 * time.Millisecond)
	q.push(7) // rejected at once: limit 0
	select {
	case v := <-done:
		if v != -1 {
			t.Fatalf("got %d", v)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("consumer not woken")
	}
}

func TestLogQueueDropsOldestAndCounts(t *testing.T) {
	q := newQueue(5, dropOldest, "")
	for i := 1; i <= 12; i++ {
		q.push(string(rune('a' + i - 1)))
	}
	if st := q.stats(); st.Dropped != 7 || st.Overflows != 0 || q.len() != 5 {
		t.Fatalf("stats %+v len %d", st, q.len())
	}
	got := drain(q, 5)
	if want := []string{"h", "i", "j", "k", "l"}; len(got) != 5 || got[0] != want[0] || got[4] != want[4] || got[2] != want[2] {
		t.Fatalf("got %v want %v", got, want)
	}
	// Wrap-around with interleaved pops keeps order and counts.
	q = newQueue(5, dropOldest, "")
	for i := 0; i < 3; i++ {
		q.push("x")
	}
	drain(q, 3)
	for _, s := range []string{"1", "2", "3", "4", "5", "6", "7"} {
		q.push(s)
	}
	if got := drain(q, 5); got[0] != "3" || got[4] != "7" || q.stats().Dropped != 2 {
		t.Fatalf("wrap %v %+v", got, q.stats())
	}
}

func TestQueueCloseWakesAndAbandons(t *testing.T) {
	q := newQueue(10, overflowMark, -1)
	done := make(chan bool, 1)
	go func() { _, ok := q.pop(); done <- ok }()
	time.Sleep(10 * time.Millisecond)
	q.close()
	if ok := <-done; ok {
		t.Fatal("pop after close must report false")
	}
	q.push(1) // ignored
	if q.len() != 0 {
		t.Fatal("push after close must be ignored")
	}
}

type tagged struct{ producer, seq int }

func TestQueueConcurrentPushers(t *testing.T) {
	const producers, per = 32, 4000
	q := newQueue(producers*per, overflowMark, tagged{-1, -1})
	var wg sync.WaitGroup
	for p := 0; p < producers; p++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			for i := 0; i < per; i++ {
				q.push(tagged{p, i})
			}
		}(p)
	}
	last := make([]int, producers)
	for i := range last {
		last[i] = -1
	}
	consumed := make(chan int, 1)
	go func() {
		n := 0
		for n < producers*per {
			v, ok := q.pop()
			if !ok {
				break
			}
			if v.seq != last[v.producer]+1 {
				t.Errorf("producer %d: got %d after %d", v.producer, v.seq, last[v.producer])
				break
			}
			last[v.producer] = v.seq
			n++
		}
		consumed <- n
	}()
	wg.Wait()
	select {
	case n := <-consumed:
		if n != producers*per {
			t.Fatalf("consumed %d of %d", n, producers*per)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("consumer stuck")
	}
	if st := q.stats(); st.Dropped != 0 || st.Overflows != 0 {
		t.Fatalf("stats %+v", st)
	}
}

// With a tiny cap and concurrent pushers: nothing vanishes without being counted, and the
// markers consumed equal the episodes counted.
func TestQueueConcurrentOverflowAccounting(t *testing.T) {
	const producers, per = 16, 3000
	q := newQueue(50, overflowMark, -1)
	var wg sync.WaitGroup
	for p := 0; p < producers; p++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < per; i++ {
				q.push(i)
			}
		}()
	}
	var items, markers int
	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for {
			if q.len() == 0 {
				select {
				case <-stop:
					q.mu.Lock()
					pending := q.overflowed
					q.mu.Unlock()
					if !pending {
						return
					}
				default:
				}
			}
			v, ok := q.pop()
			if !ok {
				return
			}
			if v == -1 {
				markers++
			} else {
				items++
			}
		}
	}()
	wg.Wait()
	close(stop)
	q.push(0) // wake the consumer if it is parked in pop
	<-finished
	st := q.stats()
	if got := uint64(items) + st.Dropped; got != producers*per+1 && got != producers*per {
		// the extra wake-up push is either consumed or rejected
		t.Fatalf("items %d + dropped %d = %d, pushed %d(+1)", items, st.Dropped, got, producers*per)
	}
	if uint64(markers) != st.Overflows {
		t.Fatalf("markers consumed %d, episodes %d", markers, st.Overflows)
	}
	t.Logf("pushed %d, delivered %d, dropped %d, markers %d", producers*per, items, st.Dropped, markers)
}
