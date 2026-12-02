package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/app"
	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/dial"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// win is the main window as main.go mounts it (the real mount), over the full fake core, drawn headlessly.
type win struct {
	*uitest.Harness
	core   *uitest.FullCore
	themes *theme.Manager
	loc    i18n.Localizer
	opts   uitest.Options
}

func newWin(t testing.TB, o uitest.Options) *win {
	t.Helper()
	return newWinThemes(t, o, theme.NewManager(&prefs.Memory{}, "", nil), nil)
}

// newWinThemes builds the window over this theme manager; setup runs on the core before the first frame.
func newWinThemes(t testing.TB, o uitest.Options, themes *theme.Manager, setup func(*uitest.FullCore)) *win {
	t.Helper()
	if o.Lang == "" {
		o.Lang = "en"
	}
	if o.W == 0 {
		o.W = 1040
	}
	if o.H == 0 {
		o.H = 800
	}
	f := uitest.NewFake(t, o.Lang)
	core := uitest.NewFullCore(t, f)
	if setup != nil {
		setup(core)
	}
	w := mount(core, themes, kit.Darwin)
	h := &uitest.Harness{T: t, Fake: f, Win: w}
	w.Bind(f.Window())
	h.TT = kittest.New(t, w.View, kittest.Options{W: o.W, H: o.H, Dark: o.Dark, Locale: o.Lang})
	h.TT.SetTitleBar(ui.TitleBar{Height: 32, Left: 70})
	h.Settle()
	return &win{Harness: h, core: core, themes: themes, loc: f.Localizer(), opts: o}
}

func (w *win) office() domain.AccountID {
	w.T.Helper()
	a, _ := w.Fake.AddAccount("Office", "alice", "sip.example.org")
	w.Fake.Register(a)
	w.Settle()
	return a
}

// buttons are the buttons with exactly this accessible name that are on screen.
func (w *win) buttons(name string) (out []ui.AccessInfo) {
	for _, a := range w.TT.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == name && a.Bounds.W > 0 && a.Bounds.H > 0 {
			out = append(out, a)
		}
	}
	return out
}

func (w *win) tabTo(name string, n int) bool {
	for i := 0; i < n; i++ {
		if w.TT.Focused(name) {
			return true
		}
		w.Key(0, ui.KeyTab)
	}
	return w.TT.Focused(name)
}

func (w *win) dialText() string { return w.Win.Dest(shell.DestDial).(*dial.Dest).Text() }

func (w *win) at(d shell.DestID) {
	w.T.Helper()
	w.Win.Go(d)
	w.Settle()
	if w.Win.Current() != d {
		w.T.Fatalf("could not go to %v: at %v", d, w.Win.Current())
	}
}

// ---- the mounting ----

// The five destinations are the real ones (no placeholder), and the harness the screenshots use registers the same types.
func TestMountRegistersEveryDestination(t *testing.T) {
	w := newWin(t, uitest.Options{})
	m := uitest.NewMounted(t, uitest.Options{})
	for id := shell.DestDial; id <= shell.DestSettings; id++ {
		got, want := fmt.Sprintf("%T", w.Win.Dest(id)), fmt.Sprintf("%T", m.Win.Dest(id))
		if got != want {
			t.Errorf("destination %d: mount registers %s, the screenshot harness %s", id, got, want)
		}
		if strings.Contains(got, "placeholder") {
			t.Errorf("destination %d is still a placeholder: %s", id, got)
		}
	}
}

