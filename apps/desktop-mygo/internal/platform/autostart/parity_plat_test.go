package autostart

import (
	"testing"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/urlhandler/winreg"
)

// Parity tests for the PLAT rows: the Run value's target is never compared, and the caption of Disabled.
// Parity rows: PLAT-078.
func TestWindowsStateIgnoresWhereTheRunValuePoints(t *testing.T) {
	reg := &winreg.Memory{}
	reg.WriteString(winreg.RunKey, "Dringg Phone (org.dringg.phone.mygo.dev)", `"D:\elsewhere\other.exe" "--start-in-tray"`)
	if got := winAutostart(reg, ident(platform.MyGoDevAppID)).State(); got != Enabled {
		t.Errorf("a Run entry pointing elsewhere reads %v", got)
	}
}

// Parity rows: PLAT-082.
func TestDisabledCaptionEqualsEnabledCaption(t *testing.T) {
	en := i18n.NewLocalizer(nil)
	a, ok1 := Enabled.Caption(en)
	b, ok2 := Disabled.Caption(en)
	if !ok1 || !ok2 || a != b || a == "" {
		t.Errorf("%q %v / %q %v", a, ok1, b, ok2)
	}
}
