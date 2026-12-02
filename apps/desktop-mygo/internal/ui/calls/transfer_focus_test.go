package calls_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit/kittest"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
)

// UI-136: the nonmodal transfer dialog names itself, focuses the destination
// and restores its actual card opener on Cancel/Escape, in both call layouts.
func TestTransferDialogFocusReturnsToItsCardOpener(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, size := range [][2]int{{360, 640}, {1040, 800}} {
			t.Run(fmt.Sprintf("%s-%d", lang, size[0]), func(t *testing.T) {
				h, _ := activeCall(t, lang, size[0], size[1])
				loc := h.Fake.Localizer()
				for _, closeWith := range []string{"cancel", "escape"} {
					h.Click(transferName(h))
					if _, ok := h.TT.AccessByRole(ui.RoleDialog, transferName(h)); !ok {
						t.Fatal("transfer title does not name a dialog")
					}
					if !h.TT.Focused(loc.T(i18n.TransferDestination)) {
						t.Fatal("destination did not get initial focus")
					}
					if closeWith == "cancel" {
						h.Click(loc.T(i18n.Cancel))
					} else {
						h.Key(0, ui.KeyEscape)
					}
					h.Settle()
					if !h.TT.Focused(transferName(h)) {
						t.Fatalf("%s did not restore opener: focused=%v", closeWith, focusedTransferNames(h))
					}
					if _, ok := h.TT.AccessByRole(ui.RoleDialog, transferName(h)); ok {
						t.Fatal("closed transfer dialog remains accessible")
					}
				}
			})
		}
	}
}

func focusedTransferNames(h *uitest.Harness) []string {
	var names []string
	for _, a := range h.TT.AccessAll() {
		if a.Focused {
			names = append(names, a.Name)
		}
	}
	return names
}

func TestTransferSuccessRestoresAvailableFocusWithoutWaitingForDisabledOpener(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, size := range [][2]int{{360, 640}, {1040, 800}} {
			t.Run(fmt.Sprintf("%s-%d", lang, size[0]), func(t *testing.T) {
				h, _ := activeCall(t, lang, size[0], size[1])
				loc := h.Fake.Localizer()
				h.Click(transferName(h))
				h.Type("602")
				h.Click(loc.T(i18n.Transfer))
				h.Lanes()
				h.Settle()
				if h.Has(loc.T(i18n.TransferDestination)) {
					t.Fatal("successful transfer did not close dialog")
				}
				opener, available := h.TT.AccessByRole(ui.RoleButton, transferName(h))
				want := loc.T(i18n.TabCalls)
				if available && !opener.Disabled {
					want = transferName(h)
				}
				if !h.TT.Focused(want) {
					t.Fatalf("no safe focus after transfer: expected=%q focused=%v", want, focusedTransferNames(h))
				}
				if asked(h, "transfer") != 1 {
					t.Fatalf("transfer asks: %v", h.Fake.Asked())
				}
			})
		}
	}
}

func TestTransferShortcutRestoresThePriorCallControl(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, size := range [][2]int{{360, 640}, {1040, 800}} {
			for _, completion := range []string{"cancel", "escape", "success"} {
				t.Run(fmt.Sprintf("%s-%d-%s", lang, size[0], completion), func(t *testing.T) {
					h, _ := activeCall(t, lang, size[0], size[1])
					loc := h.Fake.Localizer()
					previous := loc.Tr(i18n.HoldCallWith, i18n.A("name", "Alice Martin"))
					for i := 0; i < 40 && !h.TT.Focused(previous); i++ {
						h.Key(0, ui.KeyTab)
					}
					if !h.TT.Focused(previous) {
						t.Fatalf("cannot focus Hold: %v", focusedTransferNames(h))
					}
					h.Key(ui.Super|ui.Shift, ui.KeyT)
					if !h.TT.Focused(loc.T(i18n.TransferDestination)) {
						t.Fatal("shortcut did not focus destination")
					}
					switch completion {
					case "cancel":
						h.Click(loc.T(i18n.Cancel))
					case "escape":
						h.Key(0, ui.KeyEscape)
					case "success":
						h.Type("602")
						h.Click(loc.T(i18n.Transfer))
						h.Lanes()
					}
					h.Settle()
					if !h.TT.Focused(previous) {
						t.Fatalf("shortcut restored another control: %v", focusedTransferNames(h))
					}
				})
			}
		}
	}
}

func TestTransferShortcutRestoresThePriorRow(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h, a := activeCall(t, lang, 1040, 800)
			loc := h.Fake.Localizer()
			h.Fake.Media(20, domain.MediaLocalHold)
			h.Fake.Connect(21, a, uitest.Bob, domain.DirectionOutgoing)
			h.Settle()
			previous := "Bob Durand, " + loc.T(i18n.CallConnected)
			for i := 0; i < 40 && !h.TT.Focused(previous); i++ {
				h.Key(0, ui.KeyTab)
			}
			if !h.TT.Focused(previous) {
				t.Fatalf("cannot focus current call row: %v", focusedTransferNames(h))
			}
			h.Key(ui.Super|ui.Shift, ui.KeyT)
			if !h.TT.Focused(loc.T(i18n.TransferDestination)) {
				t.Fatal("row shortcut did not focus destination")
			}
			h.Key(0, ui.KeyEscape)
			h.Settle()
			if !h.TT.Focused(previous) {
				t.Fatalf("row did not regain keyboard focus: %v", focusedTransferNames(h))
			}
		})
	}
}

