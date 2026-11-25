package secrets

// MainThreadPredicate returns a predicate that is true when the calling goroutine currently runs on the process's
// main OS thread, for use as Options.OnUIGoroutine (a call from the UI thread would block it, and the Rust bridge
// refuses it for the same reason). It returns nil where the main thread cannot be identified cheaply without cgo
// (an Options.OnUIGoroutine of nil is simply inactive).
//
//	macOS    pthread_main_np() through purego (libSystem; no side effect).
//	Windows  GetCurrentThreadId() compared with the id captured when this package was initialised.
//	Linux    gettid() == getpid() (the main thread's tid is the pid).
//
// LIMITS, precisely. A Go goroutine is not tied to an OS thread unless it called runtime.LockOSThread. The runtime
// runs package initialisation (and so the capture on Windows) on the main thread with the main goroutine locked to
// it. The predicate is therefore meaningful only when the UI framework runs its event loop on that locked main
// thread (the usual requirement of macOS and Windows GUI toolkits: the loop goroutine calls runtime.LockOSThread
// from an init function or at the start of main and never unlocks). Then:
//
//   - true  means the caller is the locked main goroutine, i.e. the UI loop: the call is refused;
//   - false means the caller is any other goroutine.
//
// If the UI loop is NOT locked to the main thread, the answer says nothing about the UI: another goroutine may be
// scheduled on the main thread (false positive) and the UI goroutine may be elsewhere (false negative). It is a
// development aid that catches the mistake of calling the Store from UI code, not a guarantee, and it cannot see a
// UI that runs on a non-main thread (Android, or a toolkit that owns its own thread).
func MainThreadPredicate() func() bool { return mainThreadPredicate() }
