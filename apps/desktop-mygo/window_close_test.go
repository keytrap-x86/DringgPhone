package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// The close of the whole window. The core consults the quit asker in CloseRequested (the screens' unsaved work), so a close that would
// quit the app asks first. These tests drive the two close hooks in the order the toolkit does, over a MODEL of internal/app's
// CloseRequested and WindowClosed (uitest/closemodel.go: the same pure decision functions, the same asker bookkeeping), not over the
// real *app.Core, whose harness is test-only in package app and needs goroutines the fake's queues cannot drain.

// closeWindow is the user closing the window: CloseRequested first; when it does not prevent the close, the window goes (the closed hook
// of the toolkit, then the unbind main.go does). It reports whether the close was prevented.
func (w *win) closeWindow() (prevented bool) {
	w.T.Helper()
	prevented = w.core.CloseRequested()
	if !prevented {
		w.core.WindowClosed()
		w.Win.Unbind()
	}
	w.Fake.Settle()
	if prevented {
		w.Step()
	}
	return prevented
}

// reopen is the tray opening the main window again: a new toolkit window (a fresh tester, so nothing of the widgets survives) bound to
// the window state that lived on.
func (w *win) reopen() {
	w.T.Helper()
	w.TT = kittest.New(w.T, w.Win.View, kittest.Options{W: w.opts.W, H: w.opts.H, Dark: w.opts.Dark, Locale: w.opts.Lang})
	w.TT.SetTitleBar(ui.TitleBar{Height: 32, Left: 70})
	w.Win.Bind(w.Fake.Window())
	w.Settle()
}

// quits is how many times the app was told to quit (the confirmation's quit, or the asker's agreement).
func (w *win) quits() int { return w.Fake.Quit.Started + w.Fake.Quit.Confirmed }

func noTray(w *win) {
	w.core.Tray.Availability = app.TrayNotOffered
}

func TestCloseWithoutTrayAsksAboutUnsavedWorkThenQuitsOnce(t *testing.T) {
	for _, k := range dirtyKinds {
		for _, lang := range []string{"en", "fr"} {
			t.Run(k.name+"-"+lang, func(t *testing.T) {
				w := newWin(t, uitest.Options{W: 1040, H: 800, Lang: lang})
				w.office()
				noTray(w)
				k.open(w)
				if !k.has(w) {
					t.Fatalf("setup: %v", w.TT.Texts())
				}
				keep, discard := k.keep(w.loc), k.discard(w.loc)
				if !w.closeWindow() {
					t.Fatal("the close went through with unsaved work")
				}
				if len(w.buttons(keep)) != 1 || len(w.buttons(discard)) != 1 {
					t.Fatalf("no question after the close: %v", w.TT.Texts())
				}
				if w.quits() != 0 {
					t.Fatalf("the app quit behind the question: %+v", w.Fake.Quit)
				}
				// Keep editing: the window stays, the form too, nothing quit
				w.Click(keep)
				w.Settle()
				if w.Win.Current() != k.dest || !k.has(w) || w.quits() != 0 {
					t.Fatalf("after Keep editing: at %v, text %v, quits %d", w.Win.Current(), k.has(w), w.quits())
				}
				// close again, Discard: the app quits, once
				if !w.closeWindow() {
					t.Fatal("the second close went through with unsaved work")
				}
				w.Click(discard)
				w.Settle()
				if w.quits() != 1 {
					t.Fatalf("Discard quit %d times: %+v", w.quits(), w.Fake.Quit)
				}
				if w.Fake.Quit.Asked != 0 {
					t.Fatalf("a live-call question was asked with no call: %+v", w.Fake.Quit)
				}
			})
		}
	}
}