// Every destination has its screen (no placeholder text), by click on the navigation and by the shortcuts, in a wide and a compact
// window.
func TestNavigationReachesEveryDestination(t *testing.T) {
	for _, width := range []int{360, 1040} {
		for _, byKey := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d-key=%v", width, byKey), func(t *testing.T) {
				w := newWin(t, uitest.Options{W: width, H: 800})
				a := w.office()
				loc := w.loc
				placeholder := uistr.T(loc, uistr.PlaceholderBody)
				go1 := func(d shell.DestID) {
					t.Helper()
					switch {
					case byKey && d == shell.DestSettings:
						w.Key(ui.Super, ui.KeyComma)
					case byKey:
						// three items: Dial and Calls share the phone item (Mod+1)
						w.Key(ui.Super, map[shell.DestID]ui.Key{shell.DestDial: ui.Key1, shell.DestCalls: ui.Key1, shell.DestHistory: ui.Key2, shell.DestContacts: ui.Key3}[d])
					case d == shell.DestSettings:
						w.Click(loc.Tr(i18n.SettingsTooltip, i18n.A("shortcut", w.Win.Caps(w.Win.ModName(), ","))))
					default:
						w.Click([]string{w.PhoneItem(), w.PhoneItem(), loc.T(i18n.TabHistory), loc.T(i18n.TabContacts)}[d])
					}
					w.Settle()
					if w.Win.Current() != d {
						t.Fatalf("to %v: at %v", d, w.Win.Current())
					}
					if w.Has(placeholder) {
						t.Errorf("%v shows the placeholder", d)
					}
				}
				for _, d := range []shell.DestID{shell.DestHistory, shell.DestContacts, shell.DestSettings, shell.DestDial, shell.DestContacts, shell.DestHistory} {
					go1(d)
				}
				// the phone item shows the calls once there is one
				w.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
				w.Settle()
				go1(shell.DestCalls)
				// each screen is its own: a field only it has
				go1(shell.DestContacts)
				if !w.Has(loc.T(i18n.ContactsSearch)) {
					t.Error("Contacts has no search field")
				}
				go1(shell.DestSettings)
				if !w.Has(loc.T(i18n.Appearance)) {
					t.Error("Settings shows no Appearance")
				}
			})
		}
	}
}

// The recent calls of the Dial list pane still come through the wrapper that adds the availability of the contacts.
func TestDialRecentsSurviveTheContactsWrapper(t *testing.T) {
	w := newWinThemes(t, uitest.Options{W: 1040, H: 800}, theme.NewManager(&prefs.Memory{}, "", nil), func(c *uitest.FullCore) {
		c.Fake.Rig.Engine.SetHistory([]domain.HistoryEntry{{ID: 1, Direction: domain.DirectionOutgoing, Answered: true, StartedAt: domain.Some(domain.Timestamp(c.Fake.Now().Millis() - 3600*1000)),
			RemoteURI: "sip:710@sip.example.org", RemoteDisplay: "Carl Dupont"}})
	})
	w.office()
	w.at(shell.DestHistory)
	w.at(shell.DestDial)
	if !w.Has(uistr.T(w.loc, uistr.RecentsTitle)) || w.Has(uistr.T(w.loc, uistr.RecentsEmpty)) {
		t.Fatalf("no recents on Dial: %v", w.TT.Texts())
	}
	if len(w.buttons(uistr.T(w.loc, uistr.RecentsCall, i18n.A("name", "Carl Dupont")))) != 1 {
		t.Fatalf("the recent call of Carl Dupont is not on Dial: %v", w.TT.Texts())
	}
}

// ---- the saved appearance ----

