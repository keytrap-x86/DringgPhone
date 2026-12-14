package main

import (
	"sync"
	"time"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/ui/calls"
	"dringgphone/desktop/internal/ui/contacts"
	"dringgphone/desktop/internal/ui/dial"
	"dringgphone/desktop/internal/ui/history"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
)

const appName = kit.DefaultAppName

// appCore is what the window runs on: the shell's narrow interface and Settings' (the account, audio and preference intents). The
// real core, *app.Core, satisfies both as it is; asking for the type here, instead of asserting it where it is used, is what makes a
// core that does not fail to compile rather than leave a destination without its core.
type appCore interface {
	shell.Core
	settings.Core
}

var _ appCore = (*app.Core)(nil)

// mount builds the root of the main window over the application core: the shell (title bar, status chip, navigation, bands,
// incoming card, call bar, dialogs) with its five destinations: Dial (its suggestions and recent calls through Contacts, which adds the
// availability), Calls, History, Contacts and Settings. The window state lives as long as the application; every toolkit window that
// opens is bound to it (Window.Bind) and renders it through Window.View.
func mount(core appCore, themes *theme.Manager, os kit.OS) *shell.Window {
	return mountWith(core, themes, os, nil, "")
}

// mountWith is mount with the application's update flow (nil: Settings shows no Updates section)
// and the subtle version shown in the title bar.
func mountWith(core appCore, themes *theme.Manager, os kit.OS, updates settings.Updates, version string) *shell.Window {
	w := shell.New(shell.Deps{Core: core, Themes: themes, OS: os, AppName: appName, AppVersion: version})
	hist := history.New(w)
	cont := contacts.New(w)
	w.Register(dial.New(w, contacts.NewSuggestions(shell.NewCoreSuggestions(w), cont)), calls.New(w), hist, cont, settings.NewWithUpdates(w, core, themes, nil, updates))
	return w
}

// appearanceWait is how long the first window waits for the saved appearance before it opens in the system's: a lane that is busy
// or stuck must never keep the window from opening. The appearance then applies when it arrives.
var appearanceWait = 3 * time.Second

// seedAppearance applies the saved appearance (the core's preference: Settings writes it there) to the theme manager, which
// persists nothing of its own. The preference is read on the core's SLOW lane, where the preferences live and a file read is allowed
// (never on the UI goroutine), then post runs the application on the UI goroutine. done runs once, after it, so that the window
// opens in the saved appearance; it runs anyway when the core takes no job (the queue is closed) or when appearanceWait is over.
func seedAppearance(core interface{ Submit(func(*app.Env)) bool }, themes *theme.Manager, post func(func()), done func()) {
	var once sync.Once
	finish := func() { once.Do(done) }
	timer := time.AfterFunc(appearanceWait, func() { post(finish) })
	var mode present.AppearanceMode
	known := false
	ok := core.Submit(func(e *app.Env) {
		if e.Prefs != nil {
			mode, known = e.Prefs.Appearance(), true
		}
		post(func() {
			timer.Stop()
			if known {
				_ = themes.Set(theme.Parse(mode.ID())) // memory store: nothing to fail
			}
			finish()
		})
	})
	if !ok {
		timer.Stop()
		finish()
	}
}