func TestTransferCompletionDoesNotStealFocusChosenWhileBusy(t *testing.T) {
	h, _ := activeCall(t, "en", 1040, 800)
	loc := h.Fake.Localizer()
	h.Click(transferName(h))
	h.Type("602")
	h.Click(loc.T(i18n.Transfer))
	previous := loc.T(i18n.DialNewCall)
	for i := 0; i < 50 && !h.TT.Focused(previous); i++ {
		h.Key(0, ui.KeyTab)
	}
	if !h.TT.Focused(previous) {
		t.Fatalf("cannot choose header focus while busy: %v", focusedTransferNames(h))
	}
	h.Lanes()
	h.Settle()
	if !h.TT.Focused(previous) {
		t.Fatalf("completion stole the user's header focus: %v", focusedTransferNames(h))
	}
}

func TestTransferDialogDarkFrenchScreenshot(t *testing.T) {
	h, _ := activeCall(t, "fr", 1040, 900)
	h.TT.SetDark(true)
	h.Settle()
	h.Click(transferName(h))
	if _, ok := h.TT.AccessByRole(ui.RoleDialog, transferName(h)); !ok {
		t.Fatal("missing French dialog title")
	}
	kittest.AssertAllNamed(t, h.TT)
	kittest.Snapshot(t, h.TT, "transfer-dialog-wide-fr-dark")
}

func TestTransferShortcutRestoresPriorMicrophonePicker(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			h, _ := callWithAudio(t, lang, 1040, 800)
			loc := h.Fake.Localizer()
			h.Click(loc.T(i18n.CallAudioDevices))
			h.Lanes()
			h.Settle()
			previous := loc.T(i18n.Microphone)
			for i := 0; i < 40 && !h.TT.Focused(previous); i++ {
				h.Key(0, ui.KeyTab)
			}
			if !h.TT.Focused(previous) {
				t.Fatalf("cannot focus microphone picker: %v", focusedTransferNames(h))
			}
			h.Key(ui.Super|ui.Shift, ui.KeyT)
			if !h.TT.Focused(loc.T(i18n.TransferDestination)) {
				t.Fatal("shortcut did not focus destination")
			}
			h.Click(loc.T(i18n.Cancel))
			h.Settle()
			if !h.TT.Focused(previous) {
				t.Fatalf("microphone picker did not regain focus: %v", focusedTransferNames(h))
			}
		})
	}
}

func TestTransferSuccessFallsBackWhenNativeRestorationFindsDisabledButton(t *testing.T) {
	for _, size := range [][2]int{{360, 640}, {1040, 800}} {
		t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
			h, a := activeCall(t, "en", size[0], size[1])
			loc := h.Fake.Localizer()
			h.Click(transferName(h))
			h.Type("602")
			h.Click(loc.T(i18n.Transfer))
			h.Fake.RunLanes() // the engine accepted; its progress event precedes the UI completion
			h.Fake.Send(domain.NewCallTransferEvent(a, 20, domain.TransferRequested, 100, "Trying"))
			h.Step()
			h.Settle()
			button, ok := h.TT.AccessByRole(ui.RoleButton, transferName(h))
			if !ok || !button.Disabled {
				t.Fatal("progress did not disable the old opener")
			}
			if !h.TT.Focused(loc.T(i18n.TabCalls)) {
				t.Fatalf("disabled native-restored opener retained focus: %v", focusedTransferNames(h))
			}
		})
	}
}

func TestTransferFromRowReturnsFocusToActualOverflowTrigger(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		for _, completion := range []string{"escape", "success"} {
			t.Run(lang+"-"+completion, func(t *testing.T) {
				h, a := activeCall(t, lang, 1040, 800)
				loc := h.Fake.Localizer()
				h.Fake.Media(20, domain.MediaLocalHold)
				h.Fake.Connect(21, a, uitest.Bob, domain.DirectionOutgoing)
				h.Settle()
				more := uistr.T(loc, uistr.CallsMoreActions)
				var opener ui.Rect
				for _, item := range h.TT.AccessAll() {
					if item.Role != ui.RoleMenuButton || item.Name != more {
						continue
					}
					h.Fake.OnUI("row menu", func() { h.TT.ClickAt(item.Bounds.X+item.Bounds.W/2, item.Bounds.Y+item.Bounds.H/2); h.TT.Frame() })
					if _, ok := h.TT.AccessByRole(ui.RoleMenuItem, transferName(h)); ok {
						opener = item.Bounds
						break
					}
					h.Key(0, ui.KeyEscape)
				}
				if opener.W == 0 {
					t.Fatalf("Alice's transfer menu not found: %v", h.TT.Texts())
				}
				h.Click(transferName(h))
				if !h.TT.Focused(loc.T(i18n.TransferDestination)) {
					t.Fatal("row transfer did not focus destination")
				}
				if completion == "success" {
					h.Type("602")
					h.Click(loc.T(i18n.Transfer))
					h.Fake.RunLanes()
					h.Fake.Send(domain.NewCallTransferEvent(a, 20, domain.TransferRequested, 100, "Trying"))
					h.Step()
				} else {
					h.Key(0, ui.KeyEscape)
				}
				h.Settle()
				for _, item := range h.TT.AccessAll() {
					if item.Focused && item.Name == more && item.Bounds.Y == opener.Y {
						return
					}
				}
				t.Fatalf("row menu did not regain its own trigger: %v", focusedTransferNames(h))
			})
		}
	}
}