// The saved appearance (the core's preference) is what the window starts in, whatever the system says; System follows the system.
// The same seedAppearance main.go runs; the Settings control shows the chosen mode.
func TestSavedAppearanceDecidesTheFirstFrame(t *testing.T) {
	cases := []struct {
		saved      present.AppearanceMode
		systemDark bool
		wantDark   bool
		wantOption string
	}{
		{present.AppearanceModeDark, false, true, "dark"},
		{present.AppearanceModeLight, true, false, "light"},
		{present.AppearanceModeSystem, true, true, "system"},
		{present.AppearanceModeSystem, false, false, "system"},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%s-system-dark=%v", c.saved.ID(), c.systemDark), func(t *testing.T) {
			themes := theme.NewManager(&prefs.Memory{}, "", nil)
			var core *uitest.FullCore
			opened := 0
			w := newWinThemes(t, uitest.Options{W: 1040, H: 800, Dark: c.systemDark}, themes, func(fc *uitest.FullCore) { core = fc; fc.Prefs.SetAppearance(c.saved) })
			// before the seed: the theme manager is the system's
			if themes.Preference() != theme.System {
				t.Fatalf("before the seed: %q", themes.Preference())
			}
			seedAppearance(core, themes, w.Fake.Window().Update, func() { opened++ })
			if opened != 0 {
				t.Fatal("the window opened before the preference was read (it is read on the slow lane)")
			}
			w.Fake.Settle()
			w.Step()
			if opened != 1 {
				t.Fatalf("the window opened %d times", opened)
			}
			if got := themes.Preference(); got != theme.Parse(c.wantOption) {
				t.Fatalf("theme preference %q, want %q", got, c.wantOption)
			}
			want := tokens.Light.Surface
			if c.wantDark {
				want = tokens.Dark.Surface
			}
			if got := kittest.Pixel(w.TT, 1030, 790); got != want {
				t.Errorf("surface %+v, want %+v (dark=%v)", got, want, c.wantDark)
			}
			w.Key(ui.Super, ui.KeyComma)
			w.Settle()
			for _, m := range present.AllAppearanceModes() {
				a, ok := w.TT.Access(m.Title(w.loc))
				if !ok {
					t.Fatalf("no %q option in Settings", m.Title(w.loc))
				}
				if on := a.Checked || a.Selected; on != (m.ID() == c.wantOption) {
					t.Errorf("option %q: chosen=%v, saved appearance %q", m.Title(w.loc), on, c.wantOption)
				}
			}
		})
	}
}

// A core that takes no job (its queue is closed) or never answers still lets the window open, in the system's appearance.
func TestSeedAppearanceNeverKeepsTheWindowClosed(t *testing.T) {
	themes := theme.NewManager(&prefs.Memory{}, "", nil)
	n := 0
	seedAppearance(refusing{}, themes, func(fn func()) { fn() }, func() { n++ })
	if n != 1 || themes.Preference() != theme.System {
		t.Fatalf("closed queue: opened %d times, theme %q", n, themes.Preference())
	}
}

// A lane that takes the job and never runs it does not keep the window closed either: after appearanceWait it opens, once, and a
// preference that arrives late still applies.
func TestSeedAppearanceTimesOut(t *testing.T) {
	old := appearanceWait
	appearanceWait = 20 * time.Millisecond
	defer func() { appearanceWait = old }()
	themes := theme.NewManager(&prefs.Memory{}, "", nil)
	opened := make(chan struct{}, 4)
	var late func(*app.Env)
	seedAppearance(stuck{&late}, themes, func(fn func()) { fn() }, func() { opened <- struct{}{} })
	select {
	case <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("the window never opened")
	}
	prefsOnly := &app.Env{Prefs: present.NewAppPreferences(platform.NewInMemoryPreferences(), platform.NewAppIdentity(domain.None[string]()))}
	prefsOnly.Prefs.SetAppearance(present.AppearanceModeDark)
	late(prefsOnly)
	if themes.Preference() != theme.Dark {
		t.Fatalf("the late preference was not applied: %q", themes.Preference())
	}
	select {
	case <-opened:
		t.Fatal("the window opened twice")
	case <-time.After(50 * time.Millisecond):
	}
}

type stuck struct{ job *func(*app.Env) }

func (s stuck) Submit(f func(*app.Env)) bool { *s.job = f; return true }

type refusing struct{}

func (refusing) Submit(func(*app.Env)) bool { return false }

// ---- unsaved work ----

// dirtyKind opens a destination with unsaved work in it.
type dirtyKind struct {
	name string
	dest shell.DestID
	// open puts the destination in the state of unsaved work; typed says what is typed there (to find it again).
	open  func(w *win)
	typed string
	// has reports whether the typed text is still in a field.
	has func(w *win) bool
	// keep and discard are the names of the buttons of the question.
	keep, discard func(loc i18n.Localizer) string
}

