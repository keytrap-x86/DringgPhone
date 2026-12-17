// Command desktop-mygo is the native desktop DringgPhone (Go, MyGo native UI, no webview). This file is the composition
// root: it parses the command line, pins the storage, builds the application core (internal/app: identity, preferences,
// engine, store, command queue, event pump, realtime client, OS integrations, start-up and shutdown ordering), opens the
// main window (view.go: the shell with its five destinations) and connects the quit.
//
// An agent must never run this binary (docs/conventions.md): it opens a window.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/automation"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/platform/attention"
	"dringgphone/desktop/internal/platform/secrets"
	"dringgphone/desktop/internal/platform/selfupdate"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/resources"
)

func main() { os.Exit(run()) }

// windowRef holds the main window for the pieces that need it from other goroutines (attention, UI dispatch).
type windowRef struct {
	mu sync.Mutex
	w  *mygo.Window
}

func (r *windowRef) get() *mygo.Window {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.w
}

func (r *windowRef) set(w *mygo.Window) {
	r.mu.Lock()
	r.w = w
	r.mu.Unlock()
}

// closeGuarded adapts a toolkit window to app.CloseRequestWindow: the close event is preventable (CloseEvent.PreventDefault).
type closeGuarded struct{ *mygo.Window }

func (g closeGuarded) OnCloseRequest(fn func() bool) (off func()) {
	return g.Window.OnClose(func(e *mygo.CloseEvent) {
		if fn() {
			e.PreventDefault()
		}
	})
}

