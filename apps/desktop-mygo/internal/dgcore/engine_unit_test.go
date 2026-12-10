package dgcore

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"
)

// Tests in this file need no core library: engines are built with newEngine and fed directly.

const headerPath = "../../../../core/include/dringg/dringg.h"

func readHeader(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(headerPath)
	if err != nil {
		t.Fatalf("contract header: %v", err)
	}
	return string(b)
}

// The Go constant must equal DG_ABI_VERSION in the header, and every "dg_*" name the package
// uses (bound functions and op labels) must be a function the header declares.
func TestHeaderContract(t *testing.T) {
	h := readHeader(t)
	m := regexp.MustCompile(`(?m)^#define\s+DG_ABI_VERSION\s+(\d+)`).FindStringSubmatch(h)
	if m == nil {
		t.Fatal("DG_ABI_VERSION not found in the header")
	}
	if v, _ := strconv.Atoi(m[1]); v != ABIVersion {
		t.Fatalf("header DG_ABI_VERSION %d, binding ABIVersion %d", v, ABIVersion)
	}
	decl := map[string]bool{}
	for _, d := range regexp.MustCompile(`DG_CALL\s+(dg_[a-z0-9_]+)\s*\(`).FindAllStringSubmatch(h, -1) {
		decl[d[1]] = true
	}
	t.Logf("header declares %d dg_* functions (39 with dg_call_get_audio_level; 38 when the ADR was written)", len(decl))
	if len(decl) < 20 {
		t.Errorf("only %d dg_* declarations found: the regexp or the header path is wrong", len(decl))
	}
	files, _ := os.ReadDir(".")
	lit := regexp.MustCompile(`"(dg_[a-z0-9_]+)"`)
	used := map[string]bool{}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		b, _ := os.ReadFile(f.Name())
		for _, l := range lit.FindAllStringSubmatch(string(b), -1) {
			used[l[1]] = true
			if !decl[l[1]] {
				t.Errorf("%s: %q is not a function declared in dringg.h", f.Name(), l[1])
			}
		}
	}
	var names []string
	for n := range used {
		names = append(names, n)
	}
	sort.Strings(names)
	t.Logf("%d of %d dg_* functions are named in the binding: %v", len(names), len(decl), names)
}

// Parity: ENG-030.
func TestAccountConfigNeverPrintsPassword(t *testing.T) {
	const secret = "s3cr3t-PASSWORD-value"
	c := AccountConfig{Username: "bob", Domain: "example.org", Password: secret, RegisterOnAdd: true}
	type holder struct{ Cfg AccountConfig }
	for _, v := range []any{c, &c, []AccountConfig{c}, map[string]AccountConfig{"a": c}, holder{c}, &holder{c}} {
		for _, f := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d", "%T %v"} {
			out := fmt.Sprintf(f, v, v)
			if strings.Contains(out, secret) || strings.Contains(out, fmt.Sprintf("%x", secret)) {
				t.Errorf("%s of %T leaks the password: %s", f, v, out)
			}
		}
		if strings.Contains(fmt.Sprint(v), secret) || strings.Contains(fmt.Sprintln(v), secret) {
			t.Errorf("Sprint of %T leaks the password", v)
		}
	}
	if s := fmt.Sprintf("%v", c); !strings.Contains(s, "bob") || !strings.Contains(s, "redacted") {
		t.Errorf("redacted form lost the other fields: %s", s)
	}
	if s := fmt.Sprintf("%v", AccountConfig{Username: "x"}); strings.Contains(s, "redacted") {
		t.Errorf("empty password must not claim to be redacted: %s", s)
	}
	cc := cAccountConfig{Password: cstr(secret)}
	if s := fmt.Sprintf("%v %+v %#v", cc, cc, cc); strings.Contains(s, secret) {
		t.Errorf("C mirror leaks: %s", s)
	}
}

