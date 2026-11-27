package intents_test

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

// A test run's profile is never substituted with a different registered one.
// Ordinary user placement keeps its existing selected-then-fallback behavior.
func TestStrictProfilePlacementNeverFallsBackToAnotherRegisteredAccount(t *testing.T) {
	r := newRig()
	_ = r.Store.SaveAccount(storedAcc(1, "foreign"), domain.NoSecret())
	_ = r.Store.SaveAccount(storedAcc(2, "test-owned"), domain.NoSecret())
	registered(r, 1)
	registered(r, 2)
	_, err := r.Store.PlaceCallStrictProfile("  600 ", uuid(2))
	assertNoErr(t, err, "own registered profile")
	if got := r.Engine.Calls(); got[len(got)-1] != "makeCall:2:600" {
		t.Fatalf("wrong account: %v", got)
	}
	before := len(hasPrefix(r.Engine.Calls(), "makeCall:"))
	r.Send(domain.NewRegistrationEvent(2, domain.RegistrationFailed, 403, "Denied"))
	if _, err := r.Store.PlaceCallStrictProfile("600", uuid(2)); err == nil {
		t.Fatal("unregistered test profile fell back")
	}
	if _, err := r.Store.PlaceCallStrictProfile("600", uuid(99)); err == nil {
		t.Fatal("missing test profile fell back")
	}
	if got := len(hasPrefix(r.Engine.Calls(), "makeCall:")); got != before {
		t.Fatal("strict refusal reached the engine")
	}
	_, err = r.Store.PlaceCall("600", domain.Some(uuid(2)))
	assertNoErr(t, err, "ordinary fallback is unchanged")
	if got := r.Engine.Calls(); got[len(got)-1] != "makeCall:1:600" {
		t.Fatalf("ordinary fallback changed: %v", got)
	}
	_ = r.Store.DeleteAccount(uuid(2))
	before = len(hasPrefix(r.Engine.Calls(), "makeCall:"))
	if _, err := r.Store.PlaceCallStrictProfile("600", uuid(2)); err == nil {
		t.Fatal("deleted test profile fell back")
	}
	if got := len(hasPrefix(r.Engine.Calls(), "makeCall:")); got != before {
		t.Fatal("deleted test profile called another account")
	}
	if _, err := r.Store.PlaceCallStrictProfile("  ", uuid(1)); err == nil || !strings.Contains(err.Error(), "Enter a number") {
		t.Fatal("strict placement bypassed destination validation")
	}
}