func run() int {
	// 1. The command line: pure; --help and a usage error end here, before anything is touched.
	parsed := app.Parse(os.Args[1:], os.LookupEnv)
	for _, l := range parsed.Stderr {
		fmt.Fprintln(os.Stderr, l)
	}
	if parsed.Exit {
		fmt.Fprint(os.Stdout, parsed.Stdout)
		return parsed.ExitCode
	}
	// 2. Before anything can persist, MyGo is told to keep its user data, cache and logs under this build's own folders
	// (paths.go). Without it the default user-data folder would be the production folder of the native app.
	if err := configureStorage(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return app.ExitFailed
	}
	if err := tokens.RegisterFonts(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return app.ExitFailed
	}

	// 3. Phase 1 of the start-up (identity, single instance, watchdog): a second launch ends here.
	win := &windowRef{}
	var core *app.Core
	host := app.SystemHost{
		IsUIGoroutine: secrets.MainThreadPredicate(),
		OSLanguages:   mygo.App.PreferredLanguages, // called once MyGo runs (inside WhenReady)
		URLHost:       mygo.App,
		AppVersion:    mygo.App.Version,
		RingtoneWAV:   resources.RingtoneWAV,
		KeyToneFiles:  resources.KeyTones(),
		MainWindow: func() attention.Window {
			if w := win.get(); w != nil {
				return attention.MyGoWindow{W: w}
			}
			return nil
		},
	}
	deps := app.SystemDeps(os.Args[1:], host)
	// The journal is also written to the identity's log folder (configureStorage ran first), except in a scripted or isolated run.
	if parsed.Options.Autopilot == nil && !parsed.Options.NoOSIntegration {
		if logs, err := mygo.App.Path(mygo.PathLogs); err == nil && logs != "" {
			deps.LogFile = filepath.Join(logs, app.LogFileName)
		}
	}
	var nativePilot *automation.Driver
	if parsed.Options.Autopilot != nil {
		var err error
		nativePilot, err = automation.New(automation.Options{
			Post: mygo.App.WhenReady,
			WindowID: func() int {
				if w := win.get(); w != nil {
					return w.ID()
				}
				return 0
			},
			Validate: func(name string) bool {
				if !strings.HasPrefix(name, "call-") {
					return true
				}
				if core == nil {
					return false
				}
				id, ok := core.Snapshot().DialEffective.Get()
				return ok && id.String() == strings.TrimPrefix(name, "call-")
			},
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "[dringg] native UI autopilot is unavailable in this build")
			return app.ExitFailed
		}
		defer nativePilot.Close()
		deps.AutopilotUI = nativePilot
	}
	boot := app.NewBoot(deps, parsed.Options)
	if boot.Exit {
		if boot.Fatal != nil && !app.StderrIsTerminal(os.Stderr) {
			// Launched from the Dock, the Start menu or a launcher: nobody reads stderr, so the user is told in a native
			// message box (MyGo offers one without a window; it needs the toolkit to run, hence WhenReady).
			code, n := boot.Code, boot.Fatal
			mygo.App.WhenReady(func() {
				mygo.Dialog.Error(n.Title, n.Message)
				mygo.App.Exit(code)
			})
			_ = mygo.App.Run()
		}
		return boot.Code
	}
	b := boot.Boot

	// The theme manager persists nothing of its own (a memory store): the saved appearance is the core's preference
	// (<app id>.pref.appearance, values system, light, dark), which Settings writes and seedAppearance reads once the core exists,
	// before the first window opens.
	themes := theme.NewManager(&prefs.Memory{}, "", func(source string) { mygo.Theme.SetSource(mygo.ThemeSource(source)) })
	themes.Start() // before Run: until the saved appearance is read, the system's

	var incoming *app.IncomingUI
	gate := &windowGate{}
	var root *shell.Window // built with the core, in WhenReady
	// The update flow (updates.go): built with the core; relaunch is set when its Restart began the quit.
	var updates *selfupdate.Service
	var relaunch atomic.Bool
	// startRelaunch: the relaunch is the launch's own (an update installed before the engine started), not the user's Restart.
	var startRelaunch atomic.Bool
	exit := func(code int) {
		mygo.App.WhenReady(func() {
			if nativePilot != nil {
				nativePilot.Close()
			}
			if incoming != nil {
				incoming.Stop()
			}
			if updates != nil {
				go updates.Close() // cancels a check or a download in flight; never waited for on the UI goroutine
			}
			finishExit(code, relaunch.Load(), exitToolkit{
				Exit: mygo.App.Exit,
				Relaunch: func() {
					if core != nil {
						core.PrepareRelaunch() // the instance endpoint is free before the replacement starts (idempotent)
					}
					args := relaunchArgs(os.Args[1:])
					if startRelaunch.Load() {
						args = startupRelaunchArgs(os.Args[1:]) // the launch goes on as it was opened
					}
					mygo.App.Relaunch(args...)
				},
				AfterFunc: func(d time.Duration, f func()) { time.AfterFunc(d, f) },
			})
		})
	}

	// The window's life (one window, focus, close) is app.MainUI; this only creates the toolkit window.
	var mainUI *app.MainUI
	newWindow := func() (app.UIWindow, error) {
		// The chrome the integrated title bar needs, per OS (kit.TitleBarWindowOptions). The options are copied into the literal
		// below: the web guard (internal/noweb) wants NewWindow to be given a literal that carries Content.
		var base mygo.WindowOptions // only the title bar fields of the result are used
		chrome := kit.TitleBarWindowOptions(kit.CurrentOS(), base)
		winW, winH, minW, minH := mainWindowBounds(mygo.Screen.PrimaryDisplay().WorkArea)
		w, err := tryCreateWindow(func() *mygo.Window {
			return mygo.NewWindow(mygo.WindowOptions{
				Title:                appName,
				StateKey:             "main", // the window remembers its place and size; the folder is the development identity's (configureStorage ran first)
				Width:                winW,
				Height:               winH,
				MinWidth:             minW,
				MinHeight:            minH,
				BackgroundColor:      tokens.WindowBackgroundCSS, // follows the appearance before the first paint
				TitleBarStyle:        chrome.TitleBarStyle,
				TrafficLightPosition: chrome.TrafficLightPosition,
				HideWindowButtons:    chrome.HideWindowButtons,
				Content:              ui.View(root.View),
			})
		})
		if err != nil {
			return nil, err
		}
		win.set(w)
		root.SetChrome(kit.NativeChrome(w))
		root.Bind(w)
		off := themes.Subscribe(func(theme.Preference) { w.Update(func() {}) })
		w.OnClosed(func() {
			off()
			root.Unbind()
			win.set(nil)
		})
		return closeGuarded{w}, nil
	}

	// Closing the last window must not quit by itself: the core decides (close-to-tray, or the shutdown first).
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if core == nil {
			return
		}
		// Every OS quit (the menu, Cmd+Q, SIGINT, SIGTERM) goes through the core's rule (app.DecideNativeQuit): the session end
		// shuts down synchronously and cannot be cancelled; a live call asks first (the toolkit's quit is prevented, the app
		// stays); anything else starts the shutdown, and the process ends with App.Exit(code), which keeps the exit code (the
		// quit's own grace path would exit 0). After the user confirmed, a second pass finds the shutdown running and asks nothing.
		if core.OnNativeQuit(e.SessionEnding).Prevent() {
			e.PreventDefault()
		}
	})
	mygo.App.OnDidBecomeActive(func() {
		if core != nil {
			core.AppActivated()
		}
	})
	bindMainActivation(mygo.App, gate.Show)

	mygo.App.WhenReady(func() {
		// 4. Phase 2: the core. It needs the running toolkit (the OS language), so it is built here.
		c, err := b.Build()
		if err != nil {
			fmt.Fprintf(os.Stderr, "[dringg] start-up failed: %v\n", err)
			exit(app.ExitFailed)
			return
		}
		core = c
		core.OnExit(exit)
		// Updates: none under --autopilot or --no-os-integration (a scripted or isolated run reaches no update feed). A status
		// change redraws the main window.
		var flow settings.Updates
		if parsed.Options.Autopilot == nil && !parsed.Options.NoOSIntegration {
			updates = newUpdates(mygo.App.WhenReady)
			var lastPhase atomic.Int32
			lastPhase.Store(-1)
			updates.Subscribe(func(st selfupdate.Status) {
				if st.Known && lastPhase.Swap(int32(st.Phase)) != int32(st.Phase) {
					core.Logf("updates: %s", updateLogLine(st))
				}
				if w := win.get(); w != nil {
					w.Update(func() {})
				}
			})
			flow = appUpdates{Service: updates, core: core, relaunch: &relaunch}
		}
		root = mountWith(core, themes, kit.CurrentOS(), flow, mygo.App.Version())
		if nativePilot != nil {
			root.SetProbes(nativePilot.Probes())
		}
		var showCalls func()
		incoming = app.NewIncomingUI(core, app.IncomingToolkit{
			Post:       mygo.App.WhenReady,
			Foreground: func() bool { w := mainUI.Window(); return w != nil && w.IsFocused() },
			Present:    func() { gate.AfterRelease(mainUI.OpenIncoming) },
			After:      incomingFocusTimer(kit.CurrentOS()),
			NewWindow: func() app.IncomingWindow {
				x, y := incomingPosition(mygo.Screen.PrimaryDisplay().WorkArea)
				w, err := tryCreateWindow(func() *mygo.Window {
					return mygo.NewWindow(mygo.WindowOptions{
						Title: appName, Width: int(tokens.IncomingPopupWidth), Height: int(tokens.IncomingPopupHeight),
						X: x, Y: y, Hidden: true, Frameless: true, Panel: true,
						AlwaysOnTop: true, SkipTaskbar: true, DisableResize: true, DisableClose: true,
						BackgroundColor: tokens.WindowBackgroundCSS,
						Content: ui.View(func(c *ui.Context) {
							root.PopupView(c, func() {
								if showCalls != nil {
									showCalls()
								}
							})
						}),
					})
				})
				if err != nil {
					fmt.Fprintln(os.Stderr, "[dringg] the incoming-call panel could not be opened")
					return nil
				}
				off := themes.Subscribe(func(theme.Preference) { w.Update(func() {}) })
				w.OnClosed(off)
				return w
			},
		})
		mainUI = app.NewMainUI(core, app.UIToolkit{
			Post: mygo.App.WhenReady, NewWindow: newWindow, Changed: incoming.Refresh,
			OpenFailed: func(message string) {
				if !app.StderrIsTerminal(os.Stderr) {
					mygo.Dialog.Error(appName, message)
				}
			},
		})
		// MainUI provides Dispatch and ShowMain; the shell adds ShowCalls, OpenSettings and PrefillDial (a launch link fills the
		// dial field and never dials). ConfirmQuit stays unset, so a quit with live calls sets Snapshot.QuitPending and the
		// window asks.
		//
		// EVERY way the window opens goes through one gate (windowGate): the first window of the start (openWindow), and every
		// ShowMain of the core (a second launch, a launch link, the tray's Show, a quit guard to draw, a show that arrived before
		// the screens attached: Core.SetUI delivers it just below) wait for the saved appearance or its fallback, and none opens
		// once the shutdown began.
		gate.quitting = core.Quitting
		hooks := mainUI.Hooks()
		gate.show = hooks.ShowMain
		hooks.ShowMain = gate.Show
		hooks = root.Hooks(hooks)
		showCalls = hooks.ShowCalls
		core.SetUI(hooks)
		incoming.Start()
		// The saved appearance is read on the SLOW lane BEFORE Start queues the engine behind it, and the window opens once it is
		// applied: it never opens in the wrong appearance, and no file is read on the UI goroutine.
		//
		// The window also waits for the start itself (below): the engine starts and the window opens only once the update flow
		// has answered, so a launch that installs an update restarts before anything was shown or registered.
		first := &launch{core: core, relaunch: &relaunch, startRelaunch: &startRelaunch, open: func() {
			gate.Release(func() { openWindow(core, mainUI, mygo.App.WhenReady, parsed.Options.StartInTray) })
		}}
		seedAppearance(core, themes, mygo.App.WhenReady, first.AppearanceReady)
		if updates == nil {
			first.Start()
			return
		}
		// Updates come first (updates.go, holdStart): with automatic updates on, the feed is asked at once and what it has is
		// installed before the engine starts; the wait is bounded, and a launch without network starts at once (the flow tries
		// again until the network is there).
		holdStart(updates, startHold{
			Relaunched: parsed.Options.Relaunched,
			After: func(d time.Duration, f func()) func() {
				t := time.AfterFunc(d, func() { mygo.App.WhenReady(f) })
				return func() { t.Stop() }
			},
			Proceed: first.Start, Restart: first.Restart,
			CheckHold: startCheckHold, InstallHold: startInstallHold,
		})
		updates.Start() // returns at once: the probe and the first check run on its own goroutines
	})

	// Every way out of Run releases what exists: no core (phase 1 pieces), a core (the shutdown, bounded), a toolkit error.
	return app.FinishRun(b, core, mygo.App.Run(), os.Stderr)
}

