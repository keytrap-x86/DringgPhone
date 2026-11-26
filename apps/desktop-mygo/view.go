package main

import (
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/ui/calls"
	"dringgphone/desktop/internal/ui/dial"
	"dringgphone/desktop/internal/ui/shell"
)

const appName = "Dringg Phone"

// mount builds the root of the main window over the application core: the shell (title bar, status chip, navigation, bands,
// incoming card, call bar, dialogs) with the Dial and Calls destinations registered. History, Contacts and Settings are the
// shell's placeholders until their lots register theirs (Window.Register). The window state lives as long as the application;
// every toolkit window that opens is bound to it (Window.Bind) and renders it through Window.View.
func mount(core shell.Core, themes *theme.Manager, os kit.OS) *shell.Window {
	w := shell.New(shell.Deps{Core: core, Themes: themes, OS: os, AppName: appName})
	w.Register(dial.New(w, shell.NewCoreSuggestions(w)), calls.New(w))
	return w
}