// With a call live too: the live-call question comes first, then the one of the destination; after Discard the live-call question is
// asked again exactly once and nothing quits until it is answered.
func TestCloseWithoutTrayWithALiveCallAsksTheCallQuestionOnceAfterDiscard(t *testing.T) {
	for _, k := range dirtyKinds {
		t.Run(k.name, func(t *testing.T) {
			w := newWin(t, uitest.Options{W: 1040, H: 800})
			a := w.office()
			noTray(w)
			w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
			w.Settle()
			k.open(w)
			_, quitLabel := present.QuitConfirmation(w.loc, 1)
			if !w.closeWindow() {
				t.Fatal("the close went through with a live call")
			}
			if w.Fake.Quit.Asked != 1 || len(w.buttons(quitLabel)) != 1 {
				t.Fatalf("no live-call question: asked %d, %v", w.Fake.Quit.Asked, w.TT.Texts())
			}
			w.Click(quitLabel) // Quit: the destination is asked next
			w.Settle()
			if len(w.buttons(k.discard(w.loc))) != 1 || w.quits() != 0 {
				t.Fatalf("no question of the destination after Quit: quits %d: %v", w.quits(), w.TT.Texts())
			}
			w.Click(k.discard(w.loc))
			w.Settle()
			if w.Fake.Quit.Asked != 2 || len(w.buttons(quitLabel)) != 1 || w.quits() != 0 {
				t.Fatalf("after Discard the live-call question must come once more: asked %d, quits %d: %v", w.Fake.Quit.Asked, w.quits(), w.TT.Texts())
			}
			w.Click(quitLabel)
			w.Settle()
			if w.quits() != 1 || w.Fake.Quit.Asked != 2 {
				t.Fatalf("the confirmed quit: quits %d, asked %d", w.quits(), w.Fake.Quit.Asked)
			}
		})
	}
}

// Closed to the tray the window goes and nothing is asked (the call or the work is not lost); the window state lives on, so the form and
// what was typed are there when the tray opens the window again. The password is the exception: a form that outlives the visit comes
// back without it (the field says it must be typed again).
func TestCloseToTrayKeepsTheFormsAndNeverTheirPassword(t *testing.T) {
	t.Run("contact form", func(t *testing.T) {
		w := newWin(t, uitest.Options{W: 1040, H: 800})
		w.office()
		k := dirtyKinds[1]
		k.open(w)
		if w.closeWindow() {
			t.Fatal("a close to the tray was prevented")
		}
		if w.quits() != 0 || len(w.buttons(k.discard(w.loc))) != 0 {
			t.Fatalf("a close to the tray asked or quit: %+v", w.Fake.Quit)
		}
		w.reopen()
		if w.Win.Current() != k.dest || !k.has(w) {
			t.Fatalf("after the reopen: at %v, text kept %v: %v", w.Win.Current(), k.has(w), w.TT.Texts())
		}
		if len(w.buttons(k.discard(w.loc))) != 0 {
			t.Fatalf("a question after the reopen")
		}
	})
	t.Run("account form", func(t *testing.T) {
		w := newWin(t, uitest.Options{W: 1040, H: 800})
		w.office()
		w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
		w.Settle()
		w.Click(w.loc.T(i18n.AddAccountEllipsis))
		w.Type("carol")
		w.Key(0, ui.KeyTab)
		w.Type("sip.example.net")
		w.Key(0, ui.KeyTab)
		w.Type("secret-pass-word")
		if w.closeWindow() {
			t.Fatal("a close to the tray was prevented")
		}
		w.reopen()
		if w.Win.Current() != shell.DestSettings || !fieldHolds(w, "carol") || !fieldHolds(w, "sip.example.net") {
			t.Fatalf("the account form did not come back: at %v: %v", w.Win.Current(), w.TT.Texts())
		}
		for _, a := range w.TT.AccessAll() {
			if a.Value == "secret-pass-word" || a.Value == "••••••••••••••••" {
				t.Fatalf("the password came back in %q", a.Name)
			}
		}
		if !w.Has("Password cleared for your security. Type it again to save.") {
			t.Fatalf("the form does not say the password must be typed again: %v", w.TT.Texts())
		}
	})
}
