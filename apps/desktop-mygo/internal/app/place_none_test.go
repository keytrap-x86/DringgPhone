package app

import (
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

// engineIDOf is the engine account id of the saved account of user.
func engineIDOf(c *Core, user string) (domain.AccountID, domain.UUID) {
	for _, p := range c.Snapshot().State.Profiles {
		if p.Settings.Username == user {
			id, _ := p.EngineID.Get()
			return id, p.ID()
		}
	}
	return 0, domain.UUID{}
}

func lastMakeCall(h *harness) string {
	last := ""
	for _, s := range h.fe.Calls() {
		if strings.HasPrefix(s, "makeCall") {
			last = s
		}
	}
	return last
}

// A call placed with no account named (Contacts, or any "call this number" entry outside Dial) uses the account the Dial view has
// selected when it is dialable, else the first dialable one (Rust DialView::call_destination -> place_call(destination,
// selected_profile)).
//
// Parity rows: UI-085, UI-179
func TestPlaceCallWithNoAccountUsesTheAccountSelectedOnDial(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	h.registered("alice")
	h.registered("carol-b")
	waitFor(t, "two dialable accounts", 5*time.Second, func() bool { return len(c.Snapshot().State.DialableProfiles()) == 2 })
	first, _ := engineIDOf(c, "alice")
	second, secondUUID := engineIDOf(c, "carol-b")
	if first == second {
		t.Fatal("the two accounts have the same engine id")
	}
	// the "first dialable" is the order of the profiles: make sure the test tells the two rules apart
	firstDialable := c.Snapshot().State.DialableProfiles()[0].Settings.Username
	selected := "carol-b"
	if firstDialable == "carol-b" {
		selected = "alice"
	}
	wantEngine, wantUUID := second, secondUUID
	if selected == "alice" {
		wantEngine = first
		_, wantUUID = engineIDOf(c, "alice")
	}
	c.SetDialAccount(domain.Some(wantUUID))
	waitFor(t, "the selection published", 5*time.Second, func() bool { return c.Snapshot().DialSelected == domain.Some(wantUUID) })

	done := make(chan error, 1)
	c.PlaceCall("100", domain.None[domain.UUID](), func(_ domain.CallID, err error) { done <- err })
	if err := <-done; err != nil {
		t.Fatalf("PlaceCall: %v", err)
	}
	want := "makeCall:" + itoa(uint64(wantEngine)) + ":100"
	if got := lastMakeCall(h); got != want {
		t.Errorf("the call went out as %q, want %q (the account selected on Dial: %s; the first dialable one is %s)", got, want, selected, firstDialable)
	}

	// a selection that cannot dial any more falls back to the first dialable account
	c.SetDialAccount(domain.Some(domain.UUIDFromUint64(0xdead)))
	waitFor(t, "the stale selection published", 5*time.Second, func() bool { return c.Snapshot().DialSelected == domain.Some(domain.UUIDFromUint64(0xdead)) })
	c.PlaceCall("101", domain.None[domain.UUID](), func(_ domain.CallID, err error) { done <- err })
	if err := <-done; err != nil {
		t.Fatalf("PlaceCall: %v", err)
	}
	var firstEngine domain.AccountID
	if firstDialable == "alice" {
		firstEngine = first
	} else {
		firstEngine = second
	}
	if got, want := lastMakeCall(h), "makeCall:"+itoa(uint64(firstEngine))+":101"; got != want {
		t.Errorf("a selection that cannot dial: went out as %q, want %q", got, want)
	}
	h.quit()
}

func itoa(n uint64) string {
	var b [20]byte
	i := len(b)
	for {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
		if n == 0 {
			return string(b[i:])
		}
	}
}
