package urlhandler

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/platform/urlhandler/winreg"
)

// Parity tests for the PLAT rows: the NotRegistered text and the registration never writing UserChoice.
// Parity rows: PLAT-057.
func TestStatusTextNotRegistered(t *testing.T) {
	txt, ok := (Status{Kind: NotRegistered}).Text(en)
	if !ok || txt == "" || txt != en.T(i18n.LinksNotOpenedYet) {
		t.Errorf("%q %v", txt, ok)
	}
}

// Parity rows: PLAT-065.
func TestRegisterNeverWritesUserChoice(t *testing.T) {
	reg := &winreg.Memory{}
	if _, err := New(winCfg(platform.ProductionIdentity(), reg)).Register(); err != nil {
		t.Fatal(err)
	}
	if len(reg.Log) == 0 {
		t.Fatal("nothing written")
	}
	for _, l := range reg.Log {
		if strings.Contains(strings.ToLower(l), "userchoice") {
			t.Errorf("UserChoice written: %s", l)
		}
	}
}
