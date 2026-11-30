package shell_test

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/ui/uitest"
)

func TestZZProbe(t *testing.T) {
	type sc struct {
		name string
		do   func(p *ui.Tester, x, y float32)
	}
	for _, s := range []sc{
		{"plain", func(p *ui.Tester, x, y float32) { p.ClickAt(x, y) }},
		{"hover-tooltip", func(p *ui.Tester, x, y float32) {
			p.Move(x, y)
			p.Frame()
			p.Advance(2 * time.Second)
			p.Frame()
			t.Logf("texts after hover: %v", p.Texts())
			p.ClickAt(x, y)
		}},
		{"blur-mid-press", func(p *ui.Tester, x, y float32) {
			p.Press(x, y)
			p.Frame()
			p.SetFocused(false)
			p.Frame()
			p.Release(x, y)
		}},
		{"focus-then-click", func(p *ui.Tester, x, y float32) {
			p.SetFocused(false)
			p.Frame()
			p.SetFocused(true)
			p.Press(x, y)
			p.Release(x, y)
		}},
		{"inactive-click", func(p *ui.Tester, x, y float32) {
			p.SetFocused(false)
			p.SetWindowActive(false)
			p.Frame()
			p.ClickAt(x, y)
		}},
		{"press-frame-release", func(p *ui.Tester, x, y float32) {
			p.Press(x, y)
			p.Frame()
			p.Advance(100 * time.Millisecond)
			p.Frame()
			p.Release(x, y)
		}},
	} {
		t.Run(s.name, func(t *testing.T) {
			h, a := newH(t, uitest.Options{Lang: "en", W: 480, H: 800, ReduceMotion: true})
			h.Fake.Incoming(20, a, uitest.Bob)
			h.Settle()
			opened := 0
			popup := kittest.New(t, func(c *ui.Context) { h.Win.PopupView(c, func() { opened++ }) }, kittest.Options{W: 380, H: 148, Locale: "en", ReduceMotion: true})
			answer := h.Fake.Localizer().Tr(i18n.AnswerCallFrom, i18n.A("name", "Bob Durand"))
			info, ok := popup.Access(answer)
			if !ok {
				t.Fatal("no answer")
			}
			x, y := info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2
			h.Fake.OnUI("probe", func() {
				s.do(popup, x, y)
				popup.Frame()
			})
			t.Logf("%s: opened=%d asks=%v", s.name, opened, h.Fake.Asked())
		})
	}
}
