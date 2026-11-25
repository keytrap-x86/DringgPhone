//go:build windows

package secrets

import (
	"os"
	"testing"
)

// COMPILE-CHECKED ONLY on this machine (never run here). On Windows the real binding must refuse under go test
// before any Win32 call. Empty arguments make a broken guard harmless (invalid parameter).
func TestRealCredentialManagerBindingRefusesUnderGoTest(t *testing.T) {
	if os.Getenv(RealCredentialTestEnv) == "1" {
		t.Skip("the human switch is set")
	}
	w := winCreds{}
	if _, _, err := w.Read(""); err == nil {
		t.Error("Read")
	}
	if err := w.Write(credWrite{}); err == nil {
		t.Error("Write")
	}
	if err := w.Delete(""); err == nil {
		t.Error("Delete")
	}
	if _, _, err := newCredManBackend(w).Get("u", "n"); err == nil {
		t.Error("Get")
	}
}
