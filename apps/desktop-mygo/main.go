// Command desktop-mygo is the native desktop DringgPhone (Go, MyGo native UI, no
// webview). This file is the placeholder composition root of the UI foundations:
// it registers the fonts, starts the theme manager, and opens one window whose
// view (view.go) is built with internal/kit. The SIP core, the screens and the
// persisted preferences are wired in later phases.
//
// An agent must never run this binary (docs/conventions.md): it opens a window.
package main

import (
	"fmt"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func main() { os.Exit(run()) }

func run() int {
	// First of all: before anything can persist, MyGo is told to keep its user data,
	// cache and logs under this build's own folders (paths.go). Without it the
	// default user-data folder would be the production folder of the native app.
	if err := configureStorage(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := tokens.RegisterFonts(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	// No persistence yet: the choice lives in memory until the preferences file of the
	// existing app is wired in. The key and the values (system, light, dark) are the
	// existing ones: <app id>.pref.appearance.
	themes := theme.NewManager(&prefs.Memory{}, devIdentity().PrefKey("appearance"), func(source string) { mygo.Theme.SetSource(mygo.ThemeSource(source)) })
	themes.Start() // before Run: the first window opens in the saved appearance
	root := &placeholder{themes: themes}

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           appName,
			Width:           480,
			Height:          360,
			MinWidth:        320,
			MinHeight:       280,
			BackgroundColor: tokens.WindowBackgroundCSS, // follows the appearance before the first paint
			Content:         ui.View(root.view),
		})
		off := themes.Subscribe(func(theme.Preference) { win.Update(func() {}) })
		win.OnClosed(off)
	})
	if err := mygo.App.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}
