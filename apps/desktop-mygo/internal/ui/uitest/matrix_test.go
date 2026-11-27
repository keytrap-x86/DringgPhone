package uitest

import (
	"fmt"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
)

type shot struct {
	dark  bool
	lang  string
	width int
	// height is the window height, 0 for the default 800; a shot of another height carries it in its name (-320x480).
	height int
}

func (s shot) h() int {
	if s.height == 0 {
		return 800
	}
	return s.height
}

func (s shot) name(state string) string {
	theme := "light"
	if s.dark {
		theme = "dark"
	}
	size := fmt.Sprint(s.width)
	if s.height != 0 {
		size = fmt.Sprintf("%dx%d", s.width, s.height)
	}
	return fmt.Sprintf("screen-%s-%s-%s-%s", state, theme, s.lang, size)
}

// mandatory is the subset the screens lot must always draw: every state in French, light, at 360 and 1040, dark at 760, and the
// text-heavy states in English at 480.
func mandatory(s State) []shot {
	if s.Mounted {
		return windowShots()
	}
	out := []shot{{false, "fr", 360, 0}, {false, "fr", 1040, 0}, {true, "fr", 760, 0}}
	if s.TextHeavy {
		out = append(out, shot{false, "en", 480, 0})
	}
	for _, e := range s.Extra {
		out = append(out, shot{false, "fr", e[0], e[1]})
	}
	return out
}

// windowShots are the shots of a mounted-window state: both themes, both languages, the widths of the three layouts.
func windowShots() []shot {
	var out []shot
	for _, dark := range []bool{false, true} {
		for _, lang := range []string{"fr", "en"} {
			for _, w := range []int{360, 760, 1040} {
				out = append(out, shot{dark, lang, w, 0})
			}
		}
	}
	return out
}

// newFor builds the harness a state is drawn in.
func newFor(t testing.TB, st State, sh shot) *Harness {
	o := Options{W: sh.width, H: sh.h(), Lang: sh.lang, Dark: sh.dark}
	if st.Mounted {
		return NewMounted(t, o)
	}
	return New(t, o)
}

// allStates is every state of the matrix.
func allStates() []State {
	return append(append(append([]State{}, States...), MoreStates...), WindowStates...)
}

// full is every combination: both themes, both languages, the four reference widths.
func full() []shot {
	var out []shot
	for _, dark := range []bool{false, true} {
		for _, lang := range []string{"fr", "en"} {
			for _, w := range []int{360, 480, 760, 1040} {
				out = append(out, shot{dark, lang, w, 0})
			}
		}
	}
	return out
}

// TestScreenshotMatrix draws the states and writes the PNGs when DRINGGPHONE_SNAPSHOTS is set (screen-<state>-<theme>-<lang>-
// <width>.png). With DRINGGPHONE_SNAPSHOTS_FULL=1 every combination is drawn, otherwise the mandatory subset. Every image is
// also audited for unnamed controls.
// Parity rows: UI-251.
func TestScreenshotMatrix(t *testing.T) {
	all := os.Getenv("DRINGGPHONE_SNAPSHOTS_FULL") != ""
	for _, st := range allStates() {
		shots := mandatory(st)
		if all {
			shots = full()
		}
		for _, sh := range shots {
			t.Run(sh.name(st.Name), func(t *testing.T) {
				h := newFor(t, st, sh)
				st.Apply(h)
				kittest.Snapshot(t, h.TT, sh.name(st.Name))
				kittest.AssertAllNamed(t, h.TT)
			})
		}
	}
}

func overlap(a, b ui.Rect) float32 {
	w := min(a.X+a.W, b.X+b.W) - max(a.X, b.X)
	h := min(a.Y+a.H, b.Y+b.H) - max(a.Y, b.Y)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

// TestNarrowWindowsDoNotOverflowOrOverlap draws every state at the minimum width and at 360 in both languages: no named control
// leaves the window to the right and no two buttons cover each other (UI-254, UI-255: the French labels fit at 320).
func TestNarrowWindowsDoNotOverflowOrOverlap(t *testing.T) {
	for _, st := range allStates() {
		for _, lang := range []string{"fr", "en"} {
			for _, w := range []int{320, 360} {
				t.Run(fmt.Sprintf("%s-%s-%d", st.Name, lang, w), func(t *testing.T) {
					h := newFor(t, st, shot{lang: lang, width: w, height: 700})
					st.Apply(h)
					if v, bar := h.Calls.CompactScrollViewport(), h.Calls.CompactPinnedBarBounds(); v.H > 0 && bar.H > 0 && v.Y+v.H > bar.Y+0.5 {
						t.Errorf("the scrolling body overlaps its pinned bar: viewport %+v, bar %+v", v, bar)
					}
					var buttons []ui.AccessInfo
					for _, a := range h.TT.AccessAll() {
						b := a.Bounds
						if b.W <= 0 || b.H <= 0 || a.Offscreen {
							continue
						}
						if b.X < -0.5 || b.X+b.W > float32(w)+0.5 {
							// a scrolled or clipped container is the toolkit's; a control that sticks out is ours
							if a.Role == ui.RoleButton || a.Role == ui.RoleTextField {
								t.Errorf("%q (%v) leaves the %d wide window: %+v", a.Name, a.Role, w, b)
							}
						}
						if a.Role == ui.RoleButton && a.Focusable && !a.Disabled {
							// AccessInfo.Bounds in MyGo v0.10.0 is the transformed element box (transform.go:accessBounds),
							// without its scroll ancestor's clipping. A row crossing the compact viewport's bottom is painted
							// only above the pinned call bar; compare that painted part, while auditing the fixed bar unchanged.
							if v := h.Calls.CompactScrollViewport(); v.W > 0 && b.Y >= v.Y-0.5 && b.Y < v.Y+v.H-0.5 && b.Y+b.H > v.Y+v.H {
								a.Bounds.H = v.Y + v.H - b.Y
							}
							buttons = append(buttons, a)
						}
					}
					for i := range buttons {
						for j := i + 1; j < len(buttons); j++ {
							bi, bj := buttons[i].Bounds, buttons[j].Bounds
							if bi == bj {
								continue
							}
							if ov := overlap(bi, bj); ov > 4 && ov < 0.98*min(bi.W*bi.H, bj.W*bj.H) {
								t.Errorf("%q and %q overlap by %.0f: %+v %+v", buttons[i].Name, buttons[j].Name, ov, bi, bj)
							}
						}
					}
				})
			}
		}
	}
}
