package settings_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"dringgphone/desktop/internal/app"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// fakeFilePicker is the file dialog of a test: the answer is the one the test set, delivered on the UI goroutine (never inline).
// With hold set the answer waits for release.
type fakeFilePicker struct {
	h       *harness
	path    string
	err     error
	hold    bool
	opens   int
	title   string
	filter  string
	exts    []string
	pending func()
}

func (p *fakeFilePicker) Open(title, filter string, exts []string, done func(string, error)) {
	p.opens++
	p.title, p.filter, p.exts = title, filter, exts
	answer := func() { p.h.Win.Post(func() { done(p.path, p.err) }) }
	if p.hold {
		p.pending = answer
		return
	}
	answer()
}

func (p *fakeFilePicker) release() {
	p.h.T.Helper()
	if p.pending == nil {
		p.h.T.Fatal("no dialog is waiting")
	}
	f := p.pending
	p.pending = nil
	f()
	p.h.Step() // the answer reaches the UI; the lanes do not run until the test says so
}

// withRingtone makes the app play its own ringtone (as with a real audio output) and injects the fake dialog.
func (h *harness) withRingtone(path string) *fakeFilePicker {
	h.T.Helper()
	p := &fakeFilePicker{h: h, path: path}
	h.Core.OS.CustomRingtone = true
	h.Fake.Publish()
	settings.SetPicker(h.Win.Dest(shell.DestSettings), p)
	return p
}

func (h *harness) openAudio() {
	h.T.Helper()
	h.openOn(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
}

func ringtoneTexts(lang string) (def, custom, choose, reset string) {
	if lang == "fr" {
		return "Sonnerie par défaut", "Sonnerie personnalisée : ", "Choisir un fichier…", "Utiliser la sonnerie par défaut"
	}
	return "Default ringtone", "Custom ringtone: ", "Choose a file…", "Use the default ringtone"
}

// The default state, choosing a file, the custom name, the reset; the engine does not run (the section does not need it).
func TestRingtoneChooseAndReset(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			def, custom, choose, reset := ringtoneTexts(lang)
			h := newHarness(t, opts(lang, 480))
			p := h.withRingtone("/home/me/Music/Marimba Tone.wav")
			h.openAudio()
			if !h.Has(def) {
				t.Fatalf("no %q: %s", def, h.screen())
			}
			if _, ok := h.control(reset); ok {
				t.Fatal("a reset button with no custom ringtone")
			}
			h.pressButton(choose)
			if p.opens != 1 || p.exts[0] != "wav" || p.title == "" || p.filter == "" {
				t.Fatalf("dialog: %+v", p)
			}
			h.Lanes()
			h.Settle()
			if !slices.Equal(h.Core.Imported, []string{"/home/me/Music/Marimba Tone.wav"}) {
				t.Fatalf("imported %v", h.Core.Imported)
			}
			if !h.Has(custom + "Marimba Tone.wav") {
				t.Fatalf("the custom name is not shown: %s", h.screen())
			}
			if h.Has(def) {
				t.Fatal("still the default line")
			}
			kittest.AssertAllNamed(t, h.TT)
			h.pressButton(reset)
			h.Lanes()
			h.Settle()
			if h.Core.Resets != 1 || !h.Has(def) {
				t.Fatalf("resets %d: %s", h.Core.Resets, h.screen())
			}
			if _, ok := h.control(reset); ok {
				t.Fatal("the reset button stays with the default ringtone")
			}
		})
	}
}

// The buttons are disabled while the import runs; a cancelled dialog does nothing.
func TestRingtoneBusyAndCancel(t *testing.T) {
	h := newHarness(t, opts("en", 480))
	p := h.withRingtone("")
	h.openAudio()
	h.pressButton("Choose a file…")
	h.Settle()
	if p.opens != 1 || len(h.Core.Imported) != 0 || h.Has("The ringtone was not changed") {
		t.Fatalf("a cancelled dialog did something: %d %v", p.opens, h.Core.Imported)
	}
	// a dialog still open: Choose is disabled
	p.hold, p.path = true, "/a/b.wav"
	h.pressButton("Choose a file…")
	if a, _ := h.control("Choose a file…"); !a.Disabled {
		t.Fatal("Choose is enabled while the dialog is open")
	}
	p.release()
	// the import runs on the lane: Choose is disabled until it answers
	if a, _ := h.control("Choose a file…"); !a.Disabled {
		t.Fatal("Choose is enabled while the import runs")
	}
	h.Lanes()
	h.Settle()
	if a, _ := h.control("Choose a file…"); a.Disabled {
		t.Fatal("Choose stays disabled after the import")
	}
	if len(h.Core.Imported) != 1 {
		t.Fatalf("imported %v", h.Core.Imported)
	}
}

