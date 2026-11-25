// Command desktop-mygo is the native desktop DringgPhone (Go, MyGo native UI, no webview). This file is the composition
// root: it parses the command line, pins the storage, builds the application core (internal/app: identity, preferences,
// engine, store, command queue, event pump, realtime client, OS integrations, start-up and shutdown ordering), opens the
// placeholder window (view.go, the screens come later) and connects the quit.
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
	"dringgphone/desktop/internal/platform/attention"
	"dringgphone/desktop/internal/platform/secrets"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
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
		return boot.Code
	}
	b := boot.Boot

	// No persistence yet in the theme: the choice lives in memory until the screens lot wires the preferences in. The key
	// and the values (system, light, dark) are the existing ones: <app id>.pref.appearance.
	themes := theme.NewManager(&prefs.Memory{}, b.Identity().PrefKey("appearance"), func(source string) { mygo.Theme.SetSource(mygo.ThemeSource(source)) })
	themes.Start() // before Run: the first window opens in the saved appearance
	root := &placeholder{themes: themes}

	var core *app.Core
	exit := func(code int) { mygo.App.Exit(code) }

	openWindow := func() {
		w := mygo.NewWindow(mygo.WindowOptions{
			Title:           appName,
			Width:           480,
			Height:          360,
			MinWidth:        320,
			MinHeight:       280,
			BackgroundColor: tokens.WindowBackgroundCSS, // follows the appearance before the first paint
			Content:         ui.View(root.view),
		})
		win.set(w)
		off := themes.Subscribe(func(theme.Preference) { w.Update(func() {}) })
		w.OnFocus(func() { core.SetMainForeground(true) })
		w.OnBlur(func() { core.SetMainForeground(false) })
		w.OnClosed(func() {
			off()
			win.set(nil)
			core.WindowClosed() // keeps running in the tray, or quits: the core decides
		})
		core.SetMainForeground(true)
	}

	// Closing the last window must not quit by itself: the core decides (close-to-tray, or the shutdown first).
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if core == nil {
			return
		}
		select {
		case <-core.Done():
			return // the shutdown has finished: let MyGo go on (App.Exit usually ends the process before this)
		default:
		}
		if e.SessionEnding {
			core.ShutdownSession(5 * time.Second) // the OS ends the session: synchronous, bounded, engine first, cannot be cancelled
			return
		}
		// An OS quit (menu, SIGINT, SIGTERM), or a second one while the shutdown runs: the engine shuts down first, then the
		// process ends with App.Exit(code), which keeps the exit code (the quit's own grace path would exit 0).
		e.PreventDefault()
		core.RequestQuit(nil)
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
		core.SetUI(app.UIHooks{
			Dispatch: func(fn func()) {
				if w := win.get(); w != nil {
					w.Update(fn)
					return
				}
				fn()
			},
			ShowMain: func() {
				if w := win.get(); w != nil {
					w.Show()
					return
				}
				mygo.App.WhenReady(openWindow) // reopened after close-to-tray (on the main thread)
			},
		})
		core.Start() // returns at once: the engine is created on the queue worker
		if !parsed.Options.StartInTray {
			openWindow()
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
					openWindow()
				}
				core.ApplyStartupLinks()
			})
		}()
	})

	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		b.Abort()
		return app.ExitFailed
	}
	if core != nil {
		return core.ExitCode()
	}
	return app.ExitOK
}
