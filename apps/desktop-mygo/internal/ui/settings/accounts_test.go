package settings_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/settings"
	"dringgphone/desktop/internal/ui/uitest"
)

const secretPW = "Zq9!hunter2-LEAKCANARY"

func opts(lang string, w int) uitest.Options { return uitest.Options{Lang: lang, W: w, H: 900} }

func loc(h *harness) i18n.Localizer { return h.Fake.Localizer() }

// onAccounts opens Settings on the Accounts pane.
func (h *harness) onAccounts() {
	h.T.Helper()
	h.openOn(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
}

// Parity rows: UI-217.
func TestAddAccountEndToEnd(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 1040))
			l := loc(h)
			h.open()
			h.Click(present.SettingsPaneAccounts.Title(l))
			h.Settle()
			if !h.Has(l.T(i18n.AddSipAccountHint)) {
				t.Fatal("the empty state is not shown")
			}
			h.Click(l.T(i18n.AddAccountEllipsis))
			h.Type("alice")
			h.tab()
			h.Type("sip.example.org")
			h.tab()
			h.Type(secretPW)
			if len(h.asked()) != 0 && strings.Contains(strings.Join(h.asked(), ","), "save") {
				t.Fatal("saved before Save was pressed")
			}
			before := len(h.Fake.EngineCalls())
			h.Click(l.T(i18n.Save))
			if got := h.Core.Log[len(h.Core.Log)-1]; got != "save alice@sip.example.org" {
				t.Fatalf("asked %v", h.Core.Log)
			}
			if len(h.Fake.EngineCalls()) != before {
				t.Fatalf("the engine was reached on the UI goroutine: %v", h.Fake.EngineCalls()[before:])
			}
			if s, ok := h.Core.LastSecret.Get(); !ok || s.Reveal() != secretPW {
				t.Fatal("the password did not reach the core as a Secret")
			}
			st := h.Core.LastSettings
			if st.Transport != domain.StoredUDP || st.Srtp != domain.StoredSrtpDisabled || !st.Enabled || !st.HasPassword || st.Username != "alice" {
				t.Fatalf("settings %+v", st)
			}
			// busy while the lane has not run
			if !h.Has(l.T(i18n.Saving)) {
				t.Fatal("no busy state while saving")
			}
			h.Lanes()
			h.Settle()
			if _, open := h.TT.Access(l.T(i18n.Save)); open {
				t.Fatalf("the form is still open after a successful save: %v", h.TT.Texts())
			}
			if !h.Has("alice@sip.example.org") {
				t.Fatalf("the list does not show the account: %v", h.TT.Texts())
			}
			found := false
			for _, p := range h.Fake.Rig.Engine.Passwords() {
				if s, ok := p.Get(); ok && s.Reveal() == secretPW {
					found = true
				}
			}
			if !found {
				t.Fatal("the engine did not get the password")
			}
			kittest.AssertAllNamed(t, h.TT)
		})
	}
}

