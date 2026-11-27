//go:build darwin && !ios

package secrets

import (
	"runtime"
	"sync"
	"testing"
)

// Package variable initialisation runs on the main goroutine, locked to the main OS thread by the runtime.
var mainThreadAtInit = func() bool {
	if p := MainThreadPredicate(); p != nil {
		return p()
	}
	return false
}()

func TestMainThreadPredicateIsTrueOnTheInitialisationThread(t *testing.T) {
	if MainThreadPredicate() == nil {
		t.Fatal("no predicate on macOS")
	}
	if !mainThreadAtInit {
		t.Fatal("package initialisation must run on the main thread")
	}
}

func TestMainThreadPredicateIsFalseOnOtherThreads(t *testing.T) {
	p := MainThreadPredicate()
	const n = 8
	var locked, release sync.WaitGroup
	locked.Add(n)
	release.Add(1)
	results := make([]bool, n)
	var done sync.WaitGroup
	for i := range n {
		done.Add(1)
		go func() {
			defer done.Done()
			runtime.LockOSThread() // each goroutine owns a distinct thread, at most one of which is the main thread
			defer runtime.UnlockOSThread()
			results[i] = p()
			locked.Done()
			release.Wait()
		}()
	}
	locked.Wait()
	release.Done()
	done.Wait()
	trues := 0
	for _, r := range results {
		if r {
			trues++
		}
	}
	if trues > 1 {
		t.Fatalf("%d of %d distinct threads claim to be the main thread", trues, n)
	}
}