func TestTransferRestoreKeepsIncomingFocusAndHandlesDismissedSource(t *testing.T) {
	t.Run("incoming focus wins", func(t *testing.T) {
		h, a := activeCall(t, "en", 1040, 800)
		loc := h.Fake.Localizer()
		h.Click(transferName(h))
		h.Fake.Incoming(21, a, uitest.Bob)
		h.Settle()
		answer := loc.Tr(i18n.AnswerCallFrom, i18n.A("name", "Bob Durand"))
		for i := 0; i < 60 && !h.TT.Focused(answer); i++ {
			h.Key(0, ui.KeyTab)
		}
		if !h.TT.Focused(answer) {
			t.Fatalf("cannot focus incoming Answer: %v", focusedTransferNames(h))
		}
		h.Key(0, ui.KeyEscape)
		h.Settle()
		if !h.TT.Focused(answer) {
			t.Fatalf("transfer restoration stole incoming focus: %v", focusedTransferNames(h))
		}
	})
	t.Run("dismissed source", func(t *testing.T) {
		h, a := activeCall(t, "en", 1040, 800)
		loc := h.Fake.Localizer()
		h.Click(transferName(h))
		h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 0, "")
		h.Settle()
		h.Win.DismissCall(20)
		h.Lanes()
		h.Settle()
		if _, exists := h.Fake.Snapshot().State.Calls[20]; exists {
			t.Fatal("source was not dismissed")
		}
		// its last call dismissed, the calls screen gives way to the dialler, whose field takes the focus
		if h.Win.Current() != shell.DestDial || !h.TT.Focused(uistr.T(loc, uistr.DialPlaceholder)) {
			t.Fatalf("dismissed last call did not land on the dial field: on %v, %v", h.Win.Current(), focusedTransferNames(h))
		}
	})
}

func TestTransferFocusFallsBackAfterCallEndsAndDoesNotStealLaterFocus(t *testing.T) {
	h, a := activeCall(t, "en", 1040, 800)
	loc := h.Fake.Localizer()
	h.Click(transferName(h))
	h.Fake.End(20, a, uitest.Alice, domain.DirectionOutgoing, 0, "")
	h.Settle()
	h.Click(loc.T(i18n.Cancel))
	h.Settle()
	if !h.TT.Focused(loc.T(i18n.TabCalls)) {
		t.Fatalf("ended opener has no safe fallback: %v", focusedTransferNames(h))
	}
	h.Win.FocusDial()
	h.Settle()
	h.TT.Advance(time.Second)
	h.Step()
	if h.Win.Current() != shell.DestDial {
		t.Fatal("restoration navigated away from the user's destination")
	}
	// Reappearing controls must never consume an expired focus request.
	h.Fake.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	h.Settle()
	if h.TT.Focused(transferName(h)) {
		t.Fatal("an old transfer opener stole focus after its call reappeared")
	}
}

func TestTransferFocusAdaptsAcrossCardLayouts(t *testing.T) {
	h, _ := activeCall(t, "en", 1040, 800)
	loc := h.Fake.Localizer()
	h.Click(transferName(h))
	h.TT.SetSize(360, 640)
	h.Settle()
	h.Key(0, ui.KeyEscape)
	h.Settle()
	if !h.TT.Focused(transferName(h)) {
		t.Fatalf("resizing lost the transfer opener: %v", focusedTransferNames(h))
	}
	h.Click(transferName(h))
	kittest.Snapshot(t, h.TT, "transfer-dialog-compact-en")
	h.Click(loc.T(i18n.Cancel))
}

func TestTransferPendingRestoreIsCancelledWhenWindowUnbinds(t *testing.T) {
	h, _ := activeCall(t, "en", 1040, 800)
	h.Click(transferName(h))
	if !h.Calls.Escape() {
		t.Fatal("no transfer to close")
	}
	h.Win.Unbind() // invalidates the pending request before another frame can restore it
	h.Win.Bind(h.Fake.Window())
	h.Win.FocusDial()
	h.Settle()
	h.TT.Advance(time.Second)
	h.Step()
	if h.TT.Focused(transferName(h)) || h.Win.Current() != shell.DestDial {
		t.Fatal("an old window's opener stole focus")
	}
}
