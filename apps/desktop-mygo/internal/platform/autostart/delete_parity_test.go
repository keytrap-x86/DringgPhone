package autostart

import (
	"errors"
	"strings"
	"testing"

	"dringgphone/desktop/internal/platform/urlhandler/winreg"
)

type refusingDeleteRegistry struct {
	*winreg.Memory
	err       error
	key, name string
}

func (r *refusingDeleteRegistry) DeleteValue(key, name string) error {
	r.key, r.name = key, name
	return r.err
}

// PLAT-079 (controller half): deletion errors, including key context from the
// registry boundary, reach the caller unchanged. The Windows syscall itself
// stays compile-only on this host; Memory separately pins missing-value success.
func TestWindowsAutostartDoesNotSwallowDeleteErrors(t *testing.T) {
	denied := errors.New(`HKCU\Software\Microsoft\Windows\CurrentVersion\Run: synthetic access denied`)
	r := &refusingDeleteRegistry{Memory: &winreg.Memory{}, err: denied}
	id := ident("org.dringg.phone.mygo.autostart.test")
	a := New(Config{GOOS: "windows", Identity: id, Exe: `C:\Dringg\phone.exe`, Registry: r})
	err := a.SetEnabled(false)
	if !errors.Is(err, denied) || !strings.Contains(err.Error(), winreg.RunKey) || r.key != winreg.RunKey || r.name != winreg.RunValueName(id) {
		t.Fatal("delete error or key context was lost")
	}
}
