package shell_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/uitest"
)

func TestTmpPopupPointer(t *testing.T) {
	for _, mode := range []string{"clickAt", "focus-then-press", "press-frame-release", "inactive-first", "hover-wait"} {
		t.Run(mode, func(t *testing.T) {
			h, a := newH(t, uitest.Options{Lang: "en", W: 480, H: 800, ReduceMotion: true})
			h.Fake.Incoming(20, a, uitest.Bob)
			h.Settle()
			opened := 0
			popup := kittest.New(t, func(c *ui.Context) { h.Win.PopupView(c, func() { opened++ }) }, kittest.Options{W: 380, H: 148, Locale: "en", ReduceMotion: true})
			loc := h.Fake.Localizer()
			answer := loc.Tr(i18n.AnswerCallFrom, i18n.A("name", "Bob Durand"))
			info, ok := popup.Access(answer)
			if !ok {
				t.Fatal("no answer")
			}
			x, y := info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2
			h.Fake.OnUI(mode, func() {
				switch mode {
				case "clickAt":
					popup.ClickAt(x, y)
				case "focus-then-press":
					popup.SetFocused(false)
					popup.SetWindowActive(false)
					popup.Frame()
					popup.Advance(2 * time.Second)
					popup.SetFocused(true)
					popup.Press(x, y)
					popup.Frame()
					popup.Release(x, y)
				case "press-frame-release":
					popup.Press(x, y)
					popup.Frame()
					popup.Advance(80 * time.Millisecond)
					popup.Frame()
					popup.Release(x, y)
				case "inactive-first":
					popup.SetFocused(false)
					popup.Frame()
					popup.Press(x, y)
					popup.Release(x, y)
				case "hover-wait":
					popup.Move(x, y)
					popup.Advance(2 * time.Second)
					popup.Frame()
					popup.Press(x, y)
					popup.Frame()
					popup.Release(x, y)
				}
				popup.Frame()
			})
			t.Logf("mode=%s opened=%d asks=%v", mode, opened, h.Fake.Asked())
		})
	}
}
