package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/platform/micaccess"
	"dringgphone/desktop/internal/platform/urlhandler"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/uitest"
)

func naturalAs(t *testing.T, s string, style tokens.TextStyle) float32 {
	t.Helper()
	var w float32
	tt := kittest.New(t, func(c *ui.Context) {
		ui.Column(c).Fill().AlignItems(ui.Start).Children(func() { w = kit.Text(c, s, style).SingleLine().Bounds().W })
	}, kittest.Options{W: 1200, H: 100})
	kittest.Settle(tt)
	return w
}

// whole: a label that the screen opted to wrap (kit Wrap) is drawn whole at 320: on one line at its natural width, or on several lines
// inside its control, never cut with an ellipsis.
func (w *win) whole(label string, style tokens.TextStyle) string {
	w.T.Helper()
	r, ok := w.TT.Find(label)
	if !ok || r.W <= 0 {
		return fmt.Sprintf("%q is not drawn", label)
	}
	oneLine := style.Size * style.LineHeight * 1.5
	if r.H > oneLine {
		return "" // wrapped on several lines
	}
	if nat := naturalAs(w.T.(*testing.T), label, style); r.W < nat-0.5 {
		return fmt.Sprintf("%q is cut: %.1f DIPs drawn on one line, %.1f needed", label, r.W, nat)
	}
	return ""
}

// The screens that opted into Wrap (the General appearance and the account form's SRTP segmented controls, the pad mode of Dial, the
// handler and microphone buttons, the audio pickers with a long device name) show their labels whole at the narrowest window, in both
// languages.
// Parity rows: UI-208.
func TestWrapAdoptionShowsLabelsWholeAt320(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			var problems []string
			add := func(s string) {
				if s != "" {
					problems = append(problems, s)
				}
			}
			// General: the appearance segmented control, the call-link handler button, the microphone notice's button is in Audio
			w := newWin(t, uitest.Options{W: 320, H: 700, Lang: lang})
			w.core.OS.HasHandler = true
			w.core.OS.Handler = urlhandler.Status{Kind: urlhandler.NotRegistered}
			w.core.OS.Microphone = micaccess.Status{State: micaccess.Denied, Reason: micaccess.ReasonAccount, SettingsURI: "ms-settings:privacy-microphone"}
			w.office()
			w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneGeneral)})
			w.Settle()
			for _, m := range present.AllAppearanceModes() {
				add(w.whole(m.Title(w.loc), tokens.SegmentedText))
			}
			// Audio: the microphone button, a picker with a very long device name
			long := "Microphone USB à condensateur de studio, édition spéciale « Conférence » 2026"
			w.Fake.Rig.Engine.SetDevices([]domain.AudioDevice{{ID: 0, Name: long, Driver: "CoreAudio", InputChannels: 1, IsDefaultInput: true},
				{ID: 2, Name: "Speakers", Driver: "CoreAudio", OutputChannels: 2, IsDefaultOutput: true}})
			w.core.Audio.Reload(w.Fake.Rig.Store, false)
			w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
			w.Settle()
			add(w.whole(w.loc.T(i18n.OpenMicrophoneSettings), tokens.ButtonText))
			// the account form's SRTP choice (inside Advanced SIP & security disclosure)
			w.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
			w.Settle()
			w.Click(w.loc.T(i18n.AddAccountEllipsis))
			w.Settle()
			adv := "Advanced SIP & security"
			if lang == "fr" {
				adv = "SIP avancé et sécurité"
			}
			w.Click(adv)
			w.Settle()
			for _, s := range []string{w.loc.T(i18n.SrtpOff), w.loc.T(i18n.SrtpOptional), w.loc.T(i18n.SrtpMandatory)} {
				add(w.whole(s, tokens.SegmentedText))
			}
			// Dial: what the pad keys do, during a call
			w2 := newWin(t, uitest.Options{W: 320, H: 700, Lang: lang})
			a := w2.office()
			w2.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
			w2.Settle()
			w2.Win.FocusDial()
			w2.Settle()
			add(w2.whole(w2.loc.T(i18n.SendTones), tokens.SegmentedText))
			add(w2.whole(w2.loc.T(i18n.DialNewCall), tokens.SegmentedText))
			for _, p := range problems {
				t.Error(p)
			}
		})
	}
}
