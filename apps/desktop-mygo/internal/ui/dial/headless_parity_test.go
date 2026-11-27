package dial_test

import (
	"dringgphone/desktop/internal/core/domain"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/uitest"
	"github.com/egoist/mygo/ui"
	"testing"
)

// The no-account onboarding belongs only to a starting/running engine. A
// failed or stopped engine keeps the ordinary number entry surface available.
// Parity rows: UI-064.
func TestNoProfilesWithFailedOrStoppedEngineKeepsDialUI(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		h := uitest.New(t, uitest.Options{Lang: "en", W: 1040, H: 800})
		if stopped {
			h.Fake.Rig.Store.Shutdown()
		} else {
			h.Fake.Rig.Store.FailStart(domain.NewPresentableError("test engine failed", "test failure"))
		}
		h.Fake.Publish()
		h.Settle()
		if _, ok := h.TT.AccessByRole(ui.RoleTextField, uistr.T(h.Fake.Localizer(), uistr.DialPlaceholder)); !ok {
			t.Fatalf("stopped=%v ordinary field missing: %v", stopped, h.TT.Texts())
		}
	}
}