func fieldHolds(w *win, text string) bool {
	for _, a := range w.TT.AccessAll() {
		if a.Role == ui.RoleTextField && a.Value == text {
			return true
		}
	}
	return false
}

var dirtyKinds = []dirtyKind{
	{name: "settings", dest: shell.DestSettings, typed: "alice",
		open: func(w *win) {
			w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
			w.Settle()
			w.Click(w.loc.T(i18n.AddAccountEllipsis))
			w.Type("alice")
		},
		has: func(w *win) bool { return fieldHolds(w, "alice") },
		keep: func(l i18n.Localizer) string {
			return map[bool]string{true: "Keep editing", false: "Continuer la saisie"}[l.T(i18n.Cancel) == "Cancel"]
		},
		discard: func(l i18n.Localizer) string {
			return map[bool]string{true: "Discard", false: "Abandonner"}[l.T(i18n.Cancel) == "Cancel"]
		},
	},
	{name: "contacts", dest: shell.DestContacts, typed: "Zed Zorro",
		open: func(w *win) {
			w.at(shell.DestContacts)
			w.Click(w.loc.T(i18n.ContactAdd))
			w.Type("Zed Zorro")
		},
		has: func(w *win) bool { return fieldHolds(w, "Zed Zorro") },
		keep: func(l i18n.Localizer) string {
			return map[bool]string{true: "Keep editing", false: "Continuer la modification"}[l.T(i18n.Cancel) == "Cancel"]
		},
		discard: func(l i18n.Localizer) string {
			return map[bool]string{true: "Discard changes", false: "Abandonner les modifications"}[l.T(i18n.Cancel) == "Cancel"]
		},
	},
}

// A way out of the destination: it starts the move, and reports what shows when the move happened.
type exit struct {
	name string
	go_  func(w *win)
	// moved reports the move happened (the window is elsewhere or the quit started).
	moved func(w *win, from shell.DestID) bool
	// dest is where the way out leads; quit is the way out that starts the quit instead.
	dest shell.DestID
	quit bool
}

func toDest(d shell.DestID) func(w *win, from shell.DestID) bool {
	return func(w *win, _ shell.DestID) bool { return w.Win.Current() == d }
}

func exits(from shell.DestID) []exit {
	out := []exit{
		{name: "nav click", go_: func(w *win) { w.Click(w.loc.T(i18n.TabHistory)) }, moved: toDest(shell.DestHistory), dest: shell.DestHistory},
		{name: "Mod+1", go_: func(w *win) { w.Key(ui.Super, ui.Key1) }, moved: toDest(shell.DestDial), dest: shell.DestDial},
		{name: "Mod+L", go_: func(w *win) { w.Key(ui.Super, ui.KeyL) }, moved: toDest(shell.DestDial), dest: shell.DestDial},
		{name: "link prefill", go_: func(w *win) { w.Win.Hooks(app.UIHooks{}).PrefillDial("+33123456789"); w.Settle() }, moved: toDest(shell.DestDial), dest: shell.DestDial},
		{name: "quit", go_: func(w *win) { w.Key(ui.Super, ui.KeyQ) }, moved: func(w *win, _ shell.DestID) bool { return w.Fake.Quit.Asked > 0 }, quit: true},
	}
	if from == shell.DestContacts {
		out = append(out, exit{name: "Mod+,", go_: func(w *win) { w.Key(ui.Super, ui.KeyComma) }, moved: toDest(shell.DestSettings), dest: shell.DestSettings})
	} else {
		out = append(out, exit{name: "Mod+3", go_: func(w *win) { w.Key(ui.Super, ui.Key3) }, moved: toDest(shell.DestContacts), dest: shell.DestContacts})
	}
	if from == shell.DestSettings {
		out = append(out, exit{name: "Mod+2", go_: func(w *win) { w.Key(ui.Super, ui.Key2) }, moved: toDest(shell.DestHistory), dest: shell.DestHistory})
	}
	return out
}

