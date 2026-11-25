package kit

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

func TestCopyButtonReportsConfirmsAndGoesBack(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		presses := 0
		tt := stretchView(t, kittest.Options{W: 300, H: 120, ReduceMotion: reduce}, func(c *ui.Context, env theme.Env) {
			if CopyButton(c, CopyButtonProps{Key: "cp", Label: "Copier l'adresse", CopiedLabel: "Adresse copiée"}) {
				presses++
			}
		})
		b, ok := tt.Access("Copier l'adresse")
		if !ok {
			t.Fatal("no copy button")
		}
		clickRect(tt, b.Bounds)
		if presses != 1 {
			t.Fatalf("reduce=%v: %d presses", reduce, presses)
		}
		if _, ok := tt.Access("Adresse copiée"); !ok {
			t.Errorf("reduce=%v: no confirmation after the press", reduce)
		}
		tt.Advance(tokens.CopiedConfirmation - 200*time.Millisecond)
		tt.Frame()
		if _, ok := tt.Access("Adresse copiée"); !ok {
			t.Errorf("reduce=%v: the confirmation went before 1.5 s", reduce)
		}
		tt.Advance(400 * time.Millisecond)
		tt.Frame()
		tt.Frame()
		if _, ok := tt.Access("Copier l'adresse"); !ok {
			t.Errorf("reduce=%v: the button did not go back to its label after 1.5 s", reduce)
		}
		if presses != 1 {
			t.Errorf("reduce=%v: %d presses in all", reduce, presses)
		}
		kittest.AssertAllNamed(t, tt)
	}
}
