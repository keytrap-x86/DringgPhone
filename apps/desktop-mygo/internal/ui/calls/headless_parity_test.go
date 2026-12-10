package calls_test

import (
	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	callengine "dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/prefs"
	"dringgphone/desktop/internal/theme"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
	"fmt"
	"github.com/egoist/mygo/ui"
	"slices"
	"strings"
	"testing"
)

// Call state is a named live status, and transfer/security controls never
// appear before a call is active and media has supplied an encryption fact.
// Parity rows: UI-094, UI-095, UI-100 (security text/role; icon design differs).
func TestCallStatesAndPreMediaControls(t *testing.T) {
	for _, tc := range []struct {
		state domain.CallState
		text  string
	}{{domain.CallDialing, "Calling…"}, {domain.CallRinging, "Ringing…"}, {domain.CallConnecting, "Connecting…"}, {domain.CallActive, "Connected"}, {domain.CallEnded, "Call ended"}} {
		t.Run(tc.text, func(t *testing.T) {
			h, a := newH(t, "en", 1040)
			h.Fake.Outgoing(20, a, uitest.Alice, tc.state)
			h.Win.Go(shell.DestCalls)
			h.Settle()
			if _, ok := h.TT.AccessByRole(ui.RoleStatus, tc.text); !ok {
				t.Fatalf("state lacks live status: %v", h.TT.Texts())
			}
			transfer := trTransfer(h, "Alice Martin")
			if tc.state != domain.CallActive {
				if _, ok := h.TT.AccessByRole(ui.RoleButton, transfer); ok {
					t.Fatal("transfer offered before/after active call")
				}
			}
			for _, name := range []string{"Encrypted (SRTP)", "Not encrypted"} {
				if h.Has(name) {
					t.Fatal("security shown without media fact")
				}
			}
		})
	}
	h, a := newH(t, "en", 1040)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	if _, ok := h.TT.AccessByRole(ui.RoleStatus, "Encrypted (SRTP)"); !ok {
		t.Fatal("encrypted live status missing")
	}
	h.Fake.Send(domain.NewCallMediaEvent(20, domain.MediaActive, false, "PCMU/8000"))
	h.Settle()
	if _, ok := h.TT.AccessByRole(ui.RoleStatus, "Not encrypted"); !ok {
		t.Fatal("unencrypted live status missing")
	}
	h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 403, "Forbidden")
	h.Settle()
	if _, ok := h.TT.AccessByRole(ui.RoleStatus, "Sign-in failed"); !ok {
		t.Fatalf("failure lacks plain-language reason: %v", h.TT.Texts())
	}
}
func trTransfer(h *uitest.Harness, name string) string {
	return h.Fake.Localizer().Tr(i18n.TransferCallWith, i18n.A("name", name))
}

// The keypad is only for the speaker's current call; losing that target removes
// the old panel and its tone buttons before another digit can be sent.
// Parity rows: UI-108.
func TestKeypadClosesAsSoonAsItsCallLosesTheSpeaker(t *testing.T) {
	h, a := activeCall(t, "en", 1040, 800)
	heading := uistr.T(h.Fake.Localizer(), uistr.DTMFHeading, i18n.A("name", "Alice Martin"))
	h.Click(heading)
	if _, ok := h.TT.AccessByRole(ui.RoleButton, "5, J K L"); !ok {
		t.Fatal("keypad did not open")
	}
	h.Fake.Connect(21, a, uitest.Bob, domain.DirectionOutgoing)
	h.Fake.Media(20, domain.MediaActive)
	h.Settle()
	if _, ok := h.TT.AccessByRole(ui.RoleButton, "5, J K L"); ok {
		t.Fatal("old tone buttons survived loss of speaker")
	}
	h.Key(ui.Super, ui.KeyBracketLeft)
	h.Settle()
	if a, ok := h.TT.AccessByRole(ui.RoleToggleButton, heading); !ok || !a.Disabled {
		t.Fatalf("non-speaker keypad not disabled: %+v %v; %v", a, ok, h.TT.Texts())
	}
}

