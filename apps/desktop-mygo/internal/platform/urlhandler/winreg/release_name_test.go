package winreg

import (
	"testing"

	"dringgphone/desktop/internal/core/platform"
)

func TestMyGoReleasePublicNameKeepsWindowsOwnershipSeparate(t *testing.T) {
	release := platform.MyGoReleaseIdentity()
	if got := RunValueName(release); got != "Dringg Phone MyGo" {
		t.Fatalf("release owned value name %q", got)
	}
	values := ProgIDValues(release, `C:\Dringg\DringgPhone.exe`)
	publicName := ""
	for _, value := range values {
		if value.Key == CapabilitiesKey(release) && value.Name == "ApplicationName" {
			publicName = value.Data
		}
	}
	if publicName != "Dringg Phone" {
		t.Errorf("Default Apps display name %q", publicName)
	}
	for _, other := range []platform.AppIdentity{platform.ProductionIdentity(), platform.DevAppIdentity(), platform.MyGoDevIdentity()} {
		if ProgID(release) == ProgID(other) || ProgIDCommandKey(release) == ProgIDCommandKey(other) ||
			CapabilitiesKey(release) == CapabilitiesKey(other) || RunValueName(release) == RunValueName(other) {
			t.Fatalf("release shares Windows ownership with %s", other.AppID())
		}
		otherValues := append(ProgIDValues(other, `C:\Other\other.exe`), AutostartValue(other, `C:\Other\other.exe`))
		releaseValues := append(append([]Value(nil), values...), AutostartValue(release, `C:\Dringg\DringgPhone.exe`))
		for _, a := range releaseValues {
			for _, b := range otherValues {
				if a.Key == b.Key && a.Name == b.Name {
					t.Errorf("release shares registry value %s / %s with %s", a.Key, a.Name, other.AppID())
				}
			}
		}
	}
	if got := RunValueName(platform.ProductionIdentity()); got != "Dringg Phone" {
		t.Errorf("legacy production value name changed: %q", got)
	}
}
