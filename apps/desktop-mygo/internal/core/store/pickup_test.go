package store

import (
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func TestPickupPrefsPerAccount(t *testing.T) {
	prefs := platform.NewInMemoryPreferences()
	id := platform.NewAppIdentity(domain.Some("org.dringg.phone.mygo.test"))
	p := PickupPrefs{Prefs: prefs, Identity: id}
	a, b := domain.UUIDFromUint64(1), domain.UUIDFromUint64(2)
	if p.Get(a) != "" {
		t.Fatal("empty by default")
	}
	if got := p.Set(a, " ** "); got != domain.PickupOK || p.Get(a) != "**" || p.Get(b) != "" {
		t.Fatalf("set: %v %q %q", got, p.Get(a), p.Get(b))
	}
	if v := prefs.GetString(id.PrefKey("pickup.code." + a.String())); v != domain.Some("**") {
		t.Fatalf("key: %v", v)
	}
	if got := p.Set(a, "*a"); got != domain.PickupInvalid || p.Get(a) != "**" {
		t.Fatalf("an invalid code must not be written: %v", got)
	}
	if got := p.Set(a, "  "); got != domain.PickupOK || prefs.Len() != 0 {
		t.Fatalf("clearing removes the key: %v %d", got, prefs.Len())
	}
	p.Set(b, "*8")
	p.Clear(b)
	if prefs.Len() != 0 {
		t.Fatal("clear")
	}
	// the code alone: off by default, per account, its own key, removed when turned off and with the account
	if p.Alone(a) {
		t.Fatal("the code is followed by the extension by default")
	}
	p.SetAlone(a, true)
	if !p.Alone(a) || p.Alone(b) {
		t.Fatalf("alone: %v %v", p.Alone(a), p.Alone(b))
	}
	if v := prefs.GetString(id.PrefKey("pickup.alone." + a.String())); v.IsNone() {
		t.Fatal("no key for the choice")
	}
	p.Set(a, "*8")
	p.Clear(a)
	if !p.Alone(a) {
		t.Fatal("emptying the code must keep the choice")
	}
	p.SetAlone(a, false)
	if p.Alone(a) || prefs.Len() != 0 {
		t.Fatalf("turning it off removes the key: %d", prefs.Len())
	}
	p.Set(a, "*8")
	p.SetAlone(a, true)
	p.ClearAll(a)
	if prefs.Len() != 0 {
		t.Fatal("a deleted account leaves nothing")
	}
}
