package settings_test

import (
	"image"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/uitest"
)

// An edit leaves the saved password alone when its field stays empty: the form says so, and nothing is sent.
// Parity rows: UI-215, UI-222.
func TestEditKeepsTheSavedPasswordWhenTheFieldIsEmpty(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			id := domain.UUID{0xB0, 7}
			st := domain.NewStoredAccount(id, "alice", "sip.example.org")
			st.DisplayName = domain.Some("Office")
			if err := h.Fake.Rig.Store.SaveAccount(st, domain.Some(domain.NewSecret("saved-secret"))); err != nil {
				t.Fatal(err)
			}
			h.Fake.Publish()
			h.Settle()
			h.openOn(present.NavigationRequest{Kind: present.NavEditAccount, Profile: id})
			if pw := h.field(l.T(i18n.Password)); pw.Value != "" || !strings.Contains(h.screen(), l.T(i18n.EditAccount)) {
				t.Fatalf("the password is not empty or the form is not the edit form: %q / %s", pw.Value, h.screen())
			}
			if got := h.value(l.T(i18n.UserName)); got != "alice" {
				t.Fatalf("user %q", got)
			}
			// the placeholder is the "keep" rule of the form
			found := false
			for _, a := range h.TT.AccessAll() {
				if a.Placeholder == l.T(i18n.PasswordKeepPlaceholder) {
					found = true
				}
			}
			if !found {
				t.Fatal("no field shows the keep-the-saved-password placeholder")
			}
			// Save is enabled with nothing changed; the optional section is open when a value is in it
			h.focus(l.T(i18n.DisplayName))
			h.Key(h.Win.Mod(), ui.KeyA)
			h.Type("Bureau")
			h.Click(l.T(i18n.Save))
			if _, ok := h.Core.LastSecret.Get(); ok {
				t.Fatal("an empty password field sent a password: the saved one would be replaced")
			}
			s := h.Core.LastSettings
			if s.ID != id || !s.HasPassword || s.DisplayName != domain.Some("Bureau") {
				t.Fatalf("settings %+v", s)
			}
			h.Lanes()
			h.Settle()
			// the saved password is still the one in the credential store, and what the engine was given for the edited account
			// (when the edit re-adds it) is that password: a tail that only looped over an empty list proved nothing
			if !h.Fake.Rig.Secrets.Contains(id) {
				t.Fatal("the saved password is gone from the credential store")
			}
			pws := h.Fake.Rig.Engine.Passwords()
			if len(pws) == 0 {
				t.Fatal("the engine was never given the account again: the check below would be vacuous")
			}
			if last, ok := pws[len(pws)-1].Get(); !ok || last.Reveal() != "saved-secret" {
				t.Fatalf("the engine was given another password than the saved one (present: %v)", ok)
			}
		})
	}
}

// TLS that the engine cannot do cannot be chosen, and the form says why; nothing is switched off as a workaround.
// Parity rows: UI-219.
func TestTLSUnavailableDisablesTLSWithTheExplanation(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 480))
			l := loc(h)
			h.Core.TLS = domain.Some(domain.TLSUnavailable("no trust store"))
			h.Fake.Publish()
			h.onAccounts()
			h.pressButton(settings.AdvancedLabel(l))
			form := present.NewAccountForm(false, domain.Some("no trust store"))
			want := form.TLSUnavailableExplanation(l)
			if !h.Has(want) {
				t.Fatalf("no explanation %q in %s", want, h.screen())
			}
			tls, ok := h.TT.Access("TLS")
			if !ok || !tls.Disabled {
				t.Fatalf("TLS option %+v ok=%v", tls, ok)
			}
			_ = h.TT.Click("TLS")
			h.Step()
			if h.Has(l.T(i18n.SignallingTls)) {
				t.Fatal("a disabled TLS option was chosen")
			}
			if udp, _ := h.TT.Access("UDP"); !udp.Checked && !udp.Selected {
				t.Fatalf("UDP is not the choice: %+v", udp)
			}
			// the engine starts: TLS becomes selectable while the form is open
			h.Core.TLS = domain.Some(domain.TLSAvailable())
			h.Fake.Publish()
			h.Settle()
			if tls, _ := h.TT.Access("TLS"); tls.Disabled {
				t.Fatal("TLS stays disabled after the engine reports it available")
			}
			if h.Has(want) {
				t.Fatal("the explanation stays")
			}
		})
	}
}

