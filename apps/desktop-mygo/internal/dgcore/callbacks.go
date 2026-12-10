package dgcore

import (
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Callback slots. purego (unix: 2000 slots) and syscall.NewCallback (windows: 1024 or more)
// hand out slots that are NEVER freed, so exactly TWO callbacks exist for the whole process,
// created once in Load. "2 callbacks per process" is a design constant, not a measurement:
// purego exposes no API to count or inspect the slots in use, so nothing asserts it at run
// time. Engines are told apart by an integer handle passed as user_data; a stale or unknown
// handle (after Destroy) is dropped. Handles are never reused.
//
// Both callbacks have the same Go signature on every OS: pointer-sized arguments and one
// uintptr result (syscall.NewCallback requires exactly one uintptr-sized result; the C side
// declares void and ignores rax). `level` arrives widened; it is truncated to int32 here.
//
// What the callbacks guarantee (the exact statement, ADR 0016): they never wait for the
// consumer and never take a lock that is held across consumer code. Their work is a registry
// read lock, a copy of the event/line, and a push into a queue under a mutex that is held only
// for a few memory operations (an allocation when the ring grows). They are NOT hard real
// time: a callback enters Go through the runtime (cgocallback / a purego trampoline), so it
// can be delayed by a stop-the-world GC phase, by the Go scheduler, or by allocation. The
// core's event thread is serial, so a delayed callback delays the next event, never loses it.
// Latency numbers: TestQueuePushLatencyUnderAllocationPressure.

var (
	cbOnce     sync.Once
	eventCB    uintptr
	logCB      uintptr
	nextHandle atomic.Uintptr

	regMu    sync.RWMutex
	registry = map[uintptr]*Engine{}

	// Callback activity counters (diagnostics, tests).
	cbEvents atomic.Uint64
	cbLogs   atomic.Uint64
	// cbStale counts callbacks whose handle was unknown. Against a conforming core it stays 0:
	// the header promises "after return [of dg_engine_destroy] no callback will fire", and the
	// handle is unregistered only after that call returned. A non-zero value therefore means
	// the core fired a callback after destroy (a core bug) or with a foreign user_data.
	// Callbacks with a nil event or nil message are ignored and are not counted here.
	cbStale atomic.Uint64
	// cbEventSizeBad counts events whose struct_size differs from the Go mirror; cbEventSize is
	// the last struct_size seen. A newer core may legitimately report a larger size (the extra
	// fields are ignored); an older one a smaller size (the missing fields stay zero).
	cbEventSizeBad atomic.Uint64
	cbEventSize    atomic.Uint32
)

func initCallbacks() {
	cbOnce.Do(func() {
		eventCB = purego.NewCallback(onEvent)
		logCB = purego.NewCallback(onLog)
	})
}

func register(e *Engine) uintptr {
	h := nextHandle.Add(1)
	regMu.Lock()
	registry[h] = e
	regMu.Unlock()
	return h
}

func unregister(h uintptr) {
	regMu.Lock()
	delete(registry, h)
	regMu.Unlock()
}

func lookup(h uintptr) *Engine {
	regMu.RLock()
	defer regMu.RUnlock()
	return registry[h]
}

// onEvent runs on the core's event thread. It copies the event, pushes it to the queue and
// returns: it never waits for the consumer and never calls it (see the guarantee above).
func onEvent(ev unsafe.Pointer, userData uintptr) uintptr {
	cbEvents.Add(1)
	if ev == nil {
		return 0
	}
	e := lookup(userData)
	if e == nil {
		cbStale.Add(1)
		return 0
	}
	e.events.push(decodeEvent(ev))
	return 0
}

// onLog runs on an arbitrary core thread (any of them, concurrently).
func onLog(level uintptr, msg *byte, userData uintptr) uintptr {
	cbLogs.Add(1)
	if msg == nil {
		return 0
	}
	e := lookup(userData)
	if e == nil {
		cbStale.Add(1)
		return 0
	}
	if e.logs != nil {
		e.logs.push(logLine{level: LogLevel(int32(level)), text: goString(msg)})
	}
	return 0
}

type logLine struct {
	level LogLevel
	text  string
}

// decodeEvent copies a core-owned dg_event completely. The copy is capped at
// min(struct_size, sizeof); every field not entirely inside the reported size is zero, so a
// struct_size that ends in the middle of a field (an older core) never yields a half-copied
// pointer. It also records the reported size for the diagnostics.
func decodeEvent(p unsafe.Pointer) Event {
	n := *(*uint32)(p)
	cbEventSize.Store(n)
	if n != uint32(unsafe.Sizeof(cEvent{})) {
		cbEventSizeBad.Add(1)
	}
	return decodeEventN(p, n)
}

func decodeEventN(p unsafe.Pointer, n uint32) Event {
	var c cEvent
	if max := uint32(unsafe.Sizeof(c)); n > max {
		n = max
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&c)), n), unsafe.Slice((*byte)(p), n))
	zeroBeyond(&c, n)
	return Event{
		Type: EventType(c.Type), AccountID: c.AccountID, CallID: c.CallID, RegState: RegState(c.RegState),
		CallState: c.CallState, Direction: c.Direction, MediaState: c.MediaState, SIPStatus: c.SIPStatus,
		SRTPActive: c.SRTPActive != 0, DTMFDigit: byte(c.DTMFDigit),
		RemoteURI: goString(c.RemoteURI), Reason: goString(c.Reason), Codec: goString(c.Codec),
		TransferState: c.TransferState, AudioState: c.AudioState, PushToken: goString(c.PushToken),
		PresenceID: c.PresenceID, PresenceState: c.PresenceState,
		RecordingState: c.RecordingState, RecordingDurationMs: c.RecordingDurationMs,
		RecordingPath: goString(c.RecordingPath),
	}
}