type activationHost interface {
	OnActivate(func(hasVisibleWindows bool)) func()
}

// incomingFocusTimer is the timer of the panel's focus grace (app.IncomingFocusGrace). Only Windows gets one: the lost Answer
// click was observed there. Elsewhere nil keeps the immediate close on main-window focus.
func incomingFocusTimer(os kit.OS) func(time.Duration, func()) {
	if os != kit.Windows {
		return nil
	}
	return func(d time.Duration, f func()) { time.AfterFunc(d, func() { mygo.App.WhenReady(f) }) }
}

// OnActivate is the explicit Dock/Finder reopen request, distinct from merely
// becoming active (which only rechecks notification permission above). Always
// honor that user request, including a minimized window counted as visible.
// The gate queues a reopen received before core/theme setup and drops it on quit.
func bindMainActivation(host activationHost, show func()) {
	host.OnActivate(func(bool) { show() })
}

// windowGate is the one gate every opening of the main window passes: the first window of the start and every later show request of
// the core. Until Release (the saved appearance was applied, or its fallback ran out) a show is only remembered, so that no window ever
// opens in the wrong appearance, whichever way it was asked for; Release then opens the first window and, if a show was asked
// meanwhile, shows it. Nothing opens once the shutdown began (quitting). Show may be called from any goroutine; Release runs on the UI
// goroutine.
type windowGate struct {
	mu       sync.Mutex
	released bool
	queued   bool
	// A ringing request before appearance is ready needs only one guarded
	// presentation, regardless of how many incoming calls arrive meanwhile.
	afterRelease func()
	// show opens or shows the window (the hook MainUI provides); quitting reports that the shutdown began. Both are set before the
	// first Show or Release.
	show     func()
	quitting func() bool
}

