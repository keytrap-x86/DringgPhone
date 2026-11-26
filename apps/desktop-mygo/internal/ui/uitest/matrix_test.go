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
}

func (s shot) name(state string) string {
	theme := "light"
	if s.dark {
		theme = "dark"
	}
	return fmt.Sprintf("screen-%s-%s-%s-%d", state, theme, s.lang, s.width)
}

// mandatory is the subset the screens lot must always draw: every state in French, light, at 360 and 1040, dark at 760, and the
// text-heavy states in English at 480.
func mandatory(s State) []shot {
	out := []shot{{false, "fr", 360}, {false, "fr", 1040}, {true, "fr", 760}}
	if s.TextHeavy {
		out = append(out, shot{false, "en", 480})
	}
	return out
}

// full is every combination: both themes, both languages, the four reference widths.
func full() []shot {
	var out []shot
	for _, dark := range []bool{false, true} {
		for _, lang := range []string{"fr", "en"} {
			for _, w := range []int{360, 480, 760, 1040} {
				out = append(out, shot{dark, lang, w})
			}
		}
	}
	return out
}

// TestScreenshotMatrix draws the states and writes the PNGs when DRINGGPHONE_SNAPSHOTS is set (screen-<state>-<theme>-<lang>-
// <width>.png). With DRINGGPHONE_SNAPSHOTS_FULL=1 every combination is drawn, otherwise the mandatory subset. Every image is
// also audited for unnamed controls.
func TestScreenshotMatrix(t *testing.T) {
	all := os.Getenv("DRINGGPHONE_SNAPSHOTS_FULL") != ""
	for _, st := range States {
		shots := mandatory(st)
		if all {
			shots = full()
		}
		for _, sh := range shots {
			t.Run(sh.name(st.Name), func(t *testing.T) {
				h := New(t, Options{W: sh.width, H: 800, Lang: sh.lang, Dark: sh.dark})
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
// leaves the window to the right and no two buttons cover each other (UI-254..256: the French labels fit at 320).
func TestNarrowWindowsDoNotOverflowOrOverlap(t *testing.T) {
	for _, st := range States {
		for _, lang := range []string{"fr", "en"} {
			for _, w := range []int{320, 360} {
				t.Run(fmt.Sprintf("%s-%s-%d", st.Name, lang, w), func(t *testing.T) {
					h := New(t, Options{W: w, H: 700, Lang: lang})
					st.Apply(h)
					var buttons []ui.AccessInfo
					for _, a := range h.TT.AccessAll() {
						b := a.Bounds
						if b.W <= 0 || b.H <= 0 {
							continue
						}
						if b.X < -0.5 || b.X+b.W > float32(w)+0.5 {
							// a scrolled or clipped container is the toolkit's; a control that sticks out is ours
							if a.Role == ui.RoleButton || a.Role == ui.RoleTextField {
								t.Errorf("%q (%v) leaves the %d wide window: %+v", a.Name, a.Role, w, b)
							}
						}
						if a.Role == ui.RoleButton && a.Focusable && !a.Disabled {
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
