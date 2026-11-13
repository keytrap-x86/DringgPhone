# Threading model

| Thread | Owner | Runs | May touch PJSIP |
|---|---|---|---|
| **Engine thread** | core | Command queue + `Endpoint::libHandleEvents()` poll loop (≤10 ms slices). All PJSUA2 objects are created, used and destroyed here. All PJSUA2 callbacks fire here. | Yes — exclusively |
| **Event thread** | core | Pops `dg_event`s from a FIFO and invokes `on_event` | No |
| **Media threads** | PJSIP | Sound device I/O, conference bridge clock, RTP | Internal only; the core runs no code on them |
| **Caller threads** | app | Call `dg_*`; each call posts a task to the engine thread and waits for its result | No |

PJSUA2 is configured with `threadCnt = 0` and `mainThreadOnly = false`; the engine thread is the only
thread that polls the SIP stack, so SIP state is single-threaded by construction and the core needs no
locks around its account/call model.

## Rules

1. **Core model state is engine-thread-confined.** No mutex protects it; code that is not on the
   engine thread must post a task. A debug assertion (`DG_ASSERT_ENGINE_THREAD`) guards entry points.
2. **Commands are synchronous to the caller, asynchronous to the network.** A posted task returns as
   soon as PJSIP has accepted or rejected the request.
3. **Re-entrancy.** A `dg_*` call made *on the engine thread* (not possible from app code, only from
   core internals) runs inline. A call from the event thread posts and waits like any other caller —
   safe because the engine thread never waits on the event thread.
4. **The engine thread never blocks on app code.** Events are queued, not delivered inline.
5. **Shutdown order**: reject new commands → hang up calls → unregister (bounded 2 s wait) →
   `libDestroy` on the engine thread → stop engine thread → drain and stop event thread → free.
   `dg_engine_destroy` from the event/log callback is refused to avoid self-join.
6. **Only two queues exist** (commands, events), both mutex + condition-variable MPSC queues. The
   event queue is unbounded but events are small and rate-limited by SIP activity.
7. **Audio path**: no core or app code runs in the audio callback. Level meters (M4) are read by
   polling PJSIP's conference port levels from the engine thread on a timer.

8. **Media-thread callbacks.** PJSUA's media worker thread stays enabled. Received DTMF does not go
   through PJSUA2 call objects: `CallManager` installs its own `on_dtmf_event`, whose media-thread
   path reads only a static slot → call-id table of atomics and posts a task to the engine thread.
   No object that the engine thread can free is reachable from a media thread.

## Platform notes

- Android: the event thread is attached to the JVM by the JNI shim on first callback and detached at
  thread exit. PJSIP-created threads never call into Java.
- iOS/macOS: `AVAudioSession` activation is driven by the app (CallKit `didActivate`), which then
  tells the core to start the sound device (M9 adds the explicit ABI hook).
- .NET: the callback is `[UnmanagedCallersOnly]`; it must not throw.