// Both terminal transfer messages route Dismiss through the store; unknown is
// a neutral status and survives ended-call collapse until acknowledged. A failed
// transfer keeps the original call active and allows retry.
// Parity rows: UI-122, UI-123, UI-124, UI-125, UI-126.
func TestTransferProgressRolesRetryAndDismiss(t *testing.T) {
	for _, outcome := range []string{"failed", "unknown", "success"} {
		t.Run(outcome, func(t *testing.T) {
			h, a := activeCall(t, "en", 1040, 800)
			l := h.Fake.Localizer()
			h.Fake.Send(domain.NewCallTransferEvent(a, 20, domain.TransferRequested, 0, ""))
			h.Settle()
			if _, ok := h.TT.AccessByRole(ui.RoleStatus, l.T(i18n.TransferRequested)); !ok {
				t.Fatal("progress lacks Status")
			}
			if _, ok := h.TT.AccessByRole(ui.RoleButton, l.T(i18n.DismissTransferMessage)); ok {
				t.Fatal("in-progress transfer is dismissible")
			}
			if b, ok := h.TT.AccessByRole(ui.RoleButton, trTransfer(h, "Alice Martin")); !ok || !b.Disabled {
				t.Fatal("in-progress transfer still permits a second transfer")
			}
			switch outcome {
			case "failed":
				h.Fake.Send(domain.NewCallTransferEvent(a, 20, domain.TransferFailed, 486, "Busy Here"))
				h.Settle()
				text := l.Tr(i18n.TransferFailedDetail, i18n.A("detail", "486 Busy Here"))
				alert := false
				for _, a := range h.TT.AccessAll() {
					if a.Role == ui.RoleAlert {
						alert = true
					}
				}
				if !alert || !h.Has(text) {
					t.Fatalf("failure lacks Alert/text: %v", h.TT.Texts())
				}
				if h.Fake.Rig.Store.State().Calls[20].State != domain.CallActive || !h.Has("Connected") {
					t.Fatal("transfer failure ended caller")
				}
				if b, ok := h.TT.AccessByRole(ui.RoleButton, trTransfer(h, "Alice Martin")); !ok || b.Disabled {
					t.Fatal("transfer cannot be retried")
				}
			case "unknown":
				h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 200, "OK")
				h.Settle()
				h.Fake.Advance(8)
				h.Elapse(8000)
				h.Settle()
				if _, ok := h.TT.AccessByRole(ui.RoleStatus, l.T(i18n.TransferOutcomeUnknown)); !ok {
					t.Fatalf("unknown lacks neutral Status: %v", h.TT.Texts())
				}
				if _, ok := h.TT.AccessByRole(ui.RoleAlert, l.T(i18n.TransferOutcomeUnknown)); ok {
					t.Fatal("unknown reported as failure")
				}
				detail := false
				for _, a := range h.TT.AccessAll() {
					detail = detail || strings.Contains(a.Description, l.T(i18n.TransferOutcomeUnknownDetail))
				}
				if !detail {
					t.Fatal("unknown lacks explanation")
				}
			case "success":
				h.Fake.Send(domain.NewCallTransferEvent(a, 20, domain.TransferSucceeded, 200, "OK"))
				h.Settle()
				if _, ok := h.TT.AccessByRole(ui.RoleStatus, l.T(i18n.CallTransferred)); !ok {
					t.Fatal("success lacks Status")
				}
				if _, ok := h.TT.AccessByRole(ui.RoleButton, l.T(i18n.DismissTransferMessage)); ok {
					t.Fatal("success is dismissible")
				}
				h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 200, "OK")
				h.Settle()
				if h.Fake.Rig.Store.State().Calls[20].State != domain.CallEnded || !h.Has(l.T(i18n.CallTransferred)) {
					t.Fatal("successful transfer did not follow the ended call on screen")
				}
				return
			}
			h.Click(l.T(i18n.DismissTransferMessage))
			h.Settle()
			progress := h.Fake.Rig.Store.State().Calls[20].Transfer
			if p, ok := progress.Get(); ok && !p.MessageDismissed {
				t.Fatal("dismiss did not reach store")
			}
			if h.Has(l.T(i18n.TransferOutcomeUnknown)) || h.Has("Transfer failed (486 Busy Here)") {
				t.Fatal("dismiss left message visible")
			}
			if outcome == "unknown" {
				h.Fake.Advance(4)
				h.Elapse(4000)
				h.Settle()
				if _, ok := h.Fake.Rig.Store.State().Calls[20]; ok {
					t.Fatal("acknowledged ended call never collapsed")
				}
			}
		})
	}
}