// A form with unsaved changes (the account form of Settings, the contact form of Contacts) blocks every way out of its destination
// until the question is answered: Keep editing stays (and the text is still there), Discard goes on, once.
func TestUnsavedFormBlocksEveryWayOut(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, width := range []int{1040, 360} {
			for _, k := range dirtyKinds {
				for _, ex := range exits(k.dest) {
					t.Run(fmt.Sprintf("%s-%s-%d-%s", k.name, lang, width, ex.name), func(t *testing.T) {
						w := newWin(t, uitest.Options{Lang: lang, W: width, H: 800})
						w.office()
						k.open(w)
						if !k.has(w) || w.Win.Current() != k.dest {
							t.Fatalf("setup: at %v, typed text %v", w.Win.Current(), k.has(w))
						}
						keep, discard := k.keep(w.loc), k.discard(w.loc)
						ex.go_(w)
						w.Settle()
						if w.Win.Current() != k.dest || ex.quit && ex.moved(w, k.dest) {
							t.Fatalf("%s left without asking: at %v, quit %+v", ex.name, w.Win.Current(), w.Fake.Quit)
						}
						if len(w.buttons(keep)) != 1 || len(w.buttons(discard)) != 1 {
							t.Fatalf("%s: no question (%q / %q): %v", ex.name, keep, discard, w.TT.Texts())
						}
						// a second way out while the question is open moves nothing either
						w.Key(ui.Super, ui.Key1)
						w.Settle()
						if w.Win.Current() != k.dest {
							t.Fatalf("a key moved the window while the question was open: %v", w.Win.Current())
						}
						// Keep editing: stays, the text is kept, the question is gone
						w.Click(keep)
						w.Settle()
						if w.Win.Current() != k.dest || len(w.buttons(discard)) != 0 || !k.has(w) {
							t.Fatalf("after Keep editing: at %v, question %d, text %v: %v", w.Win.Current(), len(w.buttons(discard)), k.has(w), w.TT.Texts())
						}
						if ex.quit && w.Fake.Quit.Asked != 0 {
							t.Fatalf("the quit started behind the question: %+v", w.Fake.Quit)
						}
						// the same way out again, then Discard: goes on, once
						ex.go_(w)
						w.Settle()
						w.Click(discard)
						w.Settle()
						if !ex.moved(w, k.dest) {
							t.Fatalf("after Discard: at %v, quit %+v: %v", w.Win.Current(), w.Fake.Quit, w.TT.Texts())
						}
						if ex.quit && w.Fake.Quit.Asked != 1 {
							t.Fatalf("Discard started the quit %d times", w.Fake.Quit.Asked)
						}
						if ex.name == "link prefill" && w.dialText() != "+33123456789" {
							t.Fatalf("the link was not prefilled after Discard: %q", w.dialText())
						}
					})
				}
			}
		}
	}
}

// A link that was refused prefills nothing, and neither does the move later if the user keeps editing.
func TestRefusedLinkPrefillsNothing(t *testing.T) {
	for _, k := range dirtyKinds {
		t.Run(k.name, func(t *testing.T) {
			w := newWin(t, uitest.Options{W: 1040, H: 800})
			w.office()
			k.open(w)
			w.Win.Hooks(app.UIHooks{}).PrefillDial("+33123456789")
			w.Settle()
			w.Click(k.keep(w.loc))
			w.Settle()
			if w.dialText() != "" || w.Win.Current() != k.dest {
				t.Fatalf("a refused link prefilled %q or moved to %v", w.dialText(), w.Win.Current())
			}
		})
	}
}