func (g *windowGate) isQuitting() bool { return g.quitting != nil && g.quitting() }

// Show is the ShowMain hook: shows the window, or remembers to once the gate is released.
func (g *windowGate) Show() {
	g.mu.Lock()
	if !g.released {
		g.queued = true
		g.mu.Unlock()
		return
	}
	g.mu.Unlock()
	if g.isQuitting() || g.show == nil {
		return
	}
	g.show()
}

// AfterRelease defers the incoming presentation until the initial appearance is
// applied. Both callers and Release run on the UI goroutine. Unlike Show's plain
// activation request, fn rechecks current ringing before touching a window.
func (g *windowGate) AfterRelease(fn func()) {
	g.mu.Lock()
	if !g.released {
		g.afterRelease = fn
		g.mu.Unlock()
		return
	}
	g.mu.Unlock()
	if !g.isQuitting() {
		fn()
	}
}

// Release opens the gate: first opens (or deliberately does not open) the first window; a show asked before follows it. Idempotent.
func (g *windowGate) Release(first func()) {
	g.mu.Lock()
	if g.released {
		g.mu.Unlock()
		return
	}
	g.released = true
	queued := g.queued
	after := g.afterRelease
	g.queued = false
	g.afterRelease = nil
	g.mu.Unlock()
	if g.isQuitting() {
		return
	}
	first()
	if queued && !g.isQuitting() && g.show != nil {
		g.show()
	}
	if after != nil && !g.isQuitting() {
		after()
	}
}