// Contact grouping never turns a name with two numbers into a silent first
// choice. The normal confirm path remains disabled until an explicit number.
// Parity rows: UI-139, UI-140.
func TestTransferContactGroupsRequireAnExplicitNumber(t *testing.T) {
	h, _ := activeCall(t, "en", 1040, 1200)
	l := h.Fake.Localizer()
	h.Fake.SetContacts(ccontacts.ContactDraft{Name: "Desk", Address: "602"}, ccontacts.ContactDraft{Name: "Desk", Address: "710"}, ccontacts.ContactDraft{Name: "Carl", Address: "sip:c@sip.example.org"})
	h.Click(trTransfer(h, "Alice Martin"))
	h.Elapse(300)
	h.Lanes()
	h.Settle()
	var group string
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, "Desk") && strings.Contains(a.Name, "2") {
			group = a.Name
			break
		}
	}
	if group == "" {
		t.Fatalf("no grouped result: %v", h.TT.Texts())
	}
	h.Click(group)
	if b, ok := h.TT.AccessByRole(ui.RoleButton, l.T(i18n.Transfer)); !ok || !b.Disabled {
		t.Fatalf("ambiguous contact can transfer: %+v", b)
	}
	for _, want := range []string{"602", "710", "Carl · sip:c@sip.example.org"} {
		if !h.Has(want) {
			t.Fatalf("number label missing %q: %v", want, h.TT.Texts())
		}
	}
	h.TT.Scroll(800, 300, 0, 300)
	h.Elapse(500)
	var choices []ui.AccessInfo
	for _, a := range h.TT.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "Desk" {
			choices = append(choices, a)
		}
	}
	if len(choices) != 2 {
		t.Fatalf("number choices=%d want2", len(choices))
	}
	b := choices[1].Bounds
	h.TT.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	h.Step()
	h.Click(l.T(i18n.Transfer))
	h.Lanes()
	if !slices.Contains(h.Fake.Asked(), "transfer 20 710") {
		t.Fatalf("selected number ignored: %v", h.Fake.Asked())
	}
}

// Cancel's footer action and equivalent close control cannot remove a sheet
// while its request is queued. Escape follows the Rust host's direct close.
// Parity rows: UI-143.
func TestTransferSubmittingDisablesCancelButPreservesHostEscape(t *testing.T) {
	for _, supervised := range []bool{false, true} {
		t.Run(fmt.Sprint(supervised), func(t *testing.T) {
			h, _ := activeCall(t, "en", 1040, 800)
			l := h.Fake.Localizer()
			h.Click(trTransfer(h, "Alice Martin"))
			confirm := l.T(i18n.Transfer)
			if supervised {
				h.Click(l.T(i18n.SupervisedTransfer))
				confirm = l.T(i18n.CallToConsult)
			}
			h.Click(l.T(i18n.TransferDestination))
			h.Type("710")
			h.Click(confirm)
			buttons := 0
			for _, a := range h.TT.AccessAll() {
				if a.Role == ui.RoleButton && a.Name == l.T(i18n.CancelTransfer) {
					buttons++
					if !a.Disabled {
						t.Fatal("Cancel/close enabled during submit")
					}
					h.TT.ClickAt(a.Bounds.X+a.Bounds.W/2, a.Bounds.Y+a.Bounds.H/2)
				}
			}
			h.Step()
			if buttons != 2 || !h.Has(l.T(i18n.TransferDestination)) {
				t.Fatalf("cancel controls=%d sheet=%v", buttons, h.Has(l.T(i18n.TransferDestination)))
			}
			if a, ok := h.TT.AccessByRole(ui.RoleButton, confirm); !ok || !a.Disabled {
				t.Fatal("confirm enabled during submit")
			}
			h.Key(0, ui.KeyEscape)
			if h.Has(l.T(i18n.TransferDestination)) {
				t.Fatal("Escape did not use host close")
			}
			h.Lanes()
			h.Settle()
			if asked(h, "transfer")+asked(h, "consult-begin") != 1 {
				t.Fatalf("duplicate/missing submit: %v", h.Fake.Asked())
			}
		})
	}
}