func TestDestroyWithFailureKeepsEngineUsableForRetry(t *testing.T) {
	var got []Event
	var mu sync.Mutex
	e := newEngine(Config{OnEvent: func(ev Event) { mu.Lock(); got = append(got, ev); mu.Unlock() }})
	e.ptr = 0xABC
	e.handle = register(e)
	e.startDelivery()
	defer e.shutdownGo()

	boom := errors.New("dg_engine_destroy: invalid state (2)")
	calls := 0
	var seen uintptr
	if err := e.destroyWith(func(p uintptr) error { calls++; seen = p; return boom }); err != boom {
		t.Fatalf("err = %v", err)
	}
	if seen != 0xABC || e.destroyed || e.dead.Load() || lookup(e.handle) != e {
		t.Fatalf("failed destroy tore something down: destroyed=%v dead=%v registered=%v", e.destroyed, e.dead.Load(), lookup(e.handle) == e)
	}
	if err := e.with("probe", func(p uintptr) int32 { return 0 }); err != nil {
		t.Fatalf("engine unusable after failed destroy: %v", err)
	}
	e.events.push(Event{Type: EventRegState, AccountID: 42}) // still delivered
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("event not delivered after failed destroy")
		}
		time.Sleep(time.Millisecond)
	}
	// Retry succeeds, then it is idempotent and calls fail.
	if err := e.destroyWith(func(uintptr) error { calls++; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := e.destroyWith(func(uintptr) error { calls++; return boom }); err != nil || calls != 2 {
		t.Fatalf("second destroy after success: err=%v calls=%d (core must not be called again)", err, calls)
	}
	if !e.destroyed || lookup(e.handle) != nil {
		t.Fatal("successful destroy did not unregister")
	}
	if err := e.with("probe", func(uintptr) int32 { return 0 }); err != ErrDestroyed {
		t.Fatalf("after destroy: %v", err)
	}
}

func TestHandlerPanicIsRecoveredReportedAndDeliveryContinues(t *testing.T) {
	var mu sync.Mutex
	var seen []int32
	var errs []error
	done := make(chan struct{})
	e := newEngine(Config{
		OnEvent: func(ev Event) {
			if ev.AccountID == 2 {
				panic("handler bug")
			}
			mu.Lock()
			seen = append(seen, ev.AccountID)
			last := len(seen) == 2
			mu.Unlock()
			if last {
				close(done)
			}
		},
		OnLog:   func(LogLevel, string) { panic(errors.New("log handler bug")) },
		OnError: func(err error) { mu.Lock(); errs = append(errs, err); mu.Unlock(); panic("the hook itself panics") },
	})
	e.startDelivery()
	defer e.shutdownGo()
	for i := int32(1); i <= 3; i++ {
		e.events.push(Event{AccountID: i})
	}
	e.logs.push(logLine{text: "x"})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("delivery stopped after a panic")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(errs)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || seen[0] != 1 || seen[1] != 3 {
		t.Fatalf("delivered %v, want [1 3]", seen)
	}
	if e.HandlerPanics() != 2 || len(errs) != 2 {
		t.Fatalf("panics %d, hook calls %d", e.HandlerPanics(), len(errs))
	}
	var hp *HandlerPanic
	var found bool
	for _, err := range errs {
		if p, ok := err.(*HandlerPanic); ok && p.Handler == "OnEvent" && p.Value == "handler bug" && len(p.Stack) > 0 {
			hp, found = p, true
		}
	}
	if !found || !strings.Contains(hp.Error(), "OnEvent") {
		t.Fatalf("no usable HandlerPanic for OnEvent in %v", errs)
	}
}

// The consumer is slow; the core thread keeps producing past the safety cap: exactly one
// Overflow marker arrives, in position, and delivery resumes normally afterwards.
func TestEngineOverflowDeliversOneInBandMarker(t *testing.T) {
	gate := make(chan struct{})
	var mu sync.Mutex
	var got []Event
	e := newEngine(Config{OnEvent: func(ev Event) {
		if ev.AccountID == 0 {
			<-gate // the consumer is stuck on the first event
		}
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	}})
	e.startDelivery()
	defer e.shutdownGo()
	e.events.push(Event{Type: EventRegState, AccountID: 0})
	for e.Delivered() != 1 { // popped, now inside the handler
		time.Sleep(time.Millisecond)
	}
	const extra = 50
	for i := 1; i <= eventQueueLimit+extra; i++ {
		e.events.push(Event{Type: EventRegState, AccountID: int32(i)})
	}
	st := e.EventQueueStats()
	if st.Dropped != extra || st.Overflows != 1 || st.HighWater != eventQueueLimit {
		t.Fatalf("stats %+v", st)
	}
	close(gate)
	waitLen := func(n int) {
		deadline := time.Now().Add(20 * time.Second)
		for {
			mu.Lock()
			l := len(got)
			mu.Unlock()
			if l >= n {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("only %d of %d delivered", l, n)
			}
			time.Sleep(time.Millisecond)
		}
	}
	waitLen(eventQueueLimit + 2) // events 0..limit, marker
	e.events.push(Event{Type: EventCallState, AccountID: -5})
	waitLen(eventQueueLimit + 3)
	mu.Lock()
	defer mu.Unlock()
	markers := 0
	for i, ev := range got {
		switch {
		case ev.Type == EventOverflow:
			markers++
			if i != eventQueueLimit+1 {
				t.Errorf("marker at position %d, want %d", i, eventQueueLimit+1)
			}
		case i <= eventQueueLimit:
			if ev.AccountID != int32(i) {
				t.Fatalf("pos %d carries event %d", i, ev.AccountID)
			}
		}
	}
	if markers != 1 || got[len(got)-1].AccountID != -5 || len(got) != eventQueueLimit+3 {
		t.Fatalf("markers %d, last %+v, delivered %d", markers, got[len(got)-1], len(got))
	}
	if e.Delivered() != uint64(len(got)) {
		t.Errorf("Delivered %d, got %d", e.Delivered(), len(got))
	}
}

func goldEvent(keep *[]*byte) cEvent {
	s := func(v string) *byte { p := cstr(v); *keep = append(*keep, p); return p }
	return cEvent{
		StructSize: uint32(unsafe.Sizeof(cEvent{})), Type: int32(EventCallState), AccountID: 3, CallID: 4,
		RegState: 2, CallState: 5, Direction: 1, MediaState: 2, SIPStatus: 486, SRTPActive: 1, DTMFDigit: '#',
		RemoteURI: s("sip:alice@example.org"), Reason: s("Busy Here"), Codec: s("opus"),
		TransferState: 6, AudioState: 7, PushToken: s("tok"), PresenceID: 8, PresenceState: 9,
	}
}

type bigEvent struct {
	cEvent
	tail [160]byte
}

func TestDecodeEventHonoursStructSize(t *testing.T) {
	var keep []*byte
	full := goldEvent(&keep)
	wantFull := Event{Type: EventCallState, AccountID: 3, CallID: 4, RegState: 2, CallState: 5, Direction: 1, MediaState: 2,
		SIPStatus: 486, SRTPActive: true, DTMFDigit: '#', RemoteURI: "sip:alice@example.org", Reason: "Busy Here", Codec: "opus",
		TransferState: 6, AudioState: 7, PushToken: "tok", PresenceID: 8, PresenceState: 9}

	decode := func(size uint32) Event {
		b := bigEvent{cEvent: full}
		b.StructSize = size
		return decodeEventN(unsafe.Pointer(&b), size)
	}
	if got := decode(0); got != (Event{}) {
		t.Errorf("size 0: %+v", got)
	}
	if got := decode(4); got != (Event{}) {
		t.Errorf("size 4: %+v", got)
	}
	if got := decode(8); got != (Event{Type: EventCallState}) {
		t.Errorf("size 8: %+v", got)
	}
	// 52 ends INSIDE remote_uri (bytes 48..56): the fields before it survive, the pointer
	// is zeroed instead of half-copied (a half pointer would crash goString).
	cut := decode(52)
	wantCut := wantFull
	wantCut.RemoteURI, wantCut.Reason, wantCut.Codec = "", "", ""
	wantCut.TransferState, wantCut.AudioState, wantCut.PushToken, wantCut.PresenceID, wantCut.PresenceState = 0, 0, "", 0, 0
	if cut != wantCut {
		t.Errorf("size 52:\n got %+v\nwant %+v", cut, wantCut)
	}
	// 41 ends right after dtmf_digit: everything up to it, no pointers.
	if got := decode(41); got.DTMFDigit != '#' || got.SIPStatus != 486 || got.RemoteURI != "" {
		t.Errorf("size 41: %+v", got)
	}
	// 62 ends inside reason (56..64): remote_uri whole, reason and later zero.
	if got := decode(62); got.RemoteURI != "sip:alice@example.org" || got.Reason != "" || got.Codec != "" {
		t.Errorf("size 62: %+v", got)
	}
	if got := decode(112); got != wantFull {
		t.Errorf("size 112: %+v", got)
	}
	if got := decode(256); got != wantFull { // a newer core: extra bytes ignored, never read past the known layout
		t.Errorf("size 256: %+v", got)
	}
	runtime.KeepAlive(keep)
}

func TestDecodeEventRecordsReportedSize(t *testing.T) {
	var keep []*byte
	c := goldEvent(&keep)
	before := Stats().EventSizeMismatches
	ev := decodeEvent(unsafe.Pointer(&c))
	if ev.CallID != 4 || cbEventSize.Load() != 112 || Stats().EventSizeMismatches != before {
		t.Fatalf("size %d mismatches %d->%d", cbEventSize.Load(), before, Stats().EventSizeMismatches)
	}
	runtime.KeepAlive(keep)
}

func pct(d []time.Duration, p float64) time.Duration { return d[int(float64(len(d)-1)*p)] }

// Per-callback latency of the real callback body (registry lookup, decode, queue push) while
// other goroutines allocate hard and the GC runs. Prints numbers; asserts nothing about time
// (a threshold would flake on a loaded machine). The consumer drains concurrently.
func TestQueuePushLatencyUnderAllocationPressure(t *testing.T) {
	var delivered atomic.Uint64
	e := newEngine(Config{OnEvent: func(Event) { delivered.Add(1) }})
	e.handle = register(e)
	e.startDelivery()
	defer e.shutdownGo()

	var keep []*byte
	c := goldEvent(&keep)
	const n = 100_000
	run := func(pressure bool) []time.Duration {
		stop := make(chan struct{})
		var wg sync.WaitGroup
		if pressure {
			for g := 0; g < 4; g++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					ring := make([][]byte, 64)
					for i := 0; ; i++ {
						select {
						case <-stop:
							return
						default:
						}
						ring[i%len(ring)] = make([]byte, 256<<10) // live garbage: forces GC work
					}
				}()
			}
		}
		runtime.GC()
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		lat := make([]time.Duration, n)
		for i := 0; i < n; i++ {
			t0 := time.Now()
			onEvent(unsafe.Pointer(&c), e.handle)
			lat[i] = time.Since(t0)
			if i%2000 == 1999 {
				time.Sleep(200 * time.Microsecond) // events are not a tight loop in real life
			}
		}
		close(stop)
		wg.Wait()
		runtime.ReadMemStats(&m1)
		sorted := append([]time.Duration(nil), lat...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
		t.Logf("pressure=%-5v n=%d: p50 %v p99 %v p99.9 %v max %v | GC cycles %d, GC pause total %v",
			pressure, n, pct(sorted, .5), pct(sorted, .99), pct(sorted, .999), sorted[n-1],
			m1.NumGC-m0.NumGC, time.Duration(m1.PauseTotalNs-m0.PauseTotalNs))
		return lat
	}
	run(false)
	run(true)
	deadline := time.Now().Add(10 * time.Second)
	for delivered.Load() < 2*n && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if delivered.Load() != 2*n || e.DroppedEvents() != 0 {
		t.Fatalf("delivered %d of %d, dropped %d", delivered.Load(), 2*n, e.DroppedEvents())
	}
	runtime.KeepAlive(keep)
}

func BenchmarkQueuePush(b *testing.B) {
	q := newQueue(eventQueueLimit, overflowMark, Event{Type: EventOverflow})
	go func() {
		for {
			if _, ok := q.pop(); !ok {
				return
			}
		}
	}()
	defer q.close()
	ev := Event{Type: EventRegState, RemoteURI: "sip:alice@example.org"}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		q.push(ev)
	}
}