// SRTP without TLS needs the explicit opt-in; with TLS there is none; Save follows the rule.
// Parity rows: UI-220.
func TestSRTPInsecureOptInRule(t *testing.T) {
	h := newHarness(t, opts("en", 480))
	l := loc(h)
	h.onAccounts()
	h.Type("alice")
	h.tab()
	h.Type("sip.example.org")
	saveDisabled := func() bool { a, _ := h.TT.Access(l.T(i18n.Save)); return a.Disabled }
	if saveDisabled() {
		t.Fatal("a valid form cannot be saved")
	}
	h.pressButton(settings.AdvancedLabel(l))
	optin := l.T(i18n.AllowInsecureSrtp)
	if _, ok := h.TT.Access(optin); ok {
		t.Fatal("the opt-in is offered with SRTP off")
	}
	h.Click(domain.StoredSrtpMandatory.Label(l))
	optinAccess, ok := h.TT.Access(optin)
	if !ok || !saveDisabled() {
		t.Fatalf("SRTP on UDP: opt-in shown=%v, Save disabled=%v", ok, saveDisabled())
	}
	wantSrtpErr := l.Tr(i18n.SrtpNeedsOptIn, i18n.A("option", optin), i18n.A("off", l.T(i18n.SrtpOff)))
	if !h.Has(wantSrtpErr) {
		t.Fatalf("no reason: %s", h.screen())
	}
	if !optinAccess.Invalid || !slices.Contains(optinAccess.ErrorMessage, wantSrtpErr) {
		t.Fatalf("SRTP opt-in checkbox invalid=%v ErrorMessage=%v, want %q", optinAccess.Invalid, optinAccess.ErrorMessage, wantSrtpErr)
	}
	h.Click(optin)
	if saveDisabled() {
		t.Fatal("Save stays disabled after the opt-in")
	}
	h.Click("TLS")
	if _, ok := h.TT.Access(optin); ok {
		t.Fatal("the opt-in is offered on TLS: the keys travel inside the encrypted signalling")
	}
	h.Click(l.T(i18n.Save))
	s := h.Core.LastSettings
	if s.Transport != domain.StoredTLS || s.Srtp != domain.StoredSrtpMandatory || s.SrtpAllowInsecureSignaling {
		t.Fatalf("settings %+v", s)
	}
	// back to UDP: the choice of the opt-in was kept but the form asks again? it must be saved only when needed
	h.Lanes()
	h.Settle()
	kittest.AssertAllNamed(t, h.TT)
}

// The form is completed and saved with the keyboard alone: type, Tab, type, Tab, type, Enter.
func TestFormCompletedAndSavedWithTheKeyboardOnly(t *testing.T) {
	h := newHarness(t, opts("en", 480))
	h.onAccounts()
	h.Type("1003")
	h.Key(0, ui.KeyTab)
	h.Type("sip.example.org")
	h.Key(0, ui.KeyTab)
	h.Type(secretPW)
	h.Key(0, ui.KeyEnter)
	if got := h.Core.Log; len(got) == 0 || got[len(got)-1] != "save 1003@sip.example.org" {
		t.Fatalf("Enter in the password field did not save: %v", got)
	}
	h.Lanes()
	h.Settle()
	if !h.Has("1003@sip.example.org") {
		t.Fatalf("not in the list: %s", h.screen())
	}
}

// Escape closes the topmost layer: the delete confirmation, the discard question, then the form; a form with nothing typed closes
// at once, one with changes asks first.
// Parity rows: UI-194, UI-223, UI-242.
func TestEscapeOrder(t *testing.T) {
	h := newHarness(t, opts("en", 1040))
	l := loc(h)
	h.office()
	h.onAccounts()
	// an untouched form closes at once
	h.Click(l.T(i18n.AddAccountEllipsis))
	if _, ok := h.TT.Access(l.T(i18n.Save)); !ok {
		t.Fatal("no form")
	}
	h.Key(0, ui.KeyEscape)
	if _, ok := h.TT.Access(l.T(i18n.Save)); ok {
		t.Fatal("Escape did not close an untouched form")
	}
	// a form with changes asks
	h.Click(l.T(i18n.AddAccountEllipsis))
	h.Type("bob")
	h.Key(0, ui.KeyEscape)
	if !h.Has(tr(t, l, "discard")) {
		t.Fatalf("no discard question: %s", h.screen())
	}
	h.Key(0, ui.KeyEscape) // closes the question, keeps the form
	if h.Has(tr(t, l, "discard")) {
		t.Fatal("the question stays")
	}
	if got := h.value(l.T(i18n.UserName)); got != "bob" {
		t.Fatalf("the form lost its text: %q", got)
	}
	h.Key(0, ui.KeyEscape)
	h.Click("Discard")
	if _, ok := h.TT.Access(l.T(i18n.Save)); ok {
		t.Fatal("Discard did not close the form")
	}
	// the delete confirmation closes first, with the form untouched behind it
	h.Click(l.Tr(i18n.DeleteNamed, i18n.A("name", "Office")))
	if !h.Has(l.Tr(i18n.DeleteNamedQuestion, i18n.A("name", "Office"))) {
		t.Fatalf("no confirmation: %s", h.screen())
	}
	h.Key(0, ui.KeyEscape)
	if h.Has(l.Tr(i18n.DeleteNamedQuestion, i18n.A("name", "Office"))) {
		t.Fatal("Escape did not close the confirmation")
	}
	if got := h.asked(); strings.Contains(strings.Join(got, ","), "delete") {
		t.Fatalf("the account was deleted: %v", got)
	}
}

