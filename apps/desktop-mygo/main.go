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
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/platform/attention"
	"dringgphone/desktop/internal/platform/secrets"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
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
	host := app.SystemHost{
		IsUIGoroutine: secrets.MainThreadPredicate(),
		OSLanguages:   mygo.App.PreferredLanguages, // called once MyGo runs (inside WhenReady)
		URLHost:       mygo.App,
		RingtoneWAV:   resources.RingtoneWAV,
		MainWindow: func() attention.Window {
			if w := win.get(); w != nil {
				return attention.MyGoWindow{W: w}
			}
			return nil
		},
	}
	boot := app.NewBoot(app.SystemDeps(os.Args[1:], host), parsed.Options)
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

	var core *app.Core
	var root *shell.Window // built with the core, in WhenReady
	exit := func(code int) { mygo.App.Exit(code) }

	// The window's life (one window, focus, close) is app.MainUI; this only creates the toolkit window.
	var mainUI *app.MainUI
	newWindow := func() app.UIWindow {
		// The chrome the integrated title bar needs, per OS (kit.TitleBarWindowOptions). The options are copied into the literal
		// below: the web guard (internal/noweb) wants NewWindow to be given a literal that carries Content.
		var base mygo.WindowOptions // only the title bar fields of the result are used
		chrome := kit.TitleBarWindowOptions(kit.CurrentOS(), base)
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:                appName,
			StateKey:             "main", // the window remembers its place and size; the folder is the development identity's (configureStorage ran first)
			Width:                960,
			Height:               640,
			MinWidth:             320,
			MinHeight:            480,
			BackgroundColor:      tokens.WindowBackgroundCSS, // follows the appearance before the first paint
			TitleBarStyle:        chrome.TitleBarStyle,
			TrafficLightPosition: chrome.TrafficLightPosition,
			HideWindowButtons:    chrome.HideWindowButtons,
			Content:              ui.View(root.View),
		})
		win.set(w)
		root.SetChrome(kit.NativeChrome(w))
		root.Bind(w)
		off := themes.Subscribe(func(theme.Preference) { w.Update(func() {}) })
		w.OnClosed(func() {
			off()
			root.Unbind()
			win.set(nil)
		})
		return closeGuarded{w}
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
		root = mount(core, themes, kit.CurrentOS())
		mainUI = app.NewMainUI(core, app.UIToolkit{Post: mygo.App.WhenReady, NewWindow: newWindow})
		// MainUI provides Dispatch and ShowMain; the shell adds ShowCalls, OpenSettings and PrefillDial (a launch link fills the
		// dial field and never dials). ConfirmQuit stays unset, so a quit with live calls sets Snapshot.QuitPending and the
		// window asks.
		core.SetUI(root.Hooks(mainUI.Hooks()))
		// The saved appearance is read on the SLOW lane BEFORE Start queues the engine behind it, and the window opens once it is
		// applied: it never opens in the wrong appearance, and no file is read on the UI goroutine.
		seedAppearance(core, themes, mygo.App.WhenReady, func() { openWindow(core, mainUI, parsed.Options.StartInTray) })
		core.Start() // returns at once: the engine is created on the queue worker
	})

	// Every way out of Run releases what exists: no core (phase 1 pieces), a core (the shutdown, bounded), a toolkit error.
	return app.FinishRun(b, core, mygo.App.Run(), os.Stderr)
}

// openWindow shows the main window (or starts in the tray) once the saved appearance is applied.
func openWindow(core *app.Core, mainUI *app.MainUI, startInTray bool) {
	if !startInTray {
		mainUI.Open()
		core.ApplyStartupLinks()
		return
	}
	// --start-in-tray: the tray appears once the toolkit is ready, and it needs the main thread to be free, so the
	// decision is made off it and the window opened back on it.
	go func() {
		core.AwaitTray(3 * time.Second)
		mygo.App.WhenReady(func() {
			if app.DecideStartHidden(true, core.KeepsRunningAfterClose()) {
				fmt.Fprintln(os.Stderr, "[dringg] started in the tray (no window)")
			} else {
				mainUI.Open()
			}
			core.ApplyStartupLinks()
		})
	}()
}
