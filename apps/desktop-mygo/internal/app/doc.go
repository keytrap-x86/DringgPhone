// Package app is the headless application core of the desktop DringgPhone: everything between the process and the
// screens. It assembles the tested packages (identity, storage, the SIP engine and its event pump, the intents store, the
// realtime client, the OS integrations) in the order of the Rust application's `main`, runs every blocking intent on ONE
// serial command queue, publishes the state to the UI without ever running UI code under the store's lock, and shuts it all
// down in a bounded, ordered, idempotent sequence. It owns no window and imports no MyGo package: what needs the toolkit is
// handed in by main.go as plain values and functions (SystemHost).
//
// # Phases
//
//	Parse(args, env)        the command line, through links.ParseInvocation; pure; --help and usage errors end here
//	NewBoot(deps, options)  phase 1, before the toolkit runs: identity, folders, single instance, watchdog
//	Boot.Build()            phase 2, once the toolkit runs (the OS language): language, preferences, engine options,
//	                        contacts, deferred engine, trace, credential store, gateway, store, queue, realtime, OS backends
//	Core.Start()            returns at once; on the queue worker: OS integrations armed, engine created, pump started,
//	                        store started (saved accounts restored)
//	Core.RequestQuit(...)   the shutdown, on its own goroutine; Core.OnExit(code) is where the process ends
//
// # What the screens use
//
//	Snapshot / Subscribe    the state, the meta, the realtime view, the unverified calls, the tray and OS status; wake-ups
//	                        are coalesced and run outside every lock of the store
//	Run / Submit / Wait     blocking work on the queue; results come back through UIHooks.Dispatch
//	named intents           PlaceCall, Answer, HangUp, ... HistoryReload, AudioSelectInput, ContactsLoad, ... (intents.go)
//	UIHooks / SetUI         what the core asks of the screens (show a window, open settings, confirm a quit, prefill)
//	DecideWindowClosed ...  the close / quit / start-hidden rules as pure functions
//
// # Threads
//
// The UI goroutine never calls a blocking method. The queue worker is the only goroutine that touches the models that are
// not safe for concurrent use. The engine pump goroutine (owned by internal/engine) applies events to the store and, on an
// event loss, enqueues the re-reads on the queue. The publisher goroutine runs the OS reactions in order and wakes the UI
// subscribers. See Core for the full list.
package app