// Typing while a transfer sheet or Contacts owns the interaction never leaks
// digits through the shell fallback to a live call's DTMF path.
// Parity rows: UI-080.
func TestTransferAndContactsSwallowToneTyping(t *testing.T) {
	h := uitest.NewMounted(t, uitest.Options{Lang: "en", W: 1040, H: 800})
	a := uitest.Office(h)
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Click(trTransfer(h, "Alice Martin"))
	h.Click(h.Fake.Localizer().T(i18n.TransferDestination))
	h.Type("5")
	h.Key(0, ui.Key5)
	h.Lanes()
	if asked(h, "dtmf") != 0 {
		t.Fatal("transfer typing leaked tone")
	}
	h.Key(0, ui.KeyEscape)
	h.Win.Go(shell.DestContacts)
	h.Settle()
	h.Key(0, ui.Key5)
	h.Type("#")
	h.Lanes()
	if asked(h, "dtmf") != 0 {
		t.Fatal("Contacts typing leaked tone")
	}
}

// The merged Calls surface retains the former call-window's Dial action and
// moves keyboard focus into the main Dial destination.
// Parity rows: UI-274 (merged-window behavior; no OS window proof).
func TestDialNewCallReturnsToTheMainDialField(t *testing.T) {
	h, _ := activeCall(t, "en", 1040, 800)
	h.Click(h.Fake.Localizer().T(i18n.DialNewCall))
	h.Settle()
	if h.Win.Current() != shell.DestDial || !h.TT.Focused(uistr.T(h.Fake.Localizer(), uistr.DialPlaceholder)) {
		t.Fatalf("new-call action did not focus Dial: %v", h.TT.Texts())
	}
}

// Selecting another live row changes the named expanded group without losing
// the first call's actionable row.
// Parity rows: UI-093.
func TestExpandedCallGroupFollowsTheSelectedRow(t *testing.T) {
	h, a := activeCall(t, "en", 1040, 800)
	h.Fake.Connect(21, a, uitest.Bob, domain.DirectionOutgoing)
	h.Fake.Media(20, domain.MediaActive)
	h.Settle()
	if _, ok := h.TT.AccessByRole(ui.RoleGroup, "Bob Durand, Connected"); !ok {
		t.Fatal("focused Bob lacks expanded group")
	}
	name := "Alice Martin, Active (not on speaker)"
	h.Click(name)
	h.Settle()
	if _, ok := h.TT.AccessByRole(ui.RoleGroup, name); !ok {
		t.Fatalf("selected Alice lacks expanded group: %v", h.TT.Texts())
	}
	if _, ok := h.TT.AccessByRole(ui.RoleListItem, "Bob Durand, Connected"); !ok {
		t.Fatal("other call lost its row")
	}
}

// Row controls carry their own call ID to the engine. Switch resumes that call;
// Hold acts on an active row; Transfer opens that same row's sheet.
// Parity rows: UI-116, UI-117, UI-118 (action path; disabled guards in vm).
func TestRowSwitchHoldAndTransferUseTheRowsCall(t *testing.T) {
	h, a := activeCall(t, "en", 1040, 900)
	l := h.Fake.Localizer()
	h.Fake.Media(20, domain.MediaLocalHold)
	h.Fake.Connect(21, a, uitest.Bob, domain.DirectionOutgoing)
	h.Settle()
	h.Click(l.Tr(i18n.SwitchToCallWith, i18n.A("name", "Alice Martin")))
	h.Lanes()
	h.Settle()
	if !slices.Contains(h.Fake.EngineCalls(), "hold:20:false") {
		t.Fatalf("Switch did not resume Alice: %v", h.Fake.EngineCalls())
	}
	h.Fake.Media(20, domain.MediaActive)
	h.Settle()
	// Bob's row has Hold and Transfer in its overflow; choosing either must act
	// on Bob even though the card was selected by the preceding Switch.
	var more []ui.AccessInfo
	for _, x := range h.TT.AccessAll() {
		if x.Focusable && x.Name == uistr.T(l, uistr.CallsMoreActions) {
			more = append(more, x)
		}
	}
	if len(more) != 2 {
		t.Fatalf("row overflow controls=%d: %v", len(more), h.TT.Texts())
	}
	b := more[1].Bounds
	h.TT.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	h.Step()
	h.Click(l.Tr(i18n.HoldCallWith, i18n.A("name", "Bob Durand")))
	h.Lanes()
	h.Settle()
	if !slices.Contains(h.Fake.EngineCalls(), "hold:21:true") {
		t.Fatalf("row Hold did not hold Bob: %v", h.Fake.EngineCalls())
	}
	// Transfer is still valid for the row after Hold, independent of card focus.
	more = nil
	for _, x := range h.TT.AccessAll() {
		if x.Focusable && x.Name == uistr.T(l, uistr.CallsMoreActions) {
			more = append(more, x)
		}
	}
	b = more[1].Bounds
	h.TT.ClickAt(b.X+b.W/2, b.Y+b.H/2)
	h.Step()
	h.Click(trTransfer(h, "Bob Durand"))
	if _, ok := h.TT.AccessByRole(ui.RoleDialog, trTransfer(h, "Bob Durand")); !ok {
		t.Fatalf("row Transfer opened wrong call: %v", h.TT.Texts())
	}
}

