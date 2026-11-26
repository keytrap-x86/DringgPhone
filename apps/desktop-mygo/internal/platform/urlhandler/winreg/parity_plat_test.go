package winreg

import (
	"testing"

	"dringgphone/desktop/internal/core/platform"
)

// Parity tests for the PLAT rows: every capabilities value of the registered application.
// Parity rows: PLAT-061.
func TestCapabilitiesValuesExact(t *testing.T) {
	id := platform.ProductionIdentity()
	vals := ProgIDValues(id, `C:\x.exe`)
	caps := CapabilitiesKey(id)
	if caps != `Software\DringgPhoneDesktop\Capabilities` {
		t.Fatal(caps)
	}
	get := func(key, name string) string {
		for _, v := range vals {
			if v.Key == key && v.Name == name {
				return v.Data
			}
		}
		return "<missing>"
	}
	if get(caps, "ApplicationName") != "Dringg Phone" || get(caps, "ApplicationDescription") != "SIP softphone" {
		t.Error("name or description")
	}
	for _, s := range []string{"sip", "sips", "tel"} {
		if get(caps+`\URLAssociations`, s) != ProgID(id) {
			t.Errorf("association %s", s)
		}
	}
	if get(`Software\RegisteredApplications`, "Dringg Phone") != caps {
		t.Error("registered applications")
	}
}
