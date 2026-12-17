package uitest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/realtime"
	"dringgphone/desktop/internal/tokens"
	"dringgphone/desktop/internal/ui/shell"
)

// auditSizes covers the spec sizes plus realistic Windows display-scaling work areas
// (100%, 120%, 125%, 150%, 175%: physical resolution / scale - taskbar).
var auditSizes = []struct {
	name     string
	w, h     int
	shortRun bool
}{
	{"min-320x432", 320, 432, false},
	{"min-320x480", 320, 480, true},
	{"compact-360x640", 360, 640, false},
	{"compact-480x552", 480, 552, false},
	{"snap-1080p-150-640x672", 640, 672, false},
	{"edge-compact-679x566", 679, 566, false},
	{"edge-med-680x464", 680, 464, true},
	{"med-760x566", 760, 566, false},
	{"win-720p-150-853x432", 853, 432, true},
	{"win-768p-150-911x464", 911, 464, true},
	{"default-short-960x540", 960, 540, false},
	{"default-960x640", 960, 640, false},
	{"edge-wide-1000x528", 1000, 528, true},
	{"win-900p-150-1067x552", 1067, 552, true},
	{"win-768p-125-1093x566", 1093, 566, false},
	{"win-1080p-150-1280x672", 1280, 672, true},
	{"wide-1600x900", 1600, 900, false},
}

func extraAuditStates() []State {
	return []State{
		{Name: "audit-status-popover", Mounted: true,
			Setup: func(h *Harness) {
				a, id := h.Fake.AddAccount("Office", "alice", "sip.example.org")
				h.Fake.Register(a)
				b, _ := h.Fake.AddAccount("Home", "bob", "sip.home.example")
				h.Fake.RegistrationFailed(b, 403, "Forbidden")
				h.Fake.Realtime = realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some("mine"),
					Links: []realtime.Link{{ID: "h1", ClientAccountID: id.String(), Label: "Office"}},
					Observation: domain.Some(realtime.Observation{Accounts: []realtime.Account{{AccountID: "h1",
						Master: domain.Some(realtime.Master{InstallationID: "other", Name: "Office-PC", Kind: "desktop"})}}})}
				h.Fake.Publish()
			},
			Act: func(h *Harness) {
				for _, a := range h.TT.AccessAll() {
					if a.Role == ui.RoleButton && a.Bounds.Y < 48 && a.Bounds.W > 0 && a.Bounds.X < 400 && a.Name != "" {
						h.TT.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
						h.Settle()
						return
					}
				}
			}},
		{Name: "audit-shortcuts-dialog", Mounted: true,
			Setup: func(h *Harness) {
				a := Office(h)
				active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
			},
			Act: func(h *Harness) {
				h.Key(h.Win.Mod(), ui.KeySlash)
				h.Settle()
			}},
		{Name: "audit-dial-3-accounts", Mounted: true,
			Setup: func(h *Harness) {
				a1, _ := h.Fake.AddAccount("Office Main", "alice", "sip.example.org")
				h.Fake.Register(a1)
				a2, _ := h.Fake.AddAccount("Support Desk", "support", "sip.example.org")
				h.Fake.Register(a2)
				a3, _ := h.Fake.AddAccount("Personal Line", "me", "sip.home.org")
				h.Fake.Register(a3)
			}},
		{Name: "audit-dial-during-call", Mounted: true,
			Setup: func(h *Harness) {
				a := Office(h)
				active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
			},
			Act: func(h *Harness) {
				h.Win.Go(shell.DestDial)
				h.Settle()
			}},
		{Name: "audit-calls-audio-open", Mounted: true,
			Setup: func(h *Harness) {
				a := Office(h)
				h.Fake.Rig.Engine.SetDevices([]domain.AudioDevice{
					{ID: 0, Name: "Built-in Mic", Driver: "WASAPI", InputChannels: 1, IsDefaultInput: true},
					{ID: 1, Name: "USB Headset Microphone", Driver: "WASAPI", InputChannels: 1},
					{ID: 2, Name: "Built-in Speakers", Driver: "WASAPI", OutputChannels: 2, IsDefaultOutput: true},
				})
				h.M.Core.Audio.Reload(h.Fake.Rig.Store, false)
				active(h, 20, a, Alice, domain.DirectionOutgoing, 134)
			},
			Act: func(h *Harness) {
				showCalls(h)
				label := h.Fake.Localizer().T(i18n.CallAudioDevices)
				if v := h.Calls.DetailScrollViewport(); v.W > 0 && v.H > 0 {
					// On very short/narrow detail panes (e.g. 680x464, 853x432) the audio toggle
					// sits below the call card inside the scroll viewport; scroll to reveal it.
					if err := h.TT.Click(label); err != nil {
						h.TT.Scroll(v.X+v.W/2, v.Y+v.H/2, 0, 400)
						h.Settle()
						h.Click(label)
					} else {
						h.Step()
					}
				} else {
					h.Click(label)
				}
				h.Settle()
			}},
		{Name: "audit-settings-audio-select", Mounted: true,
			Setup: func(h *Harness) {
				Office(h)
				h.Fake.Rig.Engine.SetDevices([]domain.AudioDevice{
					{ID: 0, Name: "Built-in Mic", Driver: "WASAPI", InputChannels: 1, IsDefaultInput: true},
					{ID: 1, Name: "USB Headset Microphone", Driver: "WASAPI", InputChannels: 1},
					{ID: 2, Name: "Desk Conference Microphone Pro Long Model Name", Driver: "WASAPI", InputChannels: 1},
					{ID: 3, Name: "Built-in Speakers", Driver: "WASAPI", OutputChannels: 2, IsDefaultOutput: true},
				})
				h.M.Core.Audio.Reload(h.Fake.Rig.Store, false)
			},
			Act: func(h *Harness) {
				h.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
				h.Settle()
				h.Click(h.Fake.Localizer().T(i18n.Microphone))
				h.Settle()
			}},
		{Name: "audit-settings-account-form", Mounted: true,
			Setup: func(h *Harness) { Office(h) },
			Act: func(h *Harness) {
				h.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
				h.Settle()
				h.Click(h.Fake.Localizer().T(i18n.AddAccountEllipsis))
				h.Settle()
			}},
		{Name: "audit-settings-logs", Mounted: true,
			Setup: func(h *Harness) { Office(h) },
			Act: func(h *Harness) {
				h.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneLogs)})
				h.Settle()
			}},
		{Name: "audit-contacts-form", Mounted: true,
			Setup: func(h *Harness) {
				Office(h)
				h.Fake.SetContacts(contacts.ContactDraft{Name: "Alice Martin", Address: "602"})
			},
			Act: func(h *Harness) {
				h.Win.Go(shell.DestContacts)
				h.Settle()
				h.Click(h.Fake.Localizer().T(i18n.ContactAdd))
				h.Settle()
			}},
	}
}

