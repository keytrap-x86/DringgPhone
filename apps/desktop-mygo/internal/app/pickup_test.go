package app

import (
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

// The pickup settings through the real core: the code and the "code alone" choice are saved per account, published with the
// snapshot (Snapshot.PickupCodes, Snapshot.PickupAlone), and both go with the account when it is deleted.
func TestPickupCodeAndAloneArePublishedAndDeletedWithTheAccount(t *testing.T) {
	h := newHarness(t)
	c := h.up("--no-os-integration")
	h.waitRunning()
	id := domain.UUIDFromUint64(0x51)
	saved := make(chan error, 1)
	c.SaveAccount(domain.NewStoredAccount(id, "alice", "127.0.0.1:1"), domain.Some(domain.NewSecret("pw")), func(err error) { saved <- err })
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if s := c.Snapshot(); len(s.PickupCodes) != 0 || len(s.PickupAlone) != 0 || c.PickupAlone(id) {
		t.Fatalf("nothing is set by default: %v %v", s.PickupCodes, s.PickupAlone)
	}
	problem := make(chan domain.PickupProblem, 1)
	c.SetPickupCode(id, "*8", func(p domain.PickupProblem) { problem <- p })
	if p := <-problem; p != domain.PickupOK {
		t.Fatalf("code: %v", p)
	}
	done := make(chan struct{}, 1)
	c.SetPickupAlone(id, true, func() { done <- struct{}{} })
	<-done
	if s := c.Snapshot(); s.PickupCodes[id] != "*8" || !s.PickupAlone[id] || !c.PickupAlone(id) {
		t.Fatalf("published: %v %v", s.PickupCodes, s.PickupAlone)
	}
	c.SetPickupAlone(id, false, func() { done <- struct{}{} })
	<-done
	if s := c.Snapshot(); s.PickupAlone[id] || s.PickupCodes[id] != "*8" {
		t.Fatalf("turned off: %v %v", s.PickupCodes, s.PickupAlone)
	}
	c.SetPickupAlone(id, true, func() { done <- struct{}{} })
	<-done
	deleted := make(chan error, 1)
	c.DeleteAccount(id, func(err error) { deleted <- err })
	select {
	case err := <-deleted:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("DeleteAccount did not answer")
	}
	if c.PickupCode(id) != "" || c.PickupAlone(id) {
		t.Fatalf("the settings outlived the account: %q %v", c.PickupCode(id), c.PickupAlone(id))
	}
	h.quit()
}
