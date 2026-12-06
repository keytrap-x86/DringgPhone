package app

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

// ErrQueueClosed is the error of a job that was submitted after the queue closed, or that was still waiting when the
// queue was abandoned at the end of a bounded shutdown.
var ErrQueueClosed = errors.New("the application is shutting down")

// job is one unit of work of the queue. cancel (optional) tells the submitter that run will never be called.
type job struct {
	run    func()
	cancel func(error)
}

// Queue is the SERIAL command queue ("intent queue"): every blocking intent (engine, database, credential store, contacts
// file) runs on its one goroutine, in submission order, so "press 1, press 2, call" can never be reordered and the models
// that are not safe for concurrent use (dial pad, history, audio, contacts, presence, ...) are only touched here.
//
// Submit NEVER blocks (it is called under the store's notification lock, from OS callbacks and from the UI goroutine): the
// queue is an unbounded FIFO. A panic in a job is recovered and reported; the queue goes on. Close ends it with a bound.
type Queue struct {
	mu      sync.Mutex
	wake    chan struct{}
	jobs    []job
	closing bool // no new job is accepted
	dropped bool // the pending jobs were cancelled (bound expired)
	busy    bool
	done    chan struct{}
	onPanic func(any)
	// gid is the goroutine of the worker (for tests that assert where jobs run); 0 until it started.
	started chan struct{}
}

// NewQueue starts the worker goroutine. onPanic (optional) receives the value of a recovered panic.
func NewQueue(onPanic func(any)) *Queue {
	q := &Queue{wake: make(chan struct{}, 1), done: make(chan struct{}), onPanic: onPanic, started: make(chan struct{})}
	go q.loop()
	<-q.started
	return q
}

// Submit adds a job. It reports false (and runs nothing) after Close; use SubmitOrCancel to be told.
func (q *Queue) Submit(run func()) bool { return q.SubmitOrCancel(run, nil) }

// SubmitOrCancel adds a job; when the queue is closed (now, or before the job could run) cancel is called with
// ErrQueueClosed instead, once, on an unspecified goroutine, and the result is false for the "now" case.
func (q *Queue) SubmitOrCancel(run func(), cancel func(error)) bool {
	q.mu.Lock()
	if q.closing {
		q.mu.Unlock()
		if cancel != nil {
			cancel(ErrQueueClosed)
		}
		return false
	}
	q.jobs = append(q.jobs, job{run, cancel})
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return true
}

// Pending is the number of jobs waiting (not counting the one running).
func (q *Queue) Pending() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.jobs)
}

// Idle reports whether nothing runs and nothing waits.
func (q *Queue) Idle() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return !q.busy && len(q.jobs) == 0
}

// Close stops accepting jobs, lets the pending ones run and waits up to timeout for the worker to end. On timeout the
// jobs still waiting are cancelled with ErrQueueClosed (the running one cannot be interrupted: the worker ends by itself
// when it returns) and Close reports false. Idempotent; safe from any goroutine except a job of this queue.
func (q *Queue) Close(timeout time.Duration) bool {
	q.mu.Lock()
	q.closing = true
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-q.done:
		return true
	case <-t.C:
	}
	q.mu.Lock()
	q.dropped = true
	rest := q.jobs
	q.jobs = nil
	q.mu.Unlock()
	for _, j := range rest {
		if j.cancel != nil {
			j.cancel(ErrQueueClosed)
		}
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return false
}

// Abandon is Close without waiting: no job that is still waiting will run (each is cancelled with ErrQueueClosed) and a job
// that is running is left to finish by itself, never waited for. It reports how many jobs were cancelled and whether one is
// running. For the OS-session end, where a stuck job must not delay the engine shutdown. Idempotent.
func (q *Queue) Abandon() (cancelled int, running bool) {
	q.mu.Lock()
	q.closing, q.dropped = true, true
	rest := q.jobs
	q.jobs = nil
	running = q.busy
	q.mu.Unlock()
	for _, j := range rest {
		if j.cancel != nil {
			j.cancel(ErrQueueClosed)
		}
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return len(rest), running
}

// Done is closed when the worker goroutine has ended.
func (q *Queue) Done() <-chan struct{} { return q.done }

func (q *Queue) loop() {
	close(q.started)
	defer close(q.done)
	for {
		q.mu.Lock()
		if len(q.jobs) == 0 {
			if q.closing || q.dropped {
				q.mu.Unlock()
				return
			}
			q.busy = false
			q.mu.Unlock()
			<-q.wake
			continue
		}
		j := q.jobs[0]
		q.jobs[0] = job{}
		q.jobs = q.jobs[1:]
		if len(q.jobs) == 0 {
			if cap(q.jobs) <= 64 {
				q.jobs = q.jobs[:0]
			} else {
				q.jobs = nil
			}
		}
		q.busy = true
		q.mu.Unlock()
		q.run(j)
	}
}

func (q *Queue) run(j job) {
	defer func() {
		if r := recover(); r != nil {
			if q.onPanic != nil {
				q.onPanic(r)
			} else {
				fmt.Fprintf(os.Stderr, "[dringg] a queued job panicked: %v\n", r)
			}
		}
	}()
	j.run()
}
