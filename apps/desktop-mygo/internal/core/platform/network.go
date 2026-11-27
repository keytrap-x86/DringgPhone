package platform

import (
	"maps"
	"sort"
	"strconv"
	"sync"

	"dringgphone/desktop/internal/core/domain"
)

// NetworkStatus tells whether the machine has a usable network path, as far as the OS reports it. The zero value is
// Online (the app assumes a path until told otherwise).
type NetworkStatus int

// NetworkStatus values.
const (
	NetworkOnline NetworkStatus = iota
	NetworkOffline
)

// String is "Online" or "Offline"; an out-of-range value is "NetworkStatus(n)", never silently "Online".
func (s NetworkStatus) String() string {
	switch s {
	case NetworkOnline:
		return "Online"
	case NetworkOffline:
		return "Offline"
	}
	return "NetworkStatus(" + strconv.Itoa(int(s)) + ")"
}

// InterfaceKind is the kind of the preferred interface of a path.
type InterfaceKind int

// InterfaceKind values.
const (
	InterfaceWifi InterfaceKind = iota
	InterfaceWired
	InterfaceCellular
	InterfaceLoopback
	InterfaceOther
)

// NetworkPathSnapshot holds the parts of a network path the app cares about. Interface NAMES are used only to compare
// two snapshots and are never logged. No addresses, no SSIDs. A plain value; copy it before mutating the set.
type NetworkPathSnapshot struct {
	Satisfied bool
	// Primary is the preferred interface kind, when known.
	Primary domain.Option[InterfaceKind]
	// InterfaceNames is a set (Rust `BTreeSet`): the keys are the names; see SortedInterfaceNames for the ordered view.
	InterfaceNames map[string]struct{}
	SupportsIPv4   bool
	SupportsIPv6   bool
}

// NewNetworkPathSnapshot is a snapshot with no primary interface, no names and both IP families supported.
func NewNetworkPathSnapshot(satisfied bool) NetworkPathSnapshot {
	return NetworkPathSnapshot{
		Satisfied:      satisfied,
		InterfaceNames: map[string]struct{}{},
		SupportsIPv4:   true,
		SupportsIPv6:   true,
	}
}

// Status is Online when the path is satisfied, Offline otherwise.
func (s NetworkPathSnapshot) Status() NetworkStatus {
	if s.Satisfied {
		return NetworkOnline
	}
	return NetworkOffline
}

// Equal compares two snapshots field by field (Rust `PartialEq`; the struct itself is not comparable with == because
// of the name set). An empty and a nil name set are equal.
func (s NetworkPathSnapshot) Equal(o NetworkPathSnapshot) bool {
	return s.Satisfied == o.Satisfied && s.Primary == o.Primary && s.SupportsIPv4 == o.SupportsIPv4 &&
		s.SupportsIPv6 == o.SupportsIPv6 && maps.Equal(s.InterfaceNames, o.InterfaceNames)
}

// SortedInterfaceNames lists the interface names in ascending order (the iteration order of a Rust BTreeSet).
func (s NetworkPathSnapshot) SortedInterfaceNames() []string {
	names := make([]string, 0, len(s.InterfaceNames))
	for n := range s.InterfaceNames {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// NetworkPathSource is the OS source of path updates (NetworkManager D-Bus / `INetworkListManager` / ...). Callbacks may
// arrive on any goroutine; implementations must be safe for concurrent use.
type NetworkPathSource interface {
	Start(callback func(NetworkPathSnapshot))
	Stop()
}

// WakeSource is the OS source of "the machine woke from sleep" notifications. Safe for concurrent use.
type WakeSource interface {
	Start(callback func())
	Stop()
}

// FakeNetworkPathSource is the fake path source: tests call Emit. Safe for concurrent use; the zero value is ready.
type FakeNetworkPathSource struct {
	mu sync.Mutex
	cb func(NetworkPathSnapshot)
}

// NewFakeNetworkPathSource returns a stopped fake.
func NewFakeNetworkPathSource() *FakeNetworkPathSource { return &FakeNetworkPathSource{} }

// Emit delivers s to the registered callback, if any (with the lock held, as in Rust).
func (f *FakeNetworkPathSource) Emit(s NetworkPathSnapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cb != nil {
		f.cb(s)
	}
}

// IsStarted reports whether a callback is registered.
func (f *FakeNetworkPathSource) IsStarted() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cb != nil
}

// Start registers the callback (replacing any earlier one).
func (f *FakeNetworkPathSource) Start(callback func(NetworkPathSnapshot)) {
	f.mu.Lock()
	f.cb = callback
	f.mu.Unlock()
}

// Stop drops the callback.
func (f *FakeNetworkPathSource) Stop() {
	f.mu.Lock()
	f.cb = nil
	f.mu.Unlock()
}

// FakeWakeSource is the fake wake source: tests call Fire. Safe for concurrent use; the zero value is ready.
type FakeWakeSource struct {
	mu sync.Mutex
	cb func()
}

// NewFakeWakeSource returns a stopped fake.
func NewFakeWakeSource() *FakeWakeSource { return &FakeWakeSource{} }

// Fire calls the registered callback, if any (with the lock held, as in Rust).
func (f *FakeWakeSource) Fire() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cb != nil {
		f.cb()
	}
}

// IsStarted reports whether a callback is registered.
func (f *FakeWakeSource) IsStarted() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cb != nil
}

// Start registers the callback (replacing any earlier one).
func (f *FakeWakeSource) Start(callback func()) {
	f.mu.Lock()
	f.cb = callback
	f.mu.Unlock()
}

// Stop drops the callback.
func (f *FakeWakeSource) Stop() {
	f.mu.Lock()
	f.cb = nil
	f.mu.Unlock()
}