// zeroBeyond clears every field of c whose end offset exceeds n (the first n bytes are valid).
func zeroBeyond(c *cEvent, n uint32) {
	base := unsafe.Pointer(c)
	zero := func(off, size uintptr) {
		if uintptr(n) < off+size {
			clearBytes(unsafe.Slice((*byte)(unsafe.Add(base, off)), size))
		}
	}
	zero(unsafe.Offsetof(c.Type), unsafe.Sizeof(c.Type))
	zero(unsafe.Offsetof(c.AccountID), unsafe.Sizeof(c.AccountID))
	zero(unsafe.Offsetof(c.CallID), unsafe.Sizeof(c.CallID))
	zero(unsafe.Offsetof(c.RegState), unsafe.Sizeof(c.RegState))
	zero(unsafe.Offsetof(c.CallState), unsafe.Sizeof(c.CallState))
	zero(unsafe.Offsetof(c.Direction), unsafe.Sizeof(c.Direction))
	zero(unsafe.Offsetof(c.MediaState), unsafe.Sizeof(c.MediaState))
	zero(unsafe.Offsetof(c.SIPStatus), unsafe.Sizeof(c.SIPStatus))
	zero(unsafe.Offsetof(c.SRTPActive), unsafe.Sizeof(c.SRTPActive))
	zero(unsafe.Offsetof(c.DTMFDigit), unsafe.Sizeof(c.DTMFDigit))
	zero(unsafe.Offsetof(c.RemoteURI), unsafe.Sizeof(c.RemoteURI))
	zero(unsafe.Offsetof(c.Reason), unsafe.Sizeof(c.Reason))
	zero(unsafe.Offsetof(c.Codec), unsafe.Sizeof(c.Codec))
	zero(unsafe.Offsetof(c.TransferState), unsafe.Sizeof(c.TransferState))
	zero(unsafe.Offsetof(c.AudioState), unsafe.Sizeof(c.AudioState))
	zero(unsafe.Offsetof(c.PushToken), unsafe.Sizeof(c.PushToken))
	zero(unsafe.Offsetof(c.PresenceID), unsafe.Sizeof(c.PresenceID))
	zero(unsafe.Offsetof(c.PresenceState), unsafe.Sizeof(c.PresenceState))
	zero(unsafe.Offsetof(c.RecordingState), unsafe.Sizeof(c.RecordingState))
	zero(unsafe.Offsetof(c.RecordingDurationMs), unsafe.Sizeof(c.RecordingDurationMs))
	zero(unsafe.Offsetof(c.RecordingPath), unsafe.Sizeof(c.RecordingPath))
}

func clearBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// Diagnostics reports process-wide counters (tests and the ADR measurements).
type Diagnostics struct {
	LiveEngines                                  int // engines registered right now
	EventsFromCore, LogsFromCore, StaleCallbacks uint64
	// LastEventStructSize is the struct_size the core reported on the latest event (0 = none
	// yet); EventSizeMismatches counts events whose size differed from the Go mirror.
	LastEventStructSize uint32
	EventSizeMismatches uint64
}

// Stats returns the counters.
func Stats() Diagnostics {
	regMu.RLock()
	n := len(registry)
	regMu.RUnlock()
	return Diagnostics{LiveEngines: n, EventsFromCore: cbEvents.Load(), LogsFromCore: cbLogs.Load(),
		StaleCallbacks: cbStale.Load(), LastEventStructSize: cbEventSize.Load(), EventSizeMismatches: cbEventSizeBad.Load()}
}