// Each failure shows its own message and keeps the previous ringtone; the next attempt clears it.
func TestRingtoneFailures(t *testing.T) {
	cases := []struct {
		res    app.RingtoneResult
		en, fr string
	}{
		{app.RingtoneUnreadable, "The file could not be read.", "Le fichier n’a pas pu être lu."},
		{app.RingtoneTooLarge, "too large or the sound is too long", "trop volumineux ou le son est trop long"},
		{app.RingtoneUnsupported, "not in a supported audio format, or it is damaged. Accepted formats: WAV, MP3.", "format audio pris en charge, ou il est endommagé. Formats acceptés : WAV, MP3."},
		{app.RingtoneSaveFailed, "could not be saved. The previous one is kept.", "n’a pas pu être enregistrée. La précédente est conservée."},
	}
	for _, lang := range []string{"en", "fr"} {
		for _, tc := range cases {
			t.Run(lang, func(t *testing.T) {
				def, custom, choose, _ := ringtoneTexts(lang)
				h := newHarness(t, opts(lang, 360))
				p := h.withRingtone("/x/first.wav")
				h.openAudio()
				h.pressButton(choose)
				h.Lanes()
				h.Settle()
				if !h.Has(custom + "first.wav") {
					t.Fatal(h.screen())
				}
				h.Core.RingtoneAnswer = tc.res
				p.path = "/x/second.wav"
				h.pressButton(choose)
				h.Lanes()
				h.Settle()
				want := tc.en
				if lang == "fr" {
					want = tc.fr
				}
				if !strings.Contains(h.screen(), want) {
					t.Fatalf("no %q in %s", want, h.screen())
				}
				if !h.Has(custom+"first.wav") || h.Has(def) || h.Has(custom+"second.wav") {
					t.Fatalf("the previous ringtone did not stay: %s", h.screen())
				}
				kittest.AssertAllNamed(t, h.TT)
				// the next attempt clears the message
				h.Core.RingtoneAnswer = app.RingtoneOK
				h.pressButton(choose)
				h.Lanes()
				h.Settle()
				if strings.Contains(h.screen(), want) || !h.Has(custom+"second.wav") {
					t.Fatalf("the failure stayed: %s", h.screen())
				}
			})
		}
	}
}

// A failure is also cleared by a reset; a dialog that cannot open says so.
func TestRingtoneErrorClearedByResetAndDialogError(t *testing.T) {
	h := newHarness(t, opts("en", 480))
	p := h.withRingtone("/x/a.wav")
	h.Fake.SetRingtone(app.RingtoneStatus{Custom: true, Name: "old.wav"})
	h.openAudio()
	h.Core.RingtoneAnswer = app.RingtoneUnsupported
	h.pressButton("Choose a file…")
	h.Lanes()
	h.Settle()
	if !strings.Contains(h.screen(), "Accepted formats: WAV, MP3.") {
		t.Fatal(h.screen())
	}
	h.pressButton("Use the default ringtone")
	h.Lanes()
	h.Settle()
	if strings.Contains(h.screen(), "Accepted formats: WAV, MP3.") || !h.Has("Default ringtone") {
		t.Fatal(h.screen())
	}
	p.err = errors.New("no dialog")
	h.pressButton("Choose a file…")
	h.Settle()
	if !h.Has("The file dialog could not be opened.") || len(h.Core.Imported) != 1 {
		t.Fatal(h.screen())
	}
}

