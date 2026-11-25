// Package netstate implements core/platform.NetworkPathSource (ported from Rust `network/{mod,linux,windows}.rs`).
//
// MyGo v0.10.0 `mygo.Network` reports only {Online, Metered}: no interface names, kinds, routes or IP families, which
// the core's PathChangePolicy compares (a Wi-Fi to Ethernet switch, a VPN interface appearing). So MyGo is used only as
// a TRIGGER (OnChanged nudges an immediate re-probe, debounced like Rust's Windows 500 ms settle) and the snapshot is
// computed from the OS facts with the standard library (no cgo):
//   - Linux: exact port of the sysfs/procfs probe (polling 3 s, as Rust).
//   - macOS, Windows, others: RouteProbe (net.Interfaces + the UDP-connect route trick of Rust's macOS probe; the
//     interface owning the chosen source address carries the default route). Polling 5 s plus MyGo nudges.
//
// Goroutines: Start launches ONE goroutine that probes and calls the callback (callback goroutine = that worker);
// the MyGo trigger callback only does a non-blocking channel send (it runs on the MyGo main thread).
package netstate

import (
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

// Probe reads the current path.
type Probe func() platform.NetworkPathSnapshot

// Options configures a Source.
type Options struct {
	Probe Probe
	// Interval is the polling period (0: no polling, only triggers).
	Interval time.Duration
	// Debounce is the settle time after a trigger before re-probing (Rust Windows: 500 ms).
	Debounce time.Duration
	// Subscribe registers nudge for OS change notifications and returns the unsubscribe function (optional).
	// nudge never blocks and may be called from any goroutine.
	Subscribe func(nudge func()) (off func())
}

// Source implements platform.NetworkPathSource: the first snapshot is reported at once (the coordinator's
// baseline), then only CHANGED ones.
type Source struct {
	opts Options
	mu   sync.Mutex
	stop chan struct{}
	off  func()
}

var _ platform.NetworkPathSource = (*Source)(nil)

// NewSource builds a source; nothing runs until Start.
func NewSource(o Options) *Source { return &Source{opts: o} }

// Start replaces any earlier registration.
func (s *Source) Start(callback func(platform.NetworkPathSnapshot)) {
	s.Stop()
	stop := make(chan struct{})
	nudge := make(chan struct{}, 1)
	var off func()
	if s.opts.Subscribe != nil {
		off = s.opts.Subscribe(func() {
			select {
			case nudge <- struct{}{}:
			default:
			}
		})
	}
	s.mu.Lock()
	s.stop, s.off = stop, off
	s.mu.Unlock()
	go s.run(stop, nudge, callback)
}

func (s *Source) run(stop chan struct{}, nudge chan struct{}, cb func(platform.NetworkPathSnapshot)) {
	last := s.opts.Probe()
	select {
	case <-stop:
		return
	default:
	}
	cb(last)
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
		next := s.opts.Probe()
		select {
		case <-stop:
			return
		default:
		}
		if !next.Equal(last) {
			cb(next)
			last = next
		}
	}
}

// Stop ends the goroutine (it does not wait for a callback in flight) and unsubscribes.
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
