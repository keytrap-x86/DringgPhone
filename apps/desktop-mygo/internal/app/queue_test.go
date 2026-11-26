package app

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestQueueRunsInOrderOnOneGoroutine(t *testing.T) {
	base := goroutineBaseline()
	q := NewQueue(nil)
	var mu sync.Mutex
	var got []int
	var gids = map[uint64]bool{}
	for i := 0; i < 200; i++ {
		i := i
		q.Submit(func() { mu.Lock(); got = append(got, i); gids[goid()] = true; mu.Unlock() })
	}
	if !q.Close(5 * time.Second) {
		t.Fatal("did not drain")
	}
	if len(got) != 200 || len(gids) != 1 {
		t.Fatalf("%d jobs on %d goroutines", len(got), len(gids))
	}
	for i, v := range got {
		if i != v {
			t.Fatalf("out of order at %d: %d", i, v)
		}
	}
	leakCheck(t, base)
}

func TestQueueSubmitNeverBlocksAndLateJobsAreCancelled(t *testing.T) {
	base := goroutineBaseline()
	q := NewQueue(nil)
	release := make(chan struct{})
	started := make(chan struct{})
	q.Submit(func() { close(started); <-release })
	<-started
	var cancelled atomic.Int32
	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ { // a stuck job in front: Submit still returns at once
			q.SubmitOrCancel(func() {}, func(err error) {
				if err == ErrQueueClosed {
					cancelled.Add(1)
				}
			})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Submit blocked behind a running job")
	}
	// the bound expires: the waiting jobs are cancelled, the worker ends when the stuck job returns
	if q.Close(50 * time.Millisecond) {
		t.Fatal("Close claimed a drain with a stuck job")
	}
	if cancelled.Load() != 1000 {
		t.Errorf("%d cancelled, want 1000", cancelled.Load())
	}
	var late atomic.Bool
	if q.SubmitOrCancel(func() {}, func(error) { late.Store(true) }) || !late.Load() {
		t.Error("a job submitted after Close was accepted or not cancelled")
	}
	close(release)
	<-q.Done()
	leakCheck(t, base)
}

func TestQueueSurvivesAPanic(t *testing.T) {
	var panics atomic.Int32
	q := NewQueue(func(any) { panics.Add(1) })
	ran := make(chan struct{})
	q.Submit(func() { panic("boom") })
	q.Submit(func() { close(ran) })
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("the queue died with the panic")
	}
	q.Close(time.Second)
	if panics.Load() != 1 {
		t.Errorf("%d panics reported", panics.Load())
	}
}

func TestQueueAbandonCancelsWaitingJobsAndNeverWaitsForTheRunningOne(t *testing.T) {
	q := NewQueue(nil)
	release, started := make(chan struct{}), make(chan struct{})
	q.Submit(func() { close(started); <-release })
	<-started
	var cancelled atomic.Int32
	for i := 0; i < 3; i++ {
		q.SubmitOrCancel(func() { t.Error("a waiting job ran after Abandon") }, func(err error) {
			if err == ErrQueueClosed {
				cancelled.Add(1)
			}
		})
	}
	start := time.Now()
	n, running := q.Abandon()
	if n != 3 || !running || time.Since(start) > 100*time.Millisecond || cancelled.Load() != 3 {
		t.Errorf("cancelled %d (callbacks %d), running %v, after %s", n, cancelled.Load(), running, time.Since(start))
	}
	if q.Submit(func() {}) {
		t.Error("a job was accepted after Abandon")
	}
	close(release) // the stuck job returns by itself: the worker ends
	select {
	case <-q.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the worker did not end after the running job returned")
	}
}
