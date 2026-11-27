package tokens

import "testing"

// The names the screens adopt for what they kept as local constants, and the values those constants had.
func TestScreenRequestedTokens(t *testing.T) {
	if ListNarrowHistory != 310 || ListNarrowContacts != 340 {
		t.Errorf("list narrow widths %v / %v, want 310 / 340 (the History and Contacts constants they replace)", ListNarrowHistory, ListNarrowContacts)
	}
	if NotesFieldMinHeight != 76 {
		t.Errorf("NotesFieldMinHeight %v, want 76", NotesFieldMinHeight)
	}
	if ScrollbarGutter != 8 {
		t.Errorf("ScrollbarGutter %v, want 8 = SettingsBodyGutter", ScrollbarGutter)
	}
	if DialogActionsTop <= DialogActionsGap {
		t.Errorf("the gap from the description (%v) should exceed the gap between buttons (%v)", DialogActionsTop, DialogActionsGap)
	}
	if RowTrailPadEnd < RowFocusWidth+OutlineOffsetSupport+OutlineWidth {
		t.Errorf("RowTrailPadEnd %v leaves the trailing button's focus outline on the row's outline", RowTrailPadEnd)
	}
	if DisabledSolidMinContrast < 4.5 {
		t.Errorf("DisabledSolidMinContrast %v, want the AA text ratio", DisabledSolidMinContrast)
	}
}
