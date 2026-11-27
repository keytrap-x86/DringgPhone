package shell

import (
	"sync/atomic"
	"testing"
)

func TestActivationQueuesUntilReady(t *testing.T) {
	var a Activation
	calls := 0
	show := func() { calls++ }
	a.Request()
	a.Request()
	a.Request()
	if calls != 0 {
		t.Fatal("activation ran before the window was ready")
	}
	a.Ready(show)
	if calls != 1 {
		t.Fatalf("queued requests must coalesce into one, got %d", calls)
	}
	a.Request()
	if calls != 2 {
		t.Fatalf("a request after Ready runs at once, got %d", calls)
	}
	a.Ready(func() { t.Fatal("a second Ready must be ignored") })
	a.Request()
	if calls != 3 {
		t.Fatalf("the first callback stays installed, got %d", calls)
	}
}

func TestActivationReadyWithoutRequestDoesNotShow(t *testing.T) {
	var a Activation
	calls := 0
	a.Ready(func() { calls++ }) // a start that stays hidden
	if calls != 0 {
		t.Fatalf("Ready alone must not activate, got %d", calls)
	}
}

func TestActivationReentrantRequest(t *testing.T) {
	var a Activation
	n := 0
	show := func() {
		n++
		if n == 1 {
			a.Request() // must not deadlock
		}
	}
	a.Request()
	a.Ready(show)
	if n != 2 {
		t.Fatalf("n = %d", n)
	}
}

func TestActivationConcurrent(t *testing.T) {
	var a Activation
	var n atomic.Int32
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func() { a.Request(); done <- struct{}{} }()
	}
	a.Ready(func() { n.Add(1) })
	for i := 0; i < 8; i++ {
		<-done
	}
	if n.Load() < 1 {
		t.Fatal("no request reached the window")
	}
}