// visibleAny fails unless at least one button with this accessible name is wholly
// inside the window (used when a scrollable list also renders a second icon button
// for the same call alongside the primary pinned button).
func visibleAny(t *testing.T, h *Harness, w, hgt int, name string) {
	t.Helper()
	floor := float32(hgt)
	if w < int(tokens.BreakpointMedium) {
		floor -= tokens.NavBottomHeight
	}
	found := false
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == name && a.Bounds.W > 0 && a.Bounds.H > 0 {
			found = true
			b := a.Bounds
			if b.Y >= 0 && b.Y+b.H <= floor+0.5 && b.X >= -0.5 && b.X+b.W <= float32(w)+0.5 {
				return
			}
		}
	}
	if !found {
		t.Errorf("%dx%d: no button %q", w, hgt, name)
		return
	}
	t.Errorf("%dx%d: no %q button is visible without scrolling (floor %.0f)", w, hgt, name, floor)
}

func clipToViewport(b, v ui.Rect) (ui.Rect, bool) {
	if v.W <= 0 || v.H <= 0 {
		return b, true
	}
	if b.X+b.W <= v.X+0.5 || b.X >= v.X+v.W-0.5 {
		return b, true
	}
	// Element is in the same horizontal column as the scroll viewport.
	if b.Y < v.Y+v.H-0.5 && b.Y+b.H > v.Y+v.H {
		// Element starts inside the scroll viewport and extends past its bottom clip edge.
		b.H = v.Y + v.H - b.Y
		if b.H <= 1 {
			return b, false
		}
	}
	return b, true
}

