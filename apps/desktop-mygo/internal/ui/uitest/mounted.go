package uitest

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/ui/calls"
	"dringgphone/desktop/internal/ui/contacts"
	"dringgphone/desktop/internal/ui/dial"
	"dringgphone/desktop/internal/ui/history"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
)

// Mounted is the main window with the five destinations registered as the application's composition root does (the root package's
// mount; a root test proves the two register the same types), over a FullCore. Its destinations are deterministic: History reads the
// time zone as UTC, Contacts has no file dialog (a chooser that always cancels) and a presence of its own, Settings draws random
// account ids from a sequence.
type Mounted struct {
	Core     *FullCore
	Themes   *theme.Manager
	History  *history.Dest
	Contacts *contacts.Dest
	Settings shell.Destination
	// Pick is the file chooser of Contacts: nothing is chosen.
	Pick cancelPicker
}

// cancelPicker answers every file dialog with a cancel.
type cancelPicker struct{ svc shell.Services }

func (p cancelPicker) Open(_, _ string, done func(string, error)) {
	p.svc.Post(func() { done("", nil) })
}
func (p cancelPicker) Save(_, _, _ string, done func(string, error)) {
	p.svc.Post(func() { done("", nil) })
}

// NewMounted builds the main window with Dial, Calls, History, Contacts and Settings over a fresh FullCore, with the theme manager
// over a memory store (the choice is not persisted: the core's preference is).
func NewMounted(t testing.TB, o Options) *Harness {
	t.Helper()
	if o.Lang == "" {
		o.Lang = "en"
	}
	if o.W == 0 {
		o.W = 480
	}
	if o.H == 0 {
		o.H = 800
	}
	if o.OS == "" {
		o.OS = kit.Darwin
	}
	f := NewFake(t, o.Lang)
	core := NewFullCore(t, f)
	themes := theme.NewManager(&prefs.Memory{}, "", nil)
	h := &Harness{T: t, Fake: f}
	h.Win = shell.New(shell.Deps{Core: core, Themes: themes, OS: o.OS, Now: func() domain.Timestamp { return f.Now() }})
	m := &Mounted{Core: core, Themes: themes}
	m.Pick = cancelPicker{svc: h.Win}
	pres := &intents.ContactsPresence{}
	m.History = history.New(h.Win, history.WithUTCOffset(func(domain.Timestamp) int32 { return 0 }))
	m.Contacts = contacts.New(h.Win, contacts.WithPicker(m.Pick), contacts.WithPresence(func(*app.Env) *intents.ContactsPresence { return pres }))
	m.Settings = settings.New(h.Win, core, themes, &platform.SequentialIDs{})
	h.Calls = calls.New(h.Win)
	// the suggestions of Dial are the wrapper over the Contacts destination, as in the application
	h.Dial = dial.New(h.Win, contacts.NewSuggestions(shell.NewCoreSuggestions(h.Win), m.Contacts))
	h.Win.Register(h.Dial, h.Calls, m.History, m.Contacts, m.Settings)
	h.M = m
	h.Win.Bind(f.Window())
	h.TT = kittest.New(t, h.Win.View, kittest.Options{W: o.W, H: o.H, Dark: o.Dark, ReduceMotion: o.ReduceMotion, HighContrast: o.HighContrast, TextScale: o.TextScale, Locale: o.Lang})
	h.TT.SetTitleBar(ui.TitleBar{Height: 32, Left: 70})
	h.Step()
	return h
}
