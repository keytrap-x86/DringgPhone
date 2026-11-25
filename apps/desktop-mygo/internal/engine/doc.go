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
// # Shutdown (deviation from Rust)
//
// Events the core emits while it destroys the engine are forwarded only if the consumer keeps up; what is
// still queued in dgcore when destroy returns is discarded. Do not rely on a final Registration None or call
// Ended event, read what you need before [CoreEngine.Shutdown].
//
// # Resync (deviation from Rust)
//
// dgcore inserts one in-band overflow marker when its queue hit the 100 000 safety cap and events were
// lost. Rust has no equivalent (its channel is unbounded). The pump never maps the marker to a domain
// event (domain.Event is sealed and "Unknown(-1)" would hide it): it calls [Sink.Resync] at that position of
// the stream. What the app can re-read: audio devices, saved accounts, call history. What it cannot: the ABI
// has no query for live accounts or calls; a [CoreEngine.HandleNetworkChange] makes the core report
// every registration again (and re-INVITE live calls), and a call whose end event was lost stays visible
// until the user clears it. See Sink.
//
// # Secrets
//
// The password of AddAccount goes from the argument straight to the C call (dgcore zeroes its byte copy
// afterwards); nothing here stores, logs or formats it. Log lines of the core never contain passwords (header).
package engine