// checkScreenFit validates layout geometry invariants for one rendered screen state.
func checkScreenFit(t *testing.T, h *Harness, stateName string, w, hgt int, textScale float32) {
	t.Helper()
	var titleH float32 = tokens.TitlebarHeight
	if textScale > 1 {
		titleH = tokens.TitlebarHeight * textScale
	}
	// Collect floating dialog/popover rectangles (excluding inline TransferPanel which lives inside a scroll area).
	var floatingDialogs []ui.Rect
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleDialog && a.Bounds.W > 0 && a.Bounds.H > 0 {
			b := a.Bounds
			if b.X < -0.5 || b.X+b.W > float32(w)+0.5 {
				t.Errorf("DIALOG-H-OVERFLOW: %q exceeds width %d: %+v", a.Name, w, b)
			}
			if stateName != "transfer-blind" {
				if b.Y < -0.5 || b.Y+b.H > float32(hgt)+0.5 {
					t.Errorf("DIALOG-V-OVERFLOW: %q exceeds %dx%d: %+v", a.Name, w, hgt, b)
				}
				floatingDialogs = append(floatingDialogs, b)
			}
		}
	}

	var titleButtons []ui.AccessInfo
	var pageButtons []ui.AccessInfo
	var listboxRect ui.Rect
	floatingListBox := w >= int(tokens.BreakpointMedium)
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleListBox && a.Bounds.W > 0 && a.Bounds.H > 0 {
			b := a.Bounds
			if b.X < -0.5 || b.X+b.W > float32(w)+0.5 {
				t.Errorf("LISTBOX-H-OVERFLOW: %q exceeds width %d: %+v", a.Name, w, b)
			}
			if floatingListBox && (b.Y < -0.5 || b.Y+b.H > float32(hgt)+0.5) {
				t.Errorf("LISTBOX-OVERFLOW: %q exceeds %dx%d: %+v", a.Name, w, hgt, b)
			}
			listboxRect = b
		}
	}

	compactVP := h.Calls.CompactScrollViewport()
	detailVP := h.Calls.DetailScrollViewport()
	for _, a := range h.TT.AccessAll() {
		b := a.Bounds
		if b.W <= 0 || b.H <= 0 || a.Offscreen {
			continue
		}
		isInteractive := a.Role == ui.RoleButton || a.Role == ui.RoleToggleButton ||
			a.Role == ui.RoleTextField || a.Role == ui.RoleComboBox ||
			a.Role == ui.RoleTab || a.Role == ui.RoleCheckBox ||
			a.Role == ui.RoleSwitch || a.Role == ui.RoleRadio ||
			a.Role == ui.RolePopUpButton || a.Role == ui.RoleOption
		if !isInteractive {
			continue
		}
		if b.X < -0.5 || b.X+b.W > float32(w)+0.5 {
			t.Errorf("H-OVERFLOW: %q (role=%d) leaves [0,%d]: %+v", a.Name, a.Role, w, b)
		}
		if b.Y >= -0.5 && b.Y < tokens.TitlebarHeight-0.5 && stateName != "audit-shortcuts-dialog" {
			if b.Y+b.H > titleH+1 {
				t.Errorf("TITLEBAR-CLIP: %q overflows %.0f DIP titlebar: %+v", a.Name, titleH, b)
			}
			titleButtons = append(titleButtons, a)
		}
		// Floating popup options (when not clipped by a scrollable listbox panel).
		if a.Role == ui.RoleOption && floatingListBox && listboxRect.H == 0 {
			if b.Y+b.H > float32(hgt)+0.5 {
				t.Errorf("POPUP-V-OVERFLOW: option %q overflows bottom of %dx%d window: %+v", a.Name, w, hgt, b)
			}
		}
		if len(floatingDialogs) == 0 && (a.Role == ui.RoleButton || a.Role == ui.RoleToggleButton) && a.Focusable && !a.Disabled {
			var keep bool
			if a.Bounds, keep = clipToViewport(a.Bounds, compactVP); !keep {
				continue
			}
			if a.Bounds, keep = clipToViewport(a.Bounds, detailVP); !keep {
				continue
			}
			pageButtons = append(pageButtons, a)
		}
	}

	checkOverlaps := func(kind string, list []ui.AccessInfo, tol float32) {
		for i := range list {
			for j := i + 1; j < len(list); j++ {
				bi, bj := list[i].Bounds, list[j].Bounds
				if bi == bj {
					continue
				}
				if ov := overlap(bi, bj); ov > tol && ov < 0.98*min(bi.W*bi.H, bj.W*bj.H) {
					t.Errorf("%s: %q and %q overlap by %.0f: %+v vs %+v", kind, list[i].Name, list[j].Name, ov, bi, bj)
				}
			}
		}
	}
	checkOverlaps("TITLEBAR-OVERLAP", titleButtons, 1)
	checkOverlaps("BTN-OVERLAP", pageButtons, 4)

	// Primary actions must always be visible without scrolling at every layout mode and scale.
	loc := h.Fake.Localizer()
	switch stateName {
	case "idle-dialer", "audit-dial-3-accounts", "audit-dial-during-call":
		visible(t, h, w, hgt, loc.T(i18n.Call))
	case "one-active":
		visibleAny(t, h, w, hgt, loc.Tr(i18n.HangUpCallWith, i18n.A("name", "Alice Martin")))
	case "two-calls":
		visibleAny(t, h, w, hgt, loc.Tr(i18n.HangUpCallWith, i18n.A("name", "Carl Dupont")))
	case "four-calls":
		visibleAny(t, h, w, hgt, loc.Tr(i18n.HangUpCallWith, i18n.A("name", "Bob Durand")))
		visibleAny(t, h, w, hgt, loc.Tr(i18n.AnswerCallFrom, i18n.A("name", "Dora Lefèvre")))
	case "incoming-solo":
		visible(t, h, w, hgt, loc.Tr(i18n.AnswerCallFrom, i18n.A("name", "Bob Durand")))
		visible(t, h, w, hgt, loc.Tr(i18n.DeclineCallFrom, i18n.A("name", "Bob Durand")))
	case "dtmf-keypad", "transfer-blind":
		visibleAny(t, h, w, hgt, loc.Tr(i18n.HangUpCallWith, i18n.A("name", "Alice Martin")))
	case "attended-consulting":
		visibleAny(t, h, w, hgt, loc.Tr(i18n.HangUpCallWith, i18n.A("name", "Carl Dupont")))
	}

	// On idle-dialer at desktop scaled heights >= 464 (1366x768 @ 150%, 1600x900 @ 150%, etc.) and 100% text scale,
	// the keypad must stay visible rather than collapsing behind the footer toggle.
	if stateName == "idle-dialer" && w >= int(tokens.BreakpointMedium) && hgt >= 464 && textScale <= 1.0 {
		foundDigit := false
		for _, a := range h.TT.AccessAll() {
			if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "1") && a.Bounds.W > 0 && a.Bounds.H > 0 {
				foundDigit = true
				if a.Bounds.Y+a.Bounds.H > float32(hgt)+0.5 {
					t.Errorf("KEYPAD-CLIP: digit 1 clipped at %dx%d: %+v", w, hgt, a.Bounds)
				}
			}
		}
		if !foundDigit {
			t.Errorf("KEYPAD-HIDDEN: keypad unnecessarily collapsed on %dx%d", w, hgt)
		}
	}
}

