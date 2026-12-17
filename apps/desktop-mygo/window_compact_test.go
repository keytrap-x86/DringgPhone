package main

import (
	"fmt"
	"testing"

	ccontacts "dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/shell"
	"dringgphone/desktop/internal/ui/uitest"
	"github.com/egoist/mygo/ui"
)

// TestCompactModeAcrossScreens verifies that enabling compact mode reduces vertical/horizontal spacing
// across Dial, Calls, History, Contacts, and Settings without clipping controls or losing accessible names,
// and emits comparison PNG snapshots when DRINGGPHONE_SNAPSHOTS is set.
func TestCompactModeAcrossScreens(t *testing.T) {
	setup := func(w *win) domain.AccountID {
		a := w.office()
		w.Fake.SetContacts(
			ccontacts.ContactDraft{Name: "Alice Martin", Address: "602"},
			ccontacts.ContactDraft{Name: "Bob Durand", Address: "604"},
			ccontacts.ContactDraft{Name: "Carl Dupont", Address: "608"},
		)
		w.history(histRows(w)...)
		w.Settle()
		return a
	}

	assertInBounds := func(t *testing.T, w *win, maxW int, label string) {
		t.Helper()
		kittest.AssertAllNamed(t, w.TT)
		for _, a := range w.TT.AccessAll() {
			if a.Offscreen || a.Bounds.W <= 0 || a.Bounds.H <= 0 {
				continue
			}
			if a.Bounds.X < -1 || a.Bounds.X+a.Bounds.W > float32(maxW)+1 {
				t.Errorf("%s: control %q overflows %d DIP window: %+v", label, a.Name, maxW, a.Bounds)
			}
		}
	}

	for _, width := range []int{1040, 360} {
		for _, dark := range []bool{false, true} {
			modeName := "light"
			if dark {
				modeName = "dark"
			}
			t.Run(fmt.Sprintf("w=%d-%s", width, modeName), func(t *testing.T) {
				defWin := newWin(t, uitest.Options{W: width, H: 760, Dark: dark})
				defAcc := setup(defWin)

				cmpWin := newWin(t, uitest.Options{W: width, H: 760, Dark: dark})
				cmpAcc := setup(cmpWin)
				cmpWin.Fake.SetCompactMode(true)
				cmpWin.Settle()

				// 1. Dial screen
				defWin.at(shell.DestDial)
				cmpWin.at(shell.DestDial)
				assertInBounds(t, cmpWin, width, "dial")
				if width == 1040 {
					findTextField := func(w *win) (ui.AccessInfo, bool) {
						for _, a := range w.TT.AccessAll() {
							if a.Role == ui.RoleTextField && a.Bounds.W > 0 {
								return a, true
							}
						}
						return ui.AccessInfo{}, false
					}
					defField, ok1 := findTextField(defWin)
					cmpField, ok2 := findTextField(cmpWin)
					if !ok1 || !ok2 {
						t.Fatalf("dial field missing: def=%v cmp=%v", ok1, ok2)
					}
					if cmpField.Bounds.X >= defField.Bounds.X {
						t.Errorf("wide dial: compact rail should narrow left chrome: def X=%v, cmp X=%v", defField.Bounds.X, cmpField.Bounds.X)
					}
					if cmpField.Bounds.H >= defField.Bounds.H {
						t.Errorf("wide dial: compact dial field should be shorter: def H=%v, cmp H=%v", defField.Bounds.H, cmpField.Bounds.H)
					}
				}
				if !dark {
					kittest.Snapshot(t, defWin.TT, fmt.Sprintf("compact-dial-%d-default", width))
					kittest.Snapshot(t, cmpWin.TT, fmt.Sprintf("compact-dial-%d-compact", width))
				}

				// 2. Contacts screen
				defWin.at(shell.DestContacts)
				cmpWin.at(shell.DestContacts)
				assertInBounds(t, cmpWin, width, "contacts")
				defAlice, ok1 := defWin.TT.Find("Alice Martin")
				defBob, ok2 := defWin.TT.Find("Bob Durand")
				cmpAlice, ok3 := cmpWin.TT.Find("Alice Martin")
				cmpBob, ok4 := cmpWin.TT.Find("Bob Durand")
				if ok1 && ok2 && ok3 && ok4 {
					defStride := defBob.Y - defAlice.Y
					cmpStride := cmpBob.Y - cmpAlice.Y
					if cmpStride >= defStride {
						t.Errorf("contacts row stride did not shrink: def=%v, cmp=%v", defStride, cmpStride)
					}
				}
				if !dark {
					kittest.Snapshot(t, defWin.TT, fmt.Sprintf("compact-contacts-%d-default", width))
					kittest.Snapshot(t, cmpWin.TT, fmt.Sprintf("compact-contacts-%d-compact", width))
				}

				// 3. History screen
				defWin.at(shell.DestHistory)
				cmpWin.at(shell.DestHistory)
				assertInBounds(t, cmpWin, width, "history")
				if !dark {
					kittest.Snapshot(t, defWin.TT, fmt.Sprintf("compact-history-%d-default", width))
					kittest.Snapshot(t, cmpWin.TT, fmt.Sprintf("compact-history-%d-compact", width))
				}

				// 4. Settings > General screen
				defWin.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneGeneral)})
				defWin.Settle()
				cmpWin.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneGeneral)})
				cmpWin.Settle()
				assertInBounds(t, cmpWin, width, "settings-general")
				defVoice, ok1 := defWin.TT.Find("Voice visualizer")
				cmpVoice, ok2 := cmpWin.TT.Find("Voice visualizer")
				if !ok1 || !ok2 {
					t.Fatalf("settings voice section missing: def=%v cmp=%v", ok1, ok2)
				}
				if cmpVoice.Y >= defVoice.Y {
					t.Errorf("settings general did not tighten vertically: def voice Y=%v, cmp voice Y=%v", defVoice.Y, cmpVoice.Y)
				}
				if !dark {
					kittest.Snapshot(t, defWin.TT, fmt.Sprintf("compact-settings-%d-default", width))
					kittest.Snapshot(t, cmpWin.TT, fmt.Sprintf("compact-settings-%d-compact", width))
				}

				// 5. Calls screen (active + held call)
				defWin.Fake.Connect(20, defAcc, uitest.Alice, domain.DirectionOutgoing)
				defWin.Fake.Connect(21, defAcc, uitest.Bob, domain.DirectionOutgoing)
				defWin.Settle()
				defWin.at(shell.DestCalls)

				cmpWin.Fake.Connect(20, cmpAcc, uitest.Alice, domain.DirectionOutgoing)
				cmpWin.Fake.Connect(21, cmpAcc, uitest.Bob, domain.DirectionOutgoing)
				cmpWin.Settle()
				cmpWin.at(shell.DestCalls)
				assertInBounds(t, cmpWin, width, "calls")
				if !dark {
					kittest.Snapshot(t, defWin.TT, fmt.Sprintf("compact-calls-%d-default", width))
					kittest.Snapshot(t, cmpWin.TT, fmt.Sprintf("compact-calls-%d-compact", width))
				}
			})
		}
	}
}
