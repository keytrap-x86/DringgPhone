// Package netstate implements core/platform.NetworkPathSource (ported from Rust `network/{mod,linux,windows}.rs`).
//
// MyGo v0.10.0 `mygo.Network` reports only {Online, Metered}: no interface names, kinds, routes or IP families, which
// the core's PathChangePolicy compares (a Wi-Fi to Ethernet switch, a VPN interface appearing). So MyGo is used only as
// a TRIGGER (OnChanged nudges an immediate re-probe, debounced like Rust's Windows 500 ms settle) and the snapshot is
// computed from the OS facts with the standard library (no cgo):
//   - Linux: exact port of the sysfs/procfs probe (polling 3 s, as Rust).
//   - macOS, Windows, others: RouteProbe (net.Interfaces + the UDP-connect route trick of Rust's macOS probe; the
//     interface owning the chosen source address carries the default route, and ONLY those interfaces are in the
//     snapshot, see RouteProbe). Polling 5 s plus MyGo nudges.
//
// Goroutines: Start launches ONE goroutine that probes and calls the callback (callback goroutine = that worker);
// the MyGo trigger callback only does a non-blocking channel send (it runs on the MyGo main thread). Start and Stop
// never wait for that goroutine (nothing here can deadlock against the MyGo main thread).
package netstate

import (
	"errors"
	"sort"
	"sync"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

// InterfaceFacts is what the OS says about one interface.
type InterfaceFacts struct {
	Name      string
	Kind      platform.InterfaceKind
	Up        bool
	DefaultV4 bool
	DefaultV6 bool
	// Metric: lower is preferred.
	Metric uint32
}

// SnapshotFrom is the classifier glue (Rust `snapshot_from`): satisfied when an up, non-loopback interface has a
// default route; primary is the kind of the default-route interface with the lowest metric; names are all up,
// non-loopback interfaces.
func SnapshotFrom(facts []InterfaceFacts) platform.NetworkPathSnapshot {
	snap := platform.NewNetworkPathSnapshot(false)
	var routed []InterfaceFacts
	for _, f := range facts {
		if f.Up && f.Kind != platform.InterfaceLoopback {
			snap.InterfaceNames[f.Name] = struct{}{}
			if f.DefaultV4 || f.DefaultV6 {
				routed = append(routed, f)
			}
		}
	}
	sort.SliceStable(routed, func(i, j int) bool {
		if routed[i].Metric != routed[j].Metric {
			return routed[i].Metric < routed[j].Metric
		}
		return routed[i].Name < routed[j].Name
	})
	snap.Satisfied = len(routed) > 0
	snap.SupportsIPv4, snap.SupportsIPv6 = false, false
	for _, f := range routed {
		snap.SupportsIPv4 = snap.SupportsIPv4 || f.DefaultV4
		snap.SupportsIPv6 = snap.SupportsIPv6 || f.DefaultV6
	}
	if len(routed) > 0 {
		snap.Primary = domain.Some(routed[0].Kind)
	}
	return snap
}

// Probe reads the current path; it cannot fail. Prefer ProbeE where a read can fail.
type Probe func() platform.NetworkPathSnapshot

// ProbeE reads the current path or reports why it could not.
type ProbeE func() (platform.NetworkPathSnapshot, error)

// Options configures a Source.
type Options struct {
	// Probe (infallible) or ProbeE (fallible; wins when both are set) reads the path.
	Probe  Probe
	ProbeE ProbeE
	// OnError (optional) receives probe errors, on the worker goroutine. A failed probe never changes the reported
	// snapshot: the previous one stays (no spurious offline -> online transition), and the next probe retries.
	OnError func(error)
	// Interval is the polling period (0: no polling, only triggers).
	Interval time.Duration
	// Debounce is the settle time after a trigger before re-probing (Rust Windows: 500 ms).
	Debounce time.Duration
	// Subscribe registers nudge for OS change notifications and returns the unsubscribe function (optional).
	// nudge never blocks and may be called from any goroutine. Start calls Subscribe with the Source's lock held, so
	// it must not call back into the Source and must not block on a thread that is itself waiting in Stop.
	Subscribe func(nudge func()) (off func())
}

func (o Options) probe() (platform.NetworkPathSnapshot, error) {
	if o.ProbeE != nil {
		return o.ProbeE()
	}
	if o.Probe != nil {
		return o.Probe(), nil
	}
	return platform.NetworkPathSnapshot{}, errNoProbe
}

var errNoProbe = errors.New("netstate: no probe configured")

// Source implements platform.NetworkPathSource: the first successful snapshot is reported at once (the
// coordinator's baseline), then only CHANGED ones.
type Source struct {
	opts Options
	mu   sync.Mutex
	stop chan struct{}
	off  func()
}

var _ platform.NetworkPathSource = (*Source)(nil)

// NewSource builds a source; nothing runs until Start.
func NewSource(o Options) *Source { return &Source{opts: o} }

// Start replaces any earlier registration. It is atomic: concurrent Starts and Stops are serialised, exactly one
// worker goroutine runs afterwards (the last Start wins) and every replaced one is stopped.
func (s *Source) Start(callback func(platform.NetworkPathSnapshot)) {
	stop := make(chan struct{})
	nudge := make(chan struct{}, 1)
	s.mu.Lock()
	oldStop, oldOff := s.stop, s.off
	var off func()
	if s.opts.Subscribe != nil {
		off = s.opts.Subscribe(func() {
			select {
			case nudge <- struct{}{}:
			default:
			}
		})
	}
	s.stop, s.off = stop, off
	go s.run(stop, nudge, callback)
	s.mu.Unlock()
	if oldStop != nil {
		close(oldStop)
	}
	if oldOff != nil {
		oldOff()
	}
}

func (s *Source) run(stop chan struct{}, nudge chan struct{}, cb func(platform.NetworkPathSnapshot)) {
	var last platform.NetworkPathSnapshot
	have := false
	// probe reads once; false means "keep the previous snapshot" (error) or "stopped".
	probe := func() (platform.NetworkPathSnapshot, bool) {
		next, err := s.opts.probe()
		select {
		case <-stop:
			return next, false
		default:
		}
		if err != nil {
			if s.opts.OnError != nil {
				s.opts.OnError(err)
			}
			return next, false
		}
		return next, true
	}
	if next, ok := probe(); ok {
		last, have = next, true
		cb(last)
	}
	var tick <-chan time.Time
	if s.opts.Interval > 0 {
		t := time.NewTicker(s.opts.Interval)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-stop:
			return
		case <-tick:
		case <-nudge:
			// Settle: a change arrives as a burst of notifications.
			if s.opts.Debounce > 0 {
				select {
				case <-stop:
					return
				case <-time.After(s.opts.Debounce):
				}
				select {
				case <-nudge:
				default:
				}
			}
		}
		next, ok := probe()
		if !ok {
			select {
			case <-stop:
				return
			default:
			}
			continue
		}
		if !have || !next.Equal(last) {
			cb(next)
			last, have = next, true
		}
	}
}

// Stop ends the goroutine (it does not wait for a callback in flight) and unsubscribes. Safe to call twice.
func (s *Source) Stop() {
	s.mu.Lock()
	stop, off := s.stop, s.off
	s.stop, s.off = nil, nil
	s.mu.Unlock()
	if stop != nil {
		close(stop)
	}
	if off != nil {
		off()
	}
}
