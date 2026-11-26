// Package app is the headless application core of the desktop DringgPhone: everything between the process and the
// screens. It assembles the tested packages (identity, storage, the SIP engine and its event pump, the intents store, the
// realtime client, the OS integrations) in the order of the Rust application's `main`, runs every blocking intent on one of TWO
// strictly FIFO lanes (the call lane and the slow lane, see lanes.go), publishes the state to the UI without ever running UI code under the store's lock, and shuts it all
// down in a bounded, ordered, idempotent sequence. It owns no window and imports no MyGo package: what needs the toolkit is
// handed in by main.go as plain values and functions (SystemHost).
//
// # Phases
//
//	Parse(args, env)        the command line, through links.ParseInvocation; pure; --help and usage errors end here
//	NewBoot(deps, options)  phase 1, before the toolkit runs: identity, folders, single instance, watchdog
//	Boot.Build()            phase 2, once the toolkit runs (the OS language): language, preferences, engine options,
//	                        contacts, deferred engine, trace, credential store, gateway, store, queue, realtime, OS backends
//	Core.Start()            returns at once; on the slow lane: OS integrations armed, engine created, pump started,
//	                        store started (saved accounts restored)
//	Core.RequestQuit(...)   the shutdown, on its own goroutine; Core.OnExit(code) is where the process ends
//
// # What the screens use
//
//	Snapshot / Subscribe    one consistent publication (state, meta, realtime view, unverified calls, tray, OS status, quit
//	                        pending, ticking) with a revision; wake-ups are coalesced, run outside every lock of the store,
//	                        and come once a second while a call duration is displayed
//	Run / Submit / Wait     blocking work on the slow lane (RunCall / SubmitCall / WaitCall: the call lane); results come back
//	                        through UIHooks.Dispatch; the lanes and the owner of every model are described in lanes.go
//	MainUI / FinishRun      the main window's life (one window, real focus, close) and every way out of the toolkit's Run
//	named intents           PlaceCall, Answer, HangUp, ... DismissCall, DismissTransferMessage, DismissError, ClearMissedCalls
//	                        (call lane, state only), RetryRegistration (slow lane: the engine's set_registered, as the Rust
//	                        "Try again"), HistoryReload, AudioSelectInput, ContactsLoad, ... (lanes.go)
//	UIHooks / SetUI         what the core asks of the screens (show a window, open settings, confirm a quit, prefill)
//	DecideWindowClosed ...  the close / quit / start-hidden rules as pure functions. EVERY quit path asks while a call is live:
//	                        the in-window shortcut and the tray (QuitConfirming), the OS quit (menu Quit, Cmd+Q, signals:
//	                        OnNativeQuit / DecideNativeQuit), and closing the window with no tray (CloseRequested /
//	                        DecideCloseRequest refuse the close and ask in the open window). The OS ending the session never
//	                        asks (ShutdownSession). Snapshot.Now and Snapshot.Consultation carry the clock and the supervised
//	                        transfer the views read.
//
// # Threads
//
// The UI goroutine never calls a blocking method. Each lane worker is the only goroutine that touches the models it owns
// (the ones that are not safe for concurrent use). The engine pump goroutine (owned by internal/engine) applies events to the store and, on an
// event loss, enqueues the re-reads on the queue. The publisher goroutine runs the OS reactions in order and wakes the UI
// subscribers. See Core for the full list.
package app
