package async

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// queue is an Updater that runs functions when the test drains it, like a UI thread.
type queue struct {
	mu  sync.Mutex
	fns []func()
}

func (q *queue) Update(fn func()) { q.mu.Lock(); q.fns = append(q.fns, fn); q.mu.Unlock() }
func (q *queue) drain() {
	q.mu.Lock()
	fns := q.fns
	q.fns = nil
	q.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}
func (q *queue) wait(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < 500; i++ {
		q.mu.Lock()
		got := len(q.fns)
		q.mu.Unlock()
		if got >= n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("work did not finish")
}

func TestNewestGenerationWins(t *testing.T) {
	q, l := &queue{}, &Latest{}
	release := make(chan struct{})
	var got []string
	Run(q, l, context.Background(), func(ctx context.Context) (string, error) {
		<-release
		return "old", ctx.Err() // cancelled by the second Run
	}, func(v string, err error) { got = append(got, v) })
	Run(q, l, context.Background(), func(context.Context) (string, error) { return "new", nil },
		func(v string, err error) { got = append(got, v) })
	close(release)
	q.wait(t, 2)
	q.drain()
	if len(got) != 1 || got[0] != "new" {
		t.Errorf("applied %v, want only the newest", got)
	}
}

func TestClosedDropsResultAndCancelsContext(t *testing.T) {
	q, l := &queue{}, &Latest{}
	started := make(chan struct{})
	var ctxErr error
	applied := false
	Run(q, l, context.Background(), func(ctx context.Context) (int, error) {
		close(started)
		<-ctx.Done()
		ctxErr = ctx.Err()
		return 0, ctx.Err()
	}, func(int, error) { applied = true })
	<-started
	l.Close()
	l.Close() // idempotent
	q.wait(t, 1)
	q.drain()
	if applied || !errors.Is(ctxErr, context.Canceled) {
		t.Errorf("applied=%v ctxErr=%v", applied, ctxErr)
	}
	ctx, _ := l.Begin(context.Background())
	if ctx.Err() == nil {
		t.Error("Begin after Close must return a cancelled context")
	}
}

func TestCancelKeepsLatestUsable(t *testing.T) {
	q, l := &queue{}, &Latest{}
	Run(q, l, context.Background(), func(context.Context) (int, error) { return 1, nil }, func(int, error) { t.Error("cancelled result applied") })
	l.Cancel()
	q.wait(t, 1)
	q.drain()
	ok := false
	Run(q, l, context.Background(), func(context.Context) (int, error) { return 2, nil }, func(v int, _ error) { ok = v == 2 })
	q.wait(t, 1)
	q.drain()
	if !ok {
		t.Error("Latest unusable after Cancel")
	}
}