// Keep editing drops the move: a later Cancel and Discard of the same form must not walk to the old target (Contacts: the
// question is the form's own, and the form's Cancel opens it too).
func TestKeepEditingForgetsTheMove(t *testing.T) {
	w := newWin(t, uitest.Options{W: 1040, H: 800})
	w.office()
	k := dirtyKinds[1]
	k.open(w)
	w.Click(w.loc.T(i18n.TabHistory))
	w.Settle()
	w.Click(k.keep(w.loc))
	w.Settle()
	w.Click(w.loc.T(i18n.Cancel)) // the form's own Cancel: the same question
	w.Settle()
	w.Click(k.discard(w.loc))
	w.Settle()
	if w.Win.Current() != shell.DestContacts {
		t.Fatalf("the discard of the form's Cancel walked to %v", w.Win.Current())
	}
	if fieldHolds(w, "Zed Zorro") {
		t.Fatal("the form was not closed by the discard")
	}
}

// Escape on the question (the dialog's own close, which kit reports without the destination's code seeing it) keeps the form and
// forgets the move as well.
func TestContactsEscapeForgetsTheMove(t *testing.T) {
	w := newWin(t, uitest.Options{W: 1040, H: 800})
	w.office()
	k := dirtyKinds[1]
	k.open(w)
	w.Click(w.loc.T(i18n.TabHistory))
	w.Settle()
	if len(w.buttons(k.discard(w.loc))) != 1 {
		t.Fatalf("no question: %v", w.TT.Texts())
	}
	w.Key(0, ui.KeyEscape)
	w.Settle()
	if w.Win.Current() != shell.DestContacts || !k.has(w) || len(w.buttons(k.discard(w.loc))) != 0 {
		t.Fatalf("Escape: at %v, text %v, question %d", w.Win.Current(), k.has(w), len(w.buttons(k.discard(w.loc))))
	}
	w.Click(w.loc.T(i18n.Cancel)) // the form's own Cancel asks the same question
	w.Settle()
	w.Click(k.discard(w.loc))
	w.Settle()
	if w.Win.Current() != shell.DestContacts || fieldHolds(w, "Zed Zorro") {
		t.Fatalf("after Cancel and Discard: at %v, text %v", w.Win.Current(), fieldHolds(w, "Zed Zorro"))
	}
}

// Settings: Escape on the question keeps the form and forgets the move too.
func TestSettingsEscapeForgetsTheMove(t *testing.T) {
	w := newWin(t, uitest.Options{W: 1040, H: 800})
	w.office()
	k := dirtyKinds[0]
	k.open(w)
	w.Click(w.loc.T(i18n.TabHistory))
	w.Settle()
	w.Key(0, ui.KeyEscape)
	w.Settle()
	if w.Win.Current() != shell.DestSettings || !k.has(w) {
		t.Fatalf("Escape: at %v, text %v", w.Win.Current(), k.has(w))
	}
	w.Click(w.loc.T(i18n.Cancel)) // the form's own Cancel asks (guard) again
	w.Settle()
	w.Click(k.discard(w.loc))
	w.Settle()
	if w.Win.Current() != shell.DestSettings {
		t.Fatalf("the discard of the form's Cancel walked to %v", w.Win.Current())
	}
}

// A dirty form behind another pane of Settings (a form survives a pane switch) still asks, in every layout: the question is built
// wherever the pane is shown.
func TestSettingsQuestionIsAskedFromAnotherPane(t *testing.T) {
	for _, width := range []int{360, 1040} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			w := newWin(t, uitest.Options{W: width, H: 800})
			w.office()
			k := dirtyKinds[0]
			k.open(w)
			// to General, then (compact) back to the list of panes
			w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneGeneral)})
			w.Settle()
			if width < 400 {
				w.Click("Back to settings") // the stack shows the list of panes alone: the pane (and its dialogs) is not built
				if w.Has("General") && !w.Has(w.loc.T(i18n.Appearance)) {
					// the list of panes
				} else {
					t.Fatalf("not on the list of panes: %v", w.TT.Texts())
				}
			}
			w.Click(w.loc.T(i18n.TabHistory))
			w.Settle()
			if w.Win.Current() != shell.DestSettings {
				t.Fatalf("left a dirty form: %v", w.Win.Current())
			}
			if len(w.buttons("Discard")) != 1 {
				t.Fatalf("stranded: the move was refused and no question is shown: %v", w.TT.Texts())
			}
			w.Click("Discard")
			w.Settle()
			if w.Win.Current() != shell.DestHistory {
				t.Fatalf("Discard: %v", w.Win.Current())
			}
		})
	}
}