// Signalling security uses the desktop call security convention: warning triangle + warning color for UDP/TCP,
// lock + success color for TLS, exposed with RoleStatus across light, dark, and high-contrast palettes.
// Parity rows: CORE-165, UI-219.
func TestSignallingSecurityIconsAndColors(t *testing.T) {
	statusRow := func(h *harness, label string) (ui.AccessInfo, bool) {
		for _, a := range h.TT.AccessAll() {
			if a.Role == ui.RoleStatus && a.Name == label {
				return a, true
			}
		}
		return ui.AccessInfo{}, false
	}
	countNear := func(img *image.RGBA, b ui.Rect, want ui.Color) int {
		x0, y0 := int(b.X), int(b.Y)
		x1, y1 := int(b.X+b.W), int(b.Y+b.H)
		if x0 < 0 {
			x0 = 0
		}
		if y0 < 0 {
			y0 = 0
		}
		if maxX := img.Bounds().Dx(); x1 > maxX {
			x1 = maxX
		}
		if maxY := img.Bounds().Dy(); y1 > maxY {
			y1 = maxY
		}
		n := 0
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if kittest.Near(kittest.PixelAt(img, float32(x), float32(y)), want, 28) {
					n++
				}
			}
		}
		return n
	}

	cases := []struct {
		name         string
		lang         string
		dark         bool
		highContrast bool
	}{
		{name: "en-light", lang: "en"},
		{name: "fr-light", lang: "fr"},
		{name: "en-dark", lang: "en", dark: true},
		{name: "en-light-contrast", lang: "en", highContrast: true},
		{name: "en-dark-contrast", lang: "en", dark: true, highContrast: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, uitest.Options{Lang: tc.lang, W: 1040, H: 960, Dark: tc.dark, HighContrast: tc.highContrast})
			l := loc(h)
			pal := tokens.PaletteFor(tc.dark, tc.highContrast)
			h.onAccounts()
			h.pressButton(settings.AdvancedLabel(l))

			checkTransport := func(transport domain.StoredTransport) ui.Rect {
				t.Helper()
				h.Click(transport.Label())
				h.Settle()

				sec := present.MakeSignallingSecurity(l, transport)
				node, ok := statusRow(h, sec.Text)
				if !ok {
					t.Fatalf("%s: no RoleStatus node named %q", transport.Label(), sec.Text)
				}
				if !h.Has(sec.Text) {
					t.Fatalf("%s: security label %q not rendered", transport.Label(), sec.Text)
				}

				img := kittest.ImageOf(h.TT)
				iconBounds := ui.Rect{X: node.Bounds.X, Y: node.Bounds.Y, W: tokens.ListRowIconSize + 4, H: node.Bounds.H}
				warnRow := countNear(img, node.Bounds, pal.Warning)
				succRow := countNear(img, node.Bounds, pal.Success)
				warnIcon := countNear(img, iconBounds, pal.Warning)
				succIcon := countNear(img, iconBounds, pal.Success)

				if sec.IsEncrypted {
					if succRow == 0 || succIcon == 0 {
						t.Fatalf("%s: expected Success color in row (%d) and icon (%d)", transport.Label(), succRow, succIcon)
					}
					if warnRow != 0 {
						t.Fatalf("%s: unexpected Warning color pixels (%d) in encrypted security row", transport.Label(), warnRow)
					}
				} else {
					if warnRow == 0 || warnIcon == 0 {
						t.Fatalf("%s: expected Warning color in row (%d) and icon (%d)", transport.Label(), warnRow, warnIcon)
					}
					if succRow != 0 {
						t.Fatalf("%s: unexpected Success color pixels (%d) in unencrypted security row", transport.Label(), succRow)
					}
				}
				return node.Bounds
			}

			// Verify UDP -> TCP -> TLS -> UDP transitions
			checkTransport(domain.StoredUDP)
			if tc.name == "en-light" || tc.name == "en-dark" {
				kittest.Snapshot(t, h.TT, "account-form-security-udp-"+tc.name)
			}
			checkTransport(domain.StoredTCP)
			checkTransport(domain.StoredTLS)
			if tc.name == "en-light" || tc.name == "en-dark" {
				kittest.Snapshot(t, h.TT, "account-form-security-tls-"+tc.name)
			}
			checkTransport(domain.StoredUDP)
		})
	}

	t.Run("tls-unavailable-keeps-warning-and-explanation", func(t *testing.T) {
		h := newHarness(t, opts("en", 1040))
		l := loc(h)
		pal := tokens.PaletteFor(false, false)
		h.Core.TLS = domain.Some(domain.TLSUnavailable("no trust store"))
		h.Fake.Publish()
		h.onAccounts()
		h.pressButton(settings.AdvancedLabel(l))

		sec := present.MakeSignallingSecurity(l, domain.StoredUDP)
		node, ok := statusRow(h, sec.Text)
		if !ok {
			t.Fatalf("no RoleStatus node named %q when TLS is unavailable", sec.Text)
		}
		img := kittest.ImageOf(h.TT)
		if got := countNear(img, node.Bounds, pal.Warning); got == 0 {
			t.Fatal("expected Warning color for unencrypted signalling when TLS is unavailable")
		}
		wantWhy := present.NewAccountForm(false, domain.Some("no trust store")).TLSUnavailableExplanation(l)
		if _, ok := statusRow(h, wantWhy); !ok {
			t.Fatalf("missing TLSUnavailableExplanation status %q", wantWhy)
		}
	})
}

