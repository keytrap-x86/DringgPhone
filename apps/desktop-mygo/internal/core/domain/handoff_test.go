package domain

import "testing"

func TestParkSettingsCheck(t *testing.T) {
	plan, p := ParkSettings{Template: " 8{slot} ", Slots: "701-720"}.Check()
	if p != ParkOK || plan.Size() != 20 || plan.Slot(0) != "701" || plan.Slot(19) != "720" || plan.ParkDestination("705") != "8705" {
		t.Fatalf("valid settings: %v %+v", p, plan)
	}
	if plan, p := (ParkSettings{Template: "*{slot}#", Slots: "0-0"}).Check(); p != ParkOK || plan.ParkDestination(plan.Slot(0)) != "*0#" {
		t.Fatalf("single slot: %v", p)
	}
	cases := map[ParkSettings]ParkProblem{
		{}:                                           ParkNotConfigured,
		{Template: " ", Slots: ""}:                   ParkNotConfigured,
		{Template: "8{slot}"}:                        ParkSlotsMissing,
		{Slots: "701-720"}:                           ParkTemplateMissing,
		{Template: "8", Slots: "701-720"}:            ParkTemplateInvalid,
		{Template: "8{slot}}", Slots: "1-2"}:         ParkTemplateInvalid,
		{Template: "8 {slot}", Slots: "1-2"}:         ParkTemplateInvalid,
		{Template: "8{slot}\x00", Slots: "1-2"}:      ParkTemplateInvalid,
		{Template: "8{slot}", Slots: "720-701"}:      ParkSlotsInvalid,
		{Template: "8{slot}", Slots: "701"}:          ParkSlotsInvalid,
		{Template: "8{slot}", Slots: "07-20"}:        ParkSlotsInvalid,
		{Template: "8{slot}", Slots: "a-b"}:          ParkSlotsInvalid,
		{Template: "8{slot}", Slots: "1-2-3"}:        ParkSlotsInvalid,
		{Template: "8{slot}", Slots: "-5"}:           ParkSlotsInvalid,
		{Template: "8{slot}", Slots: "1-1234567890"}: ParkSlotsInvalid,
	}
	for s, want := range cases {
		if _, got := s.Check(); got != want {
			t.Errorf("%q: got %v, want %v", s, got, want)
		}
	}
	for _, s := range []string{"1", "0*#+", "12345678901234567890123456789012"} {
		if !ValidHandoffSlot(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range []string{"", "1 2", "12a", "123456789012345678901234567890123"} {
		if ValidHandoffSlot(s) {
			t.Errorf("%q accepted", s)
		}
	}
	if st, ok := HandoffStateFromWire("claimed"); !ok || st != HandoffClaimed || st.String() != "claimed" || st.IsFinished() {
		t.Fatal("claimed")
	}
	if _, ok := HandoffStateFromWire(""); ok {
		t.Fatal("empty state accepted")
	}
}
