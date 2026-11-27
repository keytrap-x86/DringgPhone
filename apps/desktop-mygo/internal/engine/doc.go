// Package engine is the adapter between the app logic and the C++ SIP core: a Go port of the Rust crate
// `dringg-app-engine`. It implements the app's [appengine.EngineClient] over the no-cgo binding
// (internal/dgcore), creates the engine with the TLS and database fallback policy, and runs the event
// pump that maps core events to domain events.
//
// # Threading contract
//
// Exactly as in Rust: every [CoreEngine] method is a synchronous pass-through to ONE dg_* call. It blocks
// until the core's engine thread has executed the request (a few milliseconds; never on a network round trip
// or the sound device, those outcomes arrive as events). The adapter adds no locking, no queue, no retry and
// no goroutine to commands. Consequently NO method of this package that talks to the core may run on the UI
// goroutine: [Create] and [CoreEngine.Shutdown] block for about a second. The package cannot detect a UI
// goroutine; the contract is documented per method and the app's intents layer (which runs them on workers)
// is the enforcement point. Methods are safe for concurrent use; calls after Shutdown fail with
// InvalidState "engine has been shut down" (the Rust binding's message).
//
// # Event flow and goroutines
//
//	core event thread -> dgcore queue (growable, no loss below 100 000) -> dgcore delivery goroutine
//	  -> [Pump] hand-off channel (bounded) -> ONE pump goroutine -> map -> Sink.Event -> Sink.Observer
//
// The pump goroutine is the Go counterpart of Rust's "dringg-app-events" thread: the only goroutine that this
// package starts (by [Pump.Start]); the sink therefore runs serially, in core order, on a goroutine that is
// neither the core's thread nor the UI goroutine (marshal to the UI yourself, e.g. with async). dgcore's own
// delivery goroutine only forwards into the bounded hand-off channel, so a slow sink back-pressures into
// dgcore's queue (where the overflow marker lives) instead of growing an unbounded second queue. Events that
// arrive before [Pump.Start] wait in the hand-off channel and in dgcore's queue, as Rust's channel buffers
// them: create the engine first, start the pump when the consumer exists.
//
// # Shutdown and its bounded drain
//
// Like Rust's pump, [CoreEngine.Shutdown] lets the events that were emitted while the core was destroyed
// reach the sink: after dg_engine_destroy returned (no callback can fire any more) the events still queued in
// dgcore are forwarded in order, and the pump's buffer is drained, until everything is delivered or
// [ShutdownDrainDeadline] (500 ms) has passed; a stuck sink can therefore never hold Shutdown longer. Called
// from the sink itself, Shutdown skips the drain. What is guaranteed, and what is not (notably: only
// [Pump.Join] returning true ends delivery), is stated on [CoreEngine.Shutdown].
//
// # Resync
//
// dgcore inserts one in-band overflow marker when its queue hit the 100 000 safety cap and events were
// lost. Rust has no equivalent (its channel is unbounded). The pump never maps the marker to a domain
// event (domain.Event is sealed and "Unknown(-1)" would hide it): it calls [Sink.Resync] at that position of
// the stream, and [Pump.Start] refuses a sink without one. The ABI has no query for live accounts or calls,
// so the policy is: re-read what can be listed (saved accounts, history, devices), call HandleNetworkChange
// so the core reports every registration again, and treat every tracked call as unverified.
// [ResyncAfterLoss] performs the adapter's part; the call-tracking part belongs to the wiring layer
// (see resync.go).
//
// # Development guard
//
// [Options.AssertOffUI], when set (development builds), runs at the entry of every EngineClient method that
// talks to the core, so a call from the UI goroutine is found the first time it happens.
//
// # Trust modes
//
// [Options.Trust]: TrustSystem (default; the only production mode) verifies against the operating system's trust
// store; TrustFileOnly against [Options.ExtraCAFile] alone; TrustOff creates the engine with TLS disabled, so the
// core loads no trust anchor at all (tests: nothing reads the macOS Keychain trust settings, the Linux bundle or the
// Windows ROOT store). A release build ignores TrustOff. TLSStatus reports "unavailable" for TrustOff and "available"
// for the other two. No test of this module creates a real engine with the system trust.
//
// # Windows
//
// The core has no Windows system trust store: Create builds a PEM bundle from the ROOT store (trust.go,
// trust_windows.go; the filter honours CAPI's enhanced key usage including the store-entry property, as
// rustls-native-certs does) and DNS servers must be passed in [Options.DNSServers] by the wiring
// (internal/platform/dns). The Windows files are compile-checked, not executed.
//
// # Secrets
//
// The password of AddAccount (a domain.Secret) is revealed once, when the binding configuration is built (accountConfig), and goes straight to the C call (dgcore zeroes its byte copy
// afterwards); nothing here stores, logs or formats it. Log lines of the core never contain passwords (header).
package engine
