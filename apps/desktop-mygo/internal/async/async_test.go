package async

import "testing"

type fakeUpdater struct{ fns []func() }

func (f *fakeUpdater) Update(fn func()) { f.fns = append(f.fns, fn) }

func TestSinkAppliesOnUpdaterAndDropsAfterClose(t *testing.T) {
	u := &fakeUpdater{}
	var got []int
	s := NewSink(u, func(v int) { got = append(got, v) })
	s.Send(1)
	s.Send(2)
	if len(got) != 0 {
		t.Fatal("apply must not run on the sender")
	}
	u.fns[0]()
	s.Close()
	s.Close()
	u.fns[1]() // queued before Close, runs after: dropped
	s.Send(3)  // after Close: never queued
	if len(got) != 1 || got[0] != 1 || len(u.fns) != 2 {
		t.Fatalf("got %v, queued %d", got, len(u.fns))
	}
}
