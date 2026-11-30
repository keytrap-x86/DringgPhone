package tokens

import (
	"fmt"
	"sync"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/design"
)

// Font family names registered with MyGo; FontSans and FontMono list them
// first.
const (
	FamilyGeist     = "Geist"
	FamilyGeistMono = "Geist Mono"
)

var fontFiles = []struct{ path, family string }{
	{"fonts/geist-latin.ttf", FamilyGeist},
	{"fonts/geist-mono-latin.ttf", FamilyGeistMono},
}

var (
	fontsOnce sync.Once
	fontsErr  error
)

// RegisterFonts registers the Geist and Geist Mono files that
// design bundles (variable fonts, weights 100 to 900, Latin subset
// with French) under their family names. It is safe to call more than once
// and from any goroutine; call it before the first window is created, and in
// tests that render text.
//
// The files are the design system's own embedded copy, never a local one.
// MyGo picks the weight from the variable axis; see Weight in typography.go
// for how 450, 550 and 650 are rounded.
func RegisterFonts() error {
	fontsOnce.Do(func() {
		for _, f := range fontFiles {
			data, err := design.Assets.ReadFile(f.path)
			if err != nil {
				fontsErr = fmt.Errorf("read %s: %w", f.path, err)
				return
			}
			if err := ui.RegisterFont(data, f.family); err != nil {
				fontsErr = fmt.Errorf("register %s: %w", f.family, err)
				return
			}
		}
	})
	return fontsErr
}