// The consultation controls stay present when the second call takes the
// speaker and when the selected row changes. Return hangs that second call up
// and resumes the original, rather than ending either unrelated call.
// Parity rows: UI-129 (engine return effect), UI-130.
func TestConsultationSurvivesSelectionAndReturnsToItsOriginal(t *testing.T) {
	h, a := activeCall(t, "en", 1040, 900)
	l := h.Fake.Localizer()
	h.Win.SupervisedBegin(20, "710", func(err error) {
		if err != nil {
			t.Error(err)
		}
	})
	h.Lanes()
	h.Fake.Send(domain.NewCallStateEvent(10, a, domain.CallActive, domain.DirectionOutgoing, uitest.Carl, 200, "OK"), domain.NewCallMediaEvent(10, domain.MediaActive, true, "PCMU/8000"))
	h.Fake.Media(20, domain.MediaLocalHold)
	h.Settle()
	for _, key := range []ui.Key{ui.KeyBracketLeft, ui.KeyBracketRight} {
		h.Key(ui.Super, key)
		h.Settle()
		if !h.Has(l.T(i18n.CompleteTransfer)) || !h.Has("Return to Alice Martin") {
			t.Fatalf("selection hid consultation: %v", h.TT.Texts())
		}
	}
	h.Click("Return to Alice Martin")
	h.Lanes()
	h.Settle()
	if !slices.Contains(h.Fake.EngineCalls(), "hangUp:10") || !slices.Contains(h.Fake.EngineCalls(), "hold:20:false") {
		t.Fatalf("wrong Return effects: %v", h.Fake.EngineCalls())
	}
}

// Maximum is a live-call limit: the note appears at the boundary and placing
// another call from Contacts produces an inline refusal without a makeCall.
// Parity rows: UI-121.
func TestMaximumCallsNoteAndInlineContactRefusal(t *testing.T) {
	h := uitest.NewMounted(t, uitest.Options{Lang: "en", W: 1040, H: 900})
	a := uitest.Office(h)
	h.Fake.SetContacts(ccontacts.ContactDraft{Name: "Carl", Address: "710"})
	for id := domain.CallID(20); id < 20+callengine.MaxCalls; id++ {
		h.Fake.Connect(id, a, uitest.Alice, domain.DirectionOutgoing)
	}
	h.Win.Go(shell.DestCalls)
	h.Settle()
	l := h.Fake.Localizer()
	if !h.Has(l.Tr(i18n.MaxCallsNote, i18n.A("max", callengine.MaxCalls))) {
		t.Fatal("maximum note missing")
	}
	before := engineCallsContaining(h, "makeCall:")
	h.Win.Go(shell.DestContacts)
	h.Settle()
	h.Click("Call Carl")
	h.Lanes()
	h.Settle()
	if !h.Has(l.Tr(i18n.MaxCallsReached, i18n.A("max", callengine.MaxCalls))) {
		t.Fatalf("no inline refusal: %v", h.TT.Texts())
	}
	if engineCallsContaining(h, "makeCall:") != before {
		t.Fatal("over-limit call reached engine")
	}
}
func engineCallsContaining(h *uitest.Harness, prefix string) int {
	n := 0
	for _, s := range h.Fake.EngineCalls() {
		if strings.HasPrefix(s, prefix) {
			n++
		}
	}
	return n
}

