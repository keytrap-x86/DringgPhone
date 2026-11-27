package realtime

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// RT-025: negotiated optional extension, retaining strict legacy field decoding.
func TestDirectRegistrationEpochIsOptionalStrictAndBounded(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		valid bool
		value domain.Option[uint64]
	}{
		{"", true, domain.None[uint64]()}, {",\"direct_registration_epoch\":0", true, domain.Some(uint64(0))},
		{",\"direct_registration_epoch\":7", true, domain.Some(uint64(7))},
		{",\"direct_registration_epoch\":9223372036854775807", true, domain.Some(maxDirectRegistrationEpoch)},
		{",\"direct_registration_epoch\":9223372036854775808", false, domain.None[uint64]()},
		{",\"direct_registration_epoch\":18446744073709551616", false, domain.None[uint64]()},
		{",\"direct_registration_epoch\":-1", false, domain.None[uint64]()}, {",\"direct_registration_epoch\":1.0", false, domain.None[uint64]()},
		{",\"direct_registration_epoch\":1e0", false, domain.None[uint64]()}, {",\"direct_registration_epoch\":\"1\"", false, domain.None[uint64]()},
		{",\"direct_registration_epoch\":null", false, domain.None[uint64]()},
	} {
		raw := `{"account_id":"` + accID('3') + `","label":"Line","master":null` + tc.raw + `}`
		a, err := decodeObservationAccount([]byte(raw))
		if (err == nil) != tc.valid || err == nil && a.DirectRegistrationEpoch != tc.value {
			t.Fatalf("epoch%s: %v %+v", tc.raw, err, a)
		}
		if tc.valid {
			encoded := observationJSON(Observation{Revision: 1, LeaseSeconds: 3, Accounts: []Account{a}, Devices: []Device{}})
			decoded, err := decodeObservation(encoded)
			if err != nil || decoded.Accounts[0].DirectRegistrationEpoch != tc.value {
				t.Fatal("epoch roundtrip changed")
			}
		}
	}
}

type directRecoveryTransport struct {
	t    *testing.T
	seen map[string]string
}