// startCore is what openWindow needs of the application core.
type startCore interface {
	ApplyStartupLinks()
	AwaitTray(timeout time.Duration) app.TrayStatus
	KeepsRunningAfterClose() bool
	Quitting() bool
}

// windowOpener is the main window's controller (app.MainUI).
type windowOpener interface{ Open() }

// openWindow shows the first main window (or starts in the tray) once the gate was released. It never opens a window after the
// shutdown began: the check is repeated where the start in the tray waits for the tray, off the UI goroutine.
func openWindow(core startCore, mainUI windowOpener, post func(func()), startInTray bool) {
	if core.Quitting() {
		return
	}
	if !startInTray {
		mainUI.Open()
		core.ApplyStartupLinks()
		return
	}
	// --start-in-tray: the tray appears once the toolkit is ready, and it needs the main thread to be free, so the
	// decision is made off it and the window opened back on it.
	go func() {
		core.AwaitTray(3 * time.Second)
		post(func() {
			if core.Quitting() {
				return
			}
			if app.DecideStartHidden(true, core.KeepsRunningAfterClose()) {
				fmt.Fprintln(os.Stderr, "[dringg] started in the tray (no window)")
			} else {
				mainUI.Open()
			}
			core.ApplyStartupLinks()
		})
	}()
}