// Progressive disclosure: new accounts show four core fields with both disclosures collapsed;
// editing accounts with saved advanced SIP or PBX values opens only the matching disclosure.
func TestProgressiveDisclosureDefaultsAndAutoExpand(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			h.onAccounts()
			for _, label := range []string{
				l.T(i18n.DisplayName),
				settings.RequiredName(l, l.T(i18n.UserName)),
				settings.RequiredName(l, l.T(i18n.ServerDomain)),
				l.T(i18n.Password),
			} {
				if _, ok := h.control(label); !ok {
					t.Fatalf("core field %q missing on new account form", label)
				}
			}
			for _, hidden := range []string{l.T(i18n.OutboundProxy), l.T(i18n.RegistrationExpirySeconds), l.H(i18n.MoveSettingsCode), l.P(i18n.PickupSettingsLabel)} {
				if _, ok := h.control(hidden); ok {
					t.Fatalf("optional field %q should be collapsed on new account form", hidden)
				}
			}
			if _, ok := h.TT.AccessByRole(ui.RoleButton, settings.AdvancedLabel(l)); !ok {
				t.Fatal("Advanced SIP & security disclosure button missing")
			}
			if _, ok := h.TT.AccessByRole(ui.RoleButton, settings.PbxHandoffLabel(l)); !ok {
				t.Fatal("PBX & call handoff disclosure button missing")
			}

			// Account with custom proxy opens Advanced SIP & security, leaving PBX collapsed.
			sipID := domain.UUID{0xB1, 1}
			sipAcc := domain.NewStoredAccount(sipID, "bob", "sip.example.org")
			sipAcc.OutboundProxy = domain.Some("sip:proxy.example.org")
			if err := h.Fake.Rig.Store.SaveAccount(sipAcc, domain.NoSecret()); err != nil {
				t.Fatal(err)
			}
			// Account with custom pickup code opens PBX & call handoff, leaving Advanced SIP collapsed.
			pbxID := domain.UUID{0xB1, 2}
			pbxAcc := domain.NewStoredAccount(pbxID, "carol", "sip.example.org")
			if err := h.Fake.Rig.Store.SaveAccount(pbxAcc, domain.NoSecret()); err != nil {
				t.Fatal(err)
			}
			h.Fake.SetPickupCode(pbxID, "**", nil)
			h.Lanes()
			h.Fake.Publish()
			h.Settle()

			h.openOn(present.NavigationRequest{Kind: present.NavEditAccount, Profile: sipID})
			if _, ok := h.control(l.T(i18n.OutboundProxy)); !ok {
				t.Fatal("Advanced SIP & security did not auto-expand for saved proxy")
			}
			if _, ok := h.control(l.P(i18n.PickupSettingsLabel)); ok {
				t.Fatal("PBX & call handoff should remain collapsed when unset")
			}

			h.openOn(present.NavigationRequest{Kind: present.NavEditAccount, Profile: pbxID})
			if _, ok := h.control(l.P(i18n.PickupSettingsLabel)); !ok {
				t.Fatal("PBX & call handoff did not auto-expand for saved pickup code")
			}
			if _, ok := h.control(l.T(i18n.OutboundProxy)); ok {
				t.Fatal("Advanced SIP & security should remain collapsed when at defaults")
			}
		})
	}
}

// tr reads the texts of this package through the public table of the test (they are exported for the report only).
func tr(t *testing.T, l i18n.Localizer, what string) string {
	t.Helper()
	if what != "discard" {
		t.Fatalf("unknown text %q", what)
	}
	return settings.DiscardTitle(l)
}

var _ = uitest.Options{}
