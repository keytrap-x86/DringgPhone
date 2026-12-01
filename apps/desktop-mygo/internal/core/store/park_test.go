package store

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func TestParkPrefsPerAccount(t *testing.T) {
	prefs := platform.NewInMemoryPreferences()
	id := platform.NewAppIdentity(domain.Some("org.dringg.phone.mygo.test"))
	p := ParkPrefs{Prefs: prefs, Identity: id}
	a, b := domain.UUIDFromUint64(1), domain.UUIDFromUint64(2)
	if p.Get(a) != (domain.ParkSettings{}) {
		t.Fatal("empty by default")
	}
	if got := p.Set(a, domain.ParkSettings{Template: " 8{slot}", Slots: "701-720 "}); got != domain.ParkOK {
		t.Fatalf("set: %v", got)
	}
	if p.Get(a) != (domain.ParkSettings{Template: "8{slot}", Slots: "701-720"}) || p.Get(b) != (domain.ParkSettings{}) {
		t.Fatalf("per account: %+v %+v", p.Get(a), p.Get(b))
	}
	if v := prefs.GetString(id.PrefKey("handoff.parkTemplate." + a.String())); v != domain.Some("8{slot}") {
		t.Fatalf("key: %v", v)
	}
	if got := p.Set(a, domain.ParkSettings{Template: "8", Slots: "1-2"}); got != domain.ParkTemplateInvalid || p.Get(a).Template != "8{slot}" {
		t.Fatalf("invalid settings must not be written: %v", got)
	}
	if got := p.Set(a, domain.ParkSettings{}); got != domain.ParkOK || prefs.Len() != 0 {
		t.Fatalf("clearing removes the keys: %v %d", got, prefs.Len())
	}
	p.Set(b, domain.ParkSettings{Template: "8{slot}", Slots: "1-2"})
	p.Clear(b)
	if prefs.Len() != 0 {
		t.Fatal("clear")
	}
}