// Audio facts are only relevant to live calls; after the last call ends even a
// stale device failure cannot leave an audio error on the Calls surface.
// Parity rows: UI-113 (text/lifecycle; redesigned notice glyph/location differs), UI-114.
func TestCallAudioNoticeLifecycleAndSpeakerHint(t *testing.T) {
	h, a := activeCall(t, "en", 1040, 900)
	l := h.Fake.Localizer()
	h.Fake.Send(domain.NewAudioStateEvent(domain.AudioOpening, ""))
	h.Settle()
	if _, ok := h.TT.AccessByRole(ui.RoleStatus, l.T(i18n.ConnectingAudio)); !ok {
		t.Fatal("connecting audio lacks Status")
	}
	h.Fake.Send(domain.NewAudioStateEvent(domain.AudioFailed, "test microphone unavailable"))
	h.Settle()
	text := l.Tr(i18n.AudioCouldNotStartReason, i18n.A("reason", "test microphone unavailable"))
	if _, ok := h.TT.AccessByRole(ui.RoleAlert, text); !ok || !h.Has(l.T(i18n.AudioFailedDetail)) {
		t.Fatalf("audio failure missing: %v", h.TT.Texts())
	}
	h.Fake.Media(20, domain.MediaLocalHold)
	h.Settle()
	if _, ok := h.TT.AccessByRole(ui.RoleStatus, l.T(i18n.CallNotOnSpeakerHint)); !ok {
		t.Fatal("held call lacks named speaker Status")
	}
	h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 200, "OK")
	h.Settle()
	if h.Has(text) || h.Has(l.T(i18n.ConnectingAudio)) || h.Has(l.T(i18n.CallNotOnSpeakerHint)) {
		t.Fatal("stale notice after last live call")
	}
}

// The empty state of Calls is a fallback nobody lands on: the window shows the dialler instead of Calls with no call. Asking
// for Calls with no call lands on the dialler, and the fallback itself, drawn directly, still announces its named status and its
// action still returns to the Dial field, in both layouts and languages.
// Parity rows: UI-120.
func TestCallsEmptyStateIsAFallbackNobodyLandsOn(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, w := range []int{320, 1040} {
			h, _ := newH(t, lang, w)
			l := h.Fake.Localizer()
			h.Win.Go(shell.DestCalls)
			h.Settle()
			if _, shown := h.TT.AccessByRole(ui.RoleStatus, l.T(i18n.NoCalls)); h.Win.Current() != shell.DestDial || shown {
				t.Fatalf("Calls with no call %s/%d: on %v: %v", lang, w, h.Win.Current(), h.TT.Texts())
			}
			themes := theme.NewManager(&prefs.Memory{}, "", nil)
			tt := kittest.New(t, func(c *ui.Context) {
				h.Calls.List(c, themes.Apply(c), l, h.Win.Frame())
			}, kittest.Options{W: w, H: 600, Locale: lang})
			if a, ok := tt.AccessByRole(ui.RoleStatus, l.T(i18n.NoCalls)); !ok || a.Bounds.W == 0 || !tt.HasText(l.T(i18n.CallsAppearHere)) {
				t.Fatalf("empty state %s/%d: %v", lang, w, tt.Texts())
			}
			h.Win.Go(shell.DestHistory)
			if err := tt.Click(l.T(i18n.DialNewCall)); err != nil {
				t.Fatal(err)
			}
			h.Settle()
			if h.Win.Current() != shell.DestDial || !h.TT.Focused(uistr.T(l, uistr.DialPlaceholder)) {
				t.Fatal("empty action did not focus Dial")
			}
		}
	}
}

// The display-oriented number copy is explicit regression evidence for the
// current redesign, not acceptance of Rust's raw remote_uri copy contract.
// Parity rows: UI-134 (intentional-looking difference; not full parity).
func TestCallCopyUsesTheSanitizedDisplayAddress(t *testing.T) {
	h, a := newH(t, "en", 1040)
	uri := `"Alice Martin" <sip:602@sip.example.org;transport=tcp?subject=test>`
	h.Fake.Connect(20, a, uri, domain.DirectionOutgoing)
	h.Win.Go(shell.DestCalls)
	h.Settle()
	h.Click(h.Fake.Localizer().Tr(i18n.CopyNumberOf, i18n.A("name", "Alice Martin")))
	if got := h.TT.Clipboard(); got != "602@sip.example.org" || got == uri {
		t.Fatalf("copy %q", got)
	}
	if !h.Has(present.RemotePartyAddress(uri)) {
		t.Fatal("copied address is not displayed")
	}
}