// every validation problem of the form appears under its field, in both languages, and blocks Save with the reason.
func TestEveryProblemShowsOnItsField(t *testing.T) {
	type problem struct {
		name     string
		optional bool
		label    i18n.Msg
		text     string
		msg      func(l i18n.Localizer) string
	}
	tooLong := func(n int) string { return strings.Repeat("x", n) }
	bell := "a\x07b"
	problems := []problem{
		{"user-empty", false, i18n.UserName, "", func(l i18n.Localizer) string { return l.T(i18n.EnterUserName) }},
		{"user-too-long", false, i18n.UserName, tooLong(128), func(l i18n.Localizer) string {
			return l.Tr(i18n.UserNameTooLong, i18n.A("max", present.FormUsernameBytes))
		}},
		{"user-control", false, i18n.UserName, bell, func(l i18n.Localizer) string { return l.T(i18n.UserNameControlChars) }},
		{"host-empty", false, i18n.ServerDomain, "", func(l i18n.Localizer) string { return l.T(i18n.EnterServerDomain) }},
		{"host-too-long", false, i18n.ServerDomain, tooLong(256), func(l i18n.Localizer) string { return l.Tr(i18n.ServerTooLong, i18n.A("max", present.FormDomainBytes)) }},
		{"host-control", false, i18n.ServerDomain, bell, func(l i18n.Localizer) string { return l.T(i18n.ServerControlChars) }},
		{"display-too-long", false, i18n.DisplayName, tooLong(128), func(l i18n.Localizer) string {
			return l.Tr(i18n.NameTooLong, i18n.A("max", present.FormDisplayNameBytes))
		}},
		{"display-control", false, i18n.DisplayName, bell, func(l i18n.Localizer) string { return l.T(i18n.NameControlChars) }},
		{"auth-too-long", true, i18n.AuthenticationName, tooLong(128), func(l i18n.Localizer) string {
			return l.Tr(i18n.AuthNameTooLong, i18n.A("max", present.FormAuthUsernameBytes))
		}},
		{"auth-control", true, i18n.AuthenticationName, bell, func(l i18n.Localizer) string { return l.T(i18n.AuthNameControlChars) }},
		{"proxy-too-long", true, i18n.OutboundProxy, tooLong(256), func(l i18n.Localizer) string {
			return l.Tr(i18n.ProxyTooLong, i18n.A("max", present.FormOutboundProxyBytes))
		}},
		{"proxy-control", true, i18n.OutboundProxy, bell, func(l i18n.Localizer) string { return l.T(i18n.ProxyControlChars) }},
		{"expiry-letters", true, i18n.RegistrationExpirySeconds, "abc", func(l i18n.Localizer) string {
			return l.Tr(i18n.EnterExpirySeconds, i18n.A("max", uint32(present.FormMaxExpirySeconds)))
		}},
		{"expiry-too-big", true, i18n.RegistrationExpirySeconds, "86401", func(l i18n.Localizer) string {
			return l.Tr(i18n.EnterExpirySeconds, i18n.A("max", uint32(present.FormMaxExpirySeconds)))
		}},
	}
	for _, lang := range []string{"en", "fr"} {
		for _, p := range problems {
			t.Run(lang+"-"+p.name, func(t *testing.T) {
				h := newHarness(t, opts(lang, 1040))
				l := loc(h)
				h.onAccounts() // no account yet: "Add account" arrives as this request and opens the empty form
				h.Type("alice")
				h.tab()
				h.Type("sip.example.org")
				if a, _ := h.control(l.T(i18n.Save)); a.Disabled {
					t.Fatal("a valid form cannot be saved")
				}
				if p.optional {
					h.pressButton(settings.AdvancedLabel(l)) // the disclosure (the SRTP choice is called Optional too)
				}
				h.focus(l.T(p.label))
				h.Key(h.Win.Mod(), ui.KeyA)
				if p.text == "" {
					h.Key(0, ui.KeyBackspace)
				} else {
					h.Type(p.text)
				}
				msg := p.msg(l)
				// the problem is on the field's own alert: the field is invalid and names it as its error message, and the alert sits
				// right under the field with no other field between them. (The line under Save repeats the text but is a status, not
				// an alert, and is not what this checks.)
				fld := h.field(l.T(p.label))
				alert := h.alertNamed(msg)
				if !fld.Invalid {
					t.Fatalf("the field is not invalid: %+v", fld)
				}
				if !slices.Contains(fld.ErrorMessage, msg) {
					t.Fatalf("the field does not name %q as its error message: %v", msg, fld.ErrorMessage)
				}
				if bottom := fld.Bounds.Y + fld.Bounds.H; alert.Bounds.Y < bottom-0.5 || alert.Bounds.Y > bottom+40 {
					t.Fatalf("the alert is not under its field: field %+v alert %+v", fld.Bounds, alert.Bounds)
				}
				for _, other := range h.TT.AccessAll() {
					if other.Role == ui.RoleTextField && other.Name != fld.Name && other.Bounds.Y > fld.Bounds.Y && other.Bounds.Y < alert.Bounds.Y {
						t.Fatalf("another field (%q) sits between the field and its alert", other.Name)
					}
				}
				if a, _ := h.control(l.T(i18n.Save)); !a.Disabled {
					t.Fatal("Save is enabled with a problem in the form")
				}
				if hint := settings.SaveHint(l, msg); !h.Has(hint) {
					t.Fatalf("the reason %q is not shown under Save: %s", hint, h.screen())
				}
				if strings.Contains(strings.Join(h.Core.Log, ","), "save") {
					t.Fatalf("a form with a problem was saved: %v", h.Core.Log)
				}
			})
		}
	}
}

// A TLS account whose engine cannot do TLS says why it cannot be saved, as soon as its form opens.
// Parity rows: UI-219.
func TestTLSAccountOnAnEngineWithoutTLSCannotBeSaved(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h := newHarness(t, opts(lang, 480))
			l := loc(h)
			id := domain.UUID{0xB0, 4}
			st := domain.NewStoredAccount(id, "alice", "sip.example.org")
			st.Transport = domain.StoredTLS
			if err := h.Fake.Rig.Store.SaveAccount(st, domain.NoSecret()); err != nil {
				t.Fatal(err)
			}
			h.Core.TLS = domain.Some(domain.TLSUnavailable("no trust store"))
			h.Fake.Publish()
			h.Settle()
			h.openOn(present.NavigationRequest{Kind: present.NavEditAccount, Profile: id})
			msg := present.NewAccountForm(false, domain.Some("no trust store")).TLSUnavailableExplanation(l)
			if !h.Has(msg) {
				t.Fatalf("no explanation: %s", h.screen())
			}
			if a, _ := h.control(l.T(i18n.Save)); !a.Disabled {
				t.Fatal("Save is enabled")
			}
			if !h.Has(settings.SaveHint(l, msg)) {
				t.Fatalf("no reason under Save: %s", h.screen())
			}
		})
	}
}