func TestZoomAndScreenFitAudit(t *testing.T) {
	states := append(allStates(), extraAuditStates()...)
	for _, osKind := range []kit.OS{kit.Windows, kit.Darwin} {
		for _, lang := range []string{"fr", "en"} {
			for _, sz := range auditSizes {
				if testing.Short() && !sz.shortRun {
					continue
				}
				if osKind == kit.Darwin && !(sz.w == 320 || sz.w == 680 || sz.w == 911 || sz.w == 1067 || sz.w == 1280) {
					continue
				}
				if lang == "en" && !(sz.w == 320 || sz.w == 680 || sz.w == 911 || sz.w == 1067 || sz.w == 1280) {
					continue
				}
				for _, st := range states {
					name := fmt.Sprintf("%s-%s-%s-%s", osKind, lang, sz.name, st.Name)
					t.Run(name, func(t *testing.T) {
						o := Options{W: sz.w, H: sz.h, Lang: lang, OS: osKind}
						var h *Harness
						if st.Mounted {
							h = NewMounted(t, o)
						} else {
							h = New(t, o)
						}
						if osKind == kit.Windows {
							h.TT.SetTitleBar(ui.TitleBar{Height: 32, Left: 0})
							h.Step()
						}
						st.Apply(h)
						checkScreenFit(t, h, st.Name, sz.w, sz.h, 1)
						if osKind == kit.Windows && lang == "fr" &&
							(sz.w == 320 && sz.h == 480 || sz.w == 853 && sz.h == 432 || sz.w == 911 && sz.h == 464 || sz.w == 1067 && sz.h == 552 || sz.w == 1280 && sz.h == 672) {
							kittest.Snapshot(t, h.TT, fmt.Sprintf("audit-%s-%dx%d", st.Name, sz.w, sz.h))
						}
					})
				}
			}
		}
	}
}

