package kit

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Probes records geometry of explicitly named controls during an opted-in
// autopilot run. It holds no input values. It belongs to one application window
// and is used only on the UI thread; normal windows leave it nil.
type Probes struct {
	entries        map[string]*probeEntry
	aliases        map[string]string
	epoch, painted uint64
	zoom           float32
	reveal         string
}

type probeEntry struct {
	id                           uint64
	declared, painted            uint64
	bounds                       ui.Rect
	visible, disabled, ambiguous bool
}

// ProbeInfo contains only the last painted rectangle, in native surface DIPs,
// and whether the entire control lies inside its ancestor clips.
type ProbeInfo struct {
	Bounds   ui.Rect
	Visible  bool
	Disabled bool
	ID       uint64
}

type probeScope struct{ active *Probes }

// BeginProbes starts one build pass. The root-local scope keeps instrumentation
// out of other windows, including the incoming popup. With nil no Draw callback
// or recorder is installed on a control.
func BeginProbes(c *ui.Context, p *Probes) {
	s := ui.Local(c.Root(), "dringg-native-probes", func() probeScope { return probeScope{} })
	if s.active != nil && s.active != p {
		s.active.Clear()
	}
	s.active = p
	if p == nil {
		return
	}
	p.epoch++
	p.zoom = c.Zoom()
	if p.zoom <= 0 {
		p.zoom = 1
	}
	if p.entries == nil {
		p.entries = map[string]*probeEntry{}
	}
	if p.aliases == nil {
		p.aliases = map[string]string{}
	} else {
		clear(p.aliases)
	}
	for name, e := range p.entries {
		if e.declared+1 < p.epoch {
			delete(p.entries, name)
		}
	}
	epoch := p.epoch
	c.Root().DrawOver(func(*ui.Painter, ui.Rect) {
		if p.epoch == epoch {
			p.painted = epoch
		}
	})
}

// AliasProbe provides a historical primary-control name without adding another
// drawing callback or rebinding an element. Ambiguous aliases fail closed.
func AliasProbe(c *ui.Context, alias, target string) {
	if alias == "" || target == "" || len(alias) > 128 || len(target) > 128 {
		return
	}
	s := ui.Local(c.Root(), "dringg-native-probes", func() probeScope { return probeScope{} })
	p := s.active
	if p == nil || len(p.aliases) >= 256 {
		return
	}
	if prior, exists := p.aliases[alias]; exists && prior != target {
		p.aliases[alias] = ""
		return
	}
	p.aliases[alias] = target
}

// Probe observes an editing element or button without replacing its identity,
// layout or input handling. Instrumented kit controls do not otherwise use
// DrawOver. Names are stable code identifiers, never user-entered text.
func Probe(c *ui.Context, name string, element ui.Element) ui.Element {
	if name == "" || len(name) > 128 || !element.Valid() {
		return element
	}
	s := ui.Local(c.Root(), "dringg-native-probes", func() probeScope { return probeScope{} })
	p := s.active
	if p == nil {
		return element
	}
	e := p.entries[name]
	if e == nil {
		if len(p.entries) >= 256 {
			return element
		}
		e = &probeEntry{}
		p.entries[name] = e
	}
	if e.declared == p.epoch {
		e.ambiguous = true
		return element // ambiguous names never become input targets
	}
	e.declared, e.ambiguous = p.epoch, false
	if p.reveal == name {
		element.ScrollIntoView()
		p.reveal = ""
	}
	epoch := p.epoch
	return element.DrawOver(func(*ui.Painter, ui.Rect) {
		if p.epoch != epoch {
			return
		}
		e.bounds, e.visible, e.disabled, e.id, e.painted = element.Bounds(), element.InViewAmount(1), element.IsDisabled(), element.ID(), epoch
	})
}

// Frame is the last pass whose paint completed, not merely its last build.
func (p *Probes) Frame() uint64 {
	if p == nil {
		return 0
	}
	return p.painted
}

func (p *Probes) find(name string) *probeEntry {
	if p == nil {
		return nil
	}
	if target, alias := p.aliases[name]; alias {
		if target == "" {
			return nil
		}
		name = target
	}
	if e := p.entries[name]; e != nil {
		return e
	}
	// The historical primary hang-up name is safe only while exactly one
	// explicitly identified hang-up control was painted in this window.
	if name == "hang-up" {
		var found *probeEntry
		for key, e := range p.entries {
			if strings.HasPrefix(key, "hang-up-") && e.declared == p.epoch && e.painted == p.painted && !e.ambiguous {
				if found != nil {
					return nil
				}
				found = e
			}
		}
		return found
	}
	return nil
}

// Lookup reads geometry from the current painted pass. Stale, ambiguous and
// nonfinite rectangles never become input targets. A partly clipped target may
// be requested for reveal, but cannot be clicked yet.
func (p *Probes) Lookup(name string) (ProbeInfo, bool) {
	e := p.find(name)
	if e == nil || p.painted == 0 || p.painted != p.epoch || e.declared != p.epoch || e.painted != p.painted || e.ambiguous {
		return ProbeInfo{}, false
	}
	r := e.bounds
	for _, x := range []float32{r.X, r.Y, r.W, r.H, p.zoom} {
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return ProbeInfo{}, false
		}
	}
	if r.W <= 0 || r.H <= 0 {
		return ProbeInfo{}, false
	}
	z := p.zoom
	return ProbeInfo{Bounds: ui.Rect{X: r.X * z, Y: r.Y * z, W: r.W * z, H: r.H * z}, Visible: e.visible, Disabled: e.disabled, ID: e.id}, true
}

// Reveal requests the control's own ScrollIntoView for the next build. This
// changes only scroll position; activation still goes through native hit testing.
func (p *Probes) Reveal(name string) {
	if p != nil {
		if target, alias := p.aliases[name]; alias {
			name = target
		}
		p.reveal = name
	}
}

// Clear drops recorded geometry after a run or window generation ends.
func (p *Probes) Clear() {
	if p != nil {
		*p = Probes{}
	}
}

// Format makes accidental diagnostics independent of all private UI state.
func (p Probes) Format(s fmt.State, _ rune) {
	_, _ = fmt.Fprintf(s, "Probes{frame:%d controls:%d}", p.painted, len(p.entries))
}