func (r *directRecoveryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.seen[req.URL.Path] = req.Header.Get("X-Dringg-Realtime-Direct-Recovery")
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
}
func TestDirectRecoveryNegotiationOnlyUsesRealtimeEndpoints(t *testing.T) {
	rt := &directRecoveryTransport{t: t, seen: map[string]string{}}
	h := newHTTPClient(rt, "https://unused.invalid")
	for _, path := range []string{pathSync, pathMaster, pathAccounts, pathEnrollBegin, pathRoute} {
		if _, err := h.post(path, domain.None[domain.Secret](), []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
		want := ""
		if path == pathSync || path == pathMaster {
			want = "1"
		}
		if rt.seen[path] != want {
			t.Fatalf("negotiation header on%s=%q", path, rt.seen[path])
		}
	}
}

// Actual worker HTTP decoding/publication carries both epochs and the precise
// accepted native revision. No recovery work blocks this held-sync loop.
func TestDirectRecoveryObservationSurvivesFakeServiceAndNativeInvalidation(t *testing.T) {
	e := newEnv(t)
	h := e.serveHappy()
	e.addAccount(1, "alice", "fake")
	h.mu.Lock()
	h.masters[accID('3')] = domain.Some(Master{InstallationID: insID('1'), Name: "Test Mac", Kind: "desktop"})
	h.mu.Unlock()
	var mu sync.Mutex
	epoch := uint64(0)
	e.svc.on(pathSync, func(w http.ResponseWriter, r recorded) {
		mu.Lock()
		value := epoch
		mu.Unlock()
		body := h.observation()
		body = strings.ReplaceAll(body, `"label":"x"`, `"label":"x","direct_registration_epoch":`+fmt.Sprint(value))
		writeJSON(w, body)
	})
	var observations []DirectRecoveryObservation
	cfg := e.config()
	cfg.DirectRecovery = func(o DirectRecoveryObservation) { mu.Lock(); observations = append(observations, o); mu.Unlock() }
	c := start(cfg, e.d)
	defer e.halt(c)
	waitFor(t, "epoch baseline", func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, o := range observations {
			if a, ok := o.View.Observation.Get(); ok && len(a.Accounts) > 0 && a.Accounts[0].DirectRegistrationEpoch == domain.Some(uint64(0)) && o.NativeRevision == e.rig.Store.State().PresenceRevision {
				return true
			}
		}
		return false
	})
	mu.Lock()
	epoch = 1
	mu.Unlock()
	c.Refresh()
	waitFor(t, "changed epoch", func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, o := range observations {
			if a, ok := o.View.Observation.Get(); ok && len(a.Accounts) > 0 && a.Accounts[0].DirectRegistrationEpoch == domain.Some(uint64(1)) {
				return true
			}
		}
		return false
	})
	waitFor(t, "routing reconciled after withdrawal", func() bool {
		mu.Lock()
		defer mu.Unlock()
		seenBlocked := false
		for _, o := range observations {
			a, ok := o.View.Observation.Get()
			if !ok || len(a.Accounts) == 0 || a.Accounts[0].DirectRegistrationEpoch != domain.Some(uint64(1)) {
				continue
			}
			if !o.RoutingReady {
				seenBlocked = true
			} else if seenBlocked {
				return true
			}
		}
		return false
	})
	if e.planCount() < 3 {
		t.Fatal("new epoch reused routing evidence from before the withdrawal")
	}
	// A failed prospective routing plan cannot authorize a provider refresh.
	e.mu.Lock()
	e.routeE = Error(MsgInvalidRoute)
	e.mu.Unlock()
	mu.Lock()
	epoch = 2
	mu.Unlock()
	c.Refresh()
	waitFor(t, "failed routing epoch", func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, o := range observations {
			if a, ok := o.View.Observation.Get(); ok && len(a.Accounts) > 0 && a.Accounts[0].DirectRegistrationEpoch == domain.Some(uint64(2)) {
				if o.RoutingReady {
					t.Fatal("failed routing plan authorized direct recovery")
				}
				return true
			}
		}
		return false
	})
	e.mu.Lock()
	e.routeE = nil
	e.mu.Unlock()
	c.Refresh()
	waitFor(t, "successful replacement routing", func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, o := range observations {
			if a, ok := o.View.Observation.Get(); ok && len(a.Accounts) > 0 && a.Accounts[0].DirectRegistrationEpoch == domain.Some(uint64(2)) && o.RoutingReady {
				return true
			}
		}
		return false
	})
	if e.svc.to(pathSync)[0].header.Get("X-Dringg-Realtime-Direct-Recovery") != "1" {
		t.Fatal("worker did not negotiate recovery")
	}
	e.rig.Store.SetNetwork(platform.NetworkOffline)
	waitFor(t, "native invalidation", func() bool {
		mu.Lock()
		defer mu.Unlock()
		for _, o := range observations {
			if !o.View.Connected && o.NativeRevision == ^uint64(0) {
				return true
			}
		}
		return false
	})
	// An older observation cannot deliver another recovery callback.
	clock := NewFakeClock(time.Time{})
	isolated := isolatedClient(View{}, clock)
	callbacks := 0
	isolated.directRecovery = func(DirectRecoveryObservation) { callbacks++ }
	isolated.publishCurrentAt(View{Connected: true, Observation: domain.Some(Observation{Revision: 2, LeaseSeconds: 3})}, 0, 1, clock.Now())
	if isolated.publishCurrentAt(View{Connected: true, Observation: domain.Some(Observation{Revision: 1, LeaseSeconds: 3})}, 0, 1, clock.Now()) || callbacks != 1 {
		t.Fatal("stale observation reached recovery callback")
	}
}