// TestTextScaleZoomAudit verifies Windows Accessibility -> Text size scaling (120% and 150%)
// combined with Windows display-scaled logical work areas, in both light and dark themes.
func TestTextScaleZoomAudit(t *testing.T) {
	all := append(allStates(), extraAuditStates()...)
	pick := map[string]bool{
		"idle-dialer":                 true,
		"suggestions":                 true,
		"one-active":                  true,
		"four-calls":                  true,
		"incoming-solo":               true,
		"dtmf-keypad":                 true,
		"transfer-blind":              true,
		"mounted-history":             true,
		"mounted-contacts":            true,
		"mounted-settings-general":    true,
		"mounted-settings-audio":      true,
		"audit-settings-audio-select": true,
		"audit-status-popover":        true,
		"audit-shortcuts-dialog":      true,
		"quit-confirm":                true,
	}
	var states []State
	for _, s := range all {
		if pick[s.Name] {
			states = append(states, s)
		}
	}
	sizes := []struct {
		name string
		w, h int
	}{
		{"320x480", 320, 480},
		{"911x464", 911, 464},
		{"1067x552", 1067, 552},
		{"1280x672", 1280, 672},
	}
	for _, scale := range []float32{1.2, 1.5} {
		for _, dark := range []bool{false, true} {
			for _, sz := range sizes {
				// Keep dark runs focused on key zoomed sizes so the suite stays fast.
				if dark && sz.w != 911 && sz.w != 1067 {
					continue
				}
				for _, st := range states {
					themeName := "light"
					if dark {
						themeName = "dark"
					}
					t.Run(fmt.Sprintf("scale%.0f-%s-%s-%s", scale*100, themeName, sz.name, st.Name), func(t *testing.T) {
						o := Options{W: sz.w, H: sz.h, Lang: "fr", OS: kit.Windows, Dark: dark, TextScale: scale}
						var h *Harness
						if st.Mounted {
							h = NewMounted(t, o)
						} else {
							h = New(t, o)
						}
						h.TT.SetTitleBar(ui.TitleBar{Height: 32, Left: 0})
						h.Step()
						st.Apply(h)
						checkScreenFit(t, h, st.Name, sz.w, sz.h, scale)
						if sz.w == 911 || sz.w == 1067 {
							kittest.Snapshot(t, h.TT, fmt.Sprintf("audit-scale%.0f-%s-%s-%s", scale*100, themeName, st.Name, sz.name))
						}
					})
				}
			}
		}
	}
}

func TestIncomingPopupAudit(t *testing.T) {
	for _, scale := range []float32{1.0, 1.2, 1.5} {
		for _, lang := range []string{"fr", "en"} {
			for _, caller := range []struct{ name, uri string }{
				{"normal", Bob},
				{"long", longURI},
			} {
				t.Run(fmt.Sprintf("scale%.0f-%s-%s", scale*100, lang, caller.name), func(t *testing.T) {
					h := New(t, Options{W: int(tokens.IncomingPopupWidth), H: int(tokens.IncomingPopupHeight), Lang: lang, OS: kit.Windows, TextScale: scale})
					a := Office(h)
					h.Fake.Incoming(20, a, caller.uri)
					h.Settle()
					tt := kittest.New(t, func(c *ui.Context) { h.Win.PopupView(c, nil) }, kittest.Options{
						W: int(tokens.IncomingPopupWidth), H: int(tokens.IncomingPopupHeight), Locale: lang, TextScale: scale,
					})
					kittest.Settle(tt)
					kittest.Snapshot(t, tt, fmt.Sprintf("audit-popup-scale%.0f-%s-%s", scale*100, lang, caller.name))
					loc := h.Fake.Localizer()
					for _, x := range tt.AccessAll() {
						b := x.Bounds
						if b.W <= 0 || b.H <= 0 {
							continue
						}
						if x.Role == ui.RoleButton {
							if b.X < -0.5 || b.Y < -0.5 || b.X+b.W > tokens.IncomingPopupWidth+0.5 || b.Y+b.H > tokens.IncomingPopupHeight+0.5 {
								t.Errorf("POPUP-BTN-OVERFLOW: %q overflows 380x148 at scale %.1f: %+v", x.Name, scale, b)
							}
						}
					}
					ansFound, decFound := false, false
					for _, x := range tt.AccessAll() {
						if x.Role == ui.RoleButton && strings.HasPrefix(x.Name, loc.T(i18n.Answer)) {
							ansFound = true
						}
						if x.Role == ui.RoleButton && strings.HasPrefix(x.Name, loc.T(i18n.Decline)) {
							decFound = true
						}
					}
					if !ansFound || !decFound {
						t.Errorf("missing Answer (%v) or Decline (%v)", ansFound, decFound)
					}
				})
			}
		}
	}
}