// A configured ringtone whose copy cannot be loaded: the warning names the file, the default plays, both buttons are there.
func TestRingtoneFallbackWarning(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			def, _, choose, reset := ringtoneTexts(lang)
			h := newHarness(t, opts(lang, 360))
			h.withRingtone("/x/n.wav")
			h.Fake.SetRingtone(app.RingtoneStatus{Name: "lost.wav", Fallback: true})
			h.openAudio()
			if !h.Has(def) || !strings.Contains(h.screen(), "lost.wav") {
				t.Fatal(h.screen())
			}
			for _, a := range []string{choose, reset} {
				if c, ok := h.control(a); !ok || c.Disabled {
					t.Fatalf("%q missing or disabled: %s", a, h.screen())
				}
			}
			kittest.AssertAllNamed(t, h.TT)
			h.pressButton(reset)
			h.Lanes()
			h.Settle()
			if strings.Contains(h.screen(), "lost.wav") || h.Core.Resets != 1 {
				t.Fatal(h.screen())
			}
		})
	}
}

// The section is there with the devices loaded too, and absent when the app has no ringtone player of its own.
func TestRingtoneSectionVisibility(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	h.Core.OS.CustomRingtone = true
	h.Fake.Publish()
	h.onAudio()
	if !h.Has("Default ringtone") || !h.Has("The ringtone uses the system default output.") {
		t.Fatal(h.screen())
	}
	h2 := newHarness(t, opts("en", 1040))
	h2.onAudio()
	if h2.Has("Default ringtone") || h2.Has("Ringtone") || h2.Has("The ringtone uses the system default output.") {
		t.Fatal("the section shows without a ringtone player: " + h2.screen())
	}
	h3 := newHarness(t, opts("en", 1040))
	h3.Core.OS.CustomRingtone = true
	h3.Fake.Publish()
	h3.openAudio()
	if !h3.Has("Default ringtone") {
		t.Fatal("the section needs the engine: " + h3.screen())
	}
}

// No file dialog while a call rings: it could cover Answer and Decline.
func TestRingtoneChooseDisabledWhileRinging(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	p := h.withRingtone("/x/a.wav")
	h.Fake.SetRingtone(app.RingtoneStatus{Custom: true, Name: "a.wav"})
	h.openAudio()
	h.office()
	acc := h.Fake.Rig.Store.State().Profiles[0].EngineID.Unwrap()
	h.Fake.Connect(19, acc, uitest.Alice, domain.DirectionOutgoing) // another call is live: the card is a banner over the pane
	h.Fake.Incoming(20, acc, uitest.Bob)
	h.Settle()
	h.openAudio() // the window shows the incoming card; go back to the pane under it
	c, ok := h.control("Choose a file…")
	if !ok || !c.Disabled {
		t.Fatalf("Choose is enabled while a call rings: %s", h.screen())
	}
	if !h.Has("A file cannot be chosen while a call is ringing.") {
		t.Fatal(h.screen())
	}
	if r, ok := h.control("Use the default ringtone"); !ok || r.Disabled {
		t.Fatal("reset must stay available")
	}
	h.TT.ClickAt(c.Bounds.X+c.Bounds.W/2, c.Bounds.Y+c.Bounds.H/2)
	h.Settle()
	if p.opens != 0 {
		t.Fatal("the dialog opened while a call rings")
	}
}

// An answer that arrives after Settings was left changes nothing: the dialog's file is not imported, an import's failure is not shown.
func TestRingtoneStaleAnswers(t *testing.T) {
	h := newHarness(t, opts("en", 480))
	p := h.withRingtone("/x/late.wav")
	h.openAudio()
	p.hold = true
	h.pressButton("Choose a file…")
	d := h.Win.Dest(shell.DestSettings)
	d.Left()
	p.release()
	h.Lanes()
	if len(h.Core.Imported) != 0 {
		t.Fatalf("a stale dialog answer was imported: %v", h.Core.Imported)
	}
	d.Entered(h.Win.Frame())
	h.Settle()
	if a, _ := h.control("Choose a file…"); a.Disabled {
		t.Fatal("Choose stays disabled after a stale answer")
	}
	// an import in flight when Settings is left: its failure is dropped, and nothing stays busy
	p.hold = false
	h.Core.RingtoneAnswer = app.RingtoneUnsupported
	h.pressButton("Choose a file…")
	h.Settle()
	d.Left()
	d.Entered(h.Win.Frame())
	h.Lanes()
	h.Settle()
	if strings.Contains(h.screen(), "Accepted formats") {
		t.Fatal("a stale failure is shown")
	}
	if a, _ := h.control("Choose a file…"); a.Disabled {
		t.Fatal("Choose stays disabled")
	}
}