// A form that is not dirty, or no form, lets every way out through at once.
func TestCleanDestinationsLetGo(t *testing.T) {
	w := newWin(t, uitest.Options{W: 1040, H: 800})
	w.office()
	w.at(shell.DestContacts)
	w.Click(w.loc.T(i18n.ContactAdd)) // an empty form is not unsaved work
	w.Settle()
	w.Key(ui.Super, ui.Key2)
	w.Settle()
	if w.Win.Current() != shell.DestHistory {
		t.Fatalf("an empty contact form kept the user: %v", w.Win.Current())
	}
	w.Key(ui.Super, ui.KeyComma)
	w.Settle()
	w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
	w.Settle()
	w.Click(w.loc.T(i18n.AddAccountEllipsis))
	w.Key(ui.Super, ui.Key1)
	w.Settle()
	if w.Win.Current() != shell.DestDial {
		t.Fatalf("an empty account form kept the user: %v", w.Win.Current())
	}
}

// ---- search and new ----

// Mod+F and Mod+N act once: one focus of the search field, one form (the shell does not bind them a second time).
func TestSearchAndNewShortcutsActOnce(t *testing.T) {
	w := newWin(t, uitest.Options{W: 1040, H: 800})
	w.office()
	w.Fake.SetContacts(ccontacts.ContactDraft{Name: "Alice Martin", Address: "602"})
	w.at(shell.DestContacts)
	w.Key(ui.Super, ui.KeyF)
	w.Settle()
	if !w.TT.Focused(w.loc.T(i18n.ContactsSearch)) {
		t.Fatalf("Mod+F did not focus the search of Contacts")
	}
	w.Key(ui.Super, ui.KeyN)
	w.Settle()
	if !w.Has(w.loc.T(i18n.ContactName)) {
		t.Fatalf("Mod+N did not open the form: %v", w.TT.Texts())
	}
	w.history(histRows(w)...)
	w.at(shell.DestContacts) // History reads the list again on entering
	w.at(shell.DestHistory)
	w.Key(ui.Super, ui.KeyF)
	w.Settle()
	if !w.TT.Focused(w.hist()) {
		t.Fatalf("Mod+F did not focus the search of History")
	}
	// the shell asks the interface only for what the destination does not bind itself: no key is bound twice
	for _, id := range []shell.DestID{shell.DestHistory, shell.DestContacts} {
		seen := map[string]int{}
		for _, s := range w.Win.Dest(id).Shortcuts(kit.Darwin, w.loc) {
			seen[fmt.Sprint(s.Mods, s.Key)]++
		}
		for k, n := range seen {
			if n != 1 {
				t.Errorf("destination %d binds %s %d times", id, k, n)
			}
		}
	}
}

func (w *win) hist() string { return "Search history" }

// The optional interfaces are found by type assertion, so a wrong signature would silently leave them out.
func TestDestinationsImplementTheOptionalInterfaces(t *testing.T) {
	w := newWin(t, uitest.Options{})
	for _, id := range []shell.DestID{shell.DestHistory, shell.DestContacts} {
		if _, ok := w.Win.Dest(id).(shell.SearchFocuser); !ok {
			t.Errorf("destination %d is not a SearchFocuser", id)
		}
	}
	if _, ok := w.Win.Dest(shell.DestContacts).(shell.Newer); !ok {
		t.Error("Contacts is not a Newer")
	}
	for _, id := range []shell.DestID{shell.DestContacts, shell.DestSettings} {
		if _, ok := w.Win.Dest(id).(shell.Leaver); !ok {
			t.Errorf("destination %d is not a Leaver", id)
		}
	}
}
