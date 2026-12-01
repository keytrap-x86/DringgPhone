package realtime

import (
	"net/http"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
)

// Second independent review (2026-12-01): the handoff_revision rules at the edges the rollout test does not cover. Asserts
// the current behaviour.

func (h *rolloutEnv) lists() int { return len(h.svc.to(pathHandoffList)) }

// listedAt waits until the client has listed handoff revision rev (the sync was processed and the listing applied).
func listedAt(t *testing.T, c *Client, rev uint64) {
	t.Helper()
	waitFor(t, "listed", func() bool {
		c.hoMu.Lock()
		defer c.hoMu.Unlock()
		return c.ho.listed == domain.Some(rev) && !c.ho.busy
	})
}

// A change of handoff_revision alone (the global revision still) is processed: one listing per change. A revision that
// moves BACKWARDS (a restored gateway database) is a change too (compared with !=).
func TestReviewHandoffRevisionAloneAndBackwardsTriggerAListing(t *testing.T) {
	h, c := newRolloutEnv(t, true, func(w http.ResponseWriter, _ recorded) { writeJSON(w, `{"handoffs":[]}`) })
	h.hrev.Store(10)
	h.step(t, c, time.Second)
	listedAt(t, c, 10)
	base := h.lists()
	for range 3 { // still: nothing
		h.step(t, c, time.Second)
	}
	if h.lists() != base {
		t.Fatalf("listed again without a handoff revision change: %d", h.lists()-base)
	}
	h.hrev.Store(11) // the global revision stays 7
	h.step(t, c, time.Second)
	listedAt(t, c, 11)
	if h.lists() != base+1 {
		t.Fatalf("listings for 11: %d", h.lists()-base)
	}
	h.hrev.Store(3) // backwards
	h.step(t, c, time.Second)
	listedAt(t, c, 3)
	if h.lists() != base+2 {
		t.Fatalf("listings for 3: %d", h.lists()-base)
	}
}

// Rollback: the syncs stop carrying handoff_revision. Background requests stop and the feature reads unsupported at the
// next sync; peers are refused at once. An ACTION already asked for is still sent (enqueueHandoff does not check support):
// the old gateway's 404 maps to HandoffRejected.
func TestReviewGatewayRollbackStopsBackgroundButNotActions(t *testing.T) {
	h, c := newRolloutEnv(t, true, func(w http.ResponseWriter, r recorded) {
		if r.path == pathHandoffList {
			writeJSON(w, `{"handoffs":[]}`)
			return
		}
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"error":"not_found"}`))
	})
	h.step(t, c, time.Second)
	waitFor(t, "supported", c.HandoffSupported)
	h.support.Store(false)
	h.step(t, c, time.Second)
	waitFor(t, "unsupported after a sync without handoff_revision", func() bool { return !c.HandoffSupported() })
	before := h.handoffRequests()
	h.bumpAll.Store(true)
	for range 30 {
		h.step(t, c, time.Second)
	}
	if n := h.handoffRequests() - before; n != 0 {
		t.Fatalf("%d background handoff requests after the rollback", n)
	}
	got := make(chan bool, 1)
	c.HandoffFetchPeers(accID('3'), func(ok bool) { got <- ok })
	if ok := <-got; ok {
		t.Fatal("peers fetched on an unsupported gateway")
	}
	rep := make(chan domain.HandoffReply, 1)
	c.HandoffAct(domain.HandoffClaim, "hof_"+hex32('5'), func(r domain.HandoffReply) { rep <- r })
	select {
	case r := <-rep:
		if r.Status != domain.HandoffRejected {
			t.Fatalf("claim on the rolled-back gateway: %v", r.Status)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no reply")
	}
	if n := h.handoffRequests() - before; n != 1 {
		t.Fatalf("the action was not sent (or more were): %d", n)
	}
}
