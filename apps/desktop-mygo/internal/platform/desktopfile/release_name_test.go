package desktopfile

import (
	"testing"

	"dringgphone/desktop/internal/core/platform"
)

func TestMyGoReleaseHasPublicNameAndSeparateDesktopOwnership(t *testing.T) {
	release := platform.MyGoReleaseIdentity()
	if got := DisplayName(release); got != "Dringg Phone" {
		t.Errorf("release display name %q", got)
	}
	for _, other := range []platform.AppIdentity{platform.ProductionIdentity(), platform.DevAppIdentity(), platform.MyGoDevIdentity()} {
		if DesktopFileName(release) == DesktopFileName(other) {
			t.Errorf("release shares desktop ownership with %s", other.AppID())
		}
	}
	if got := DisplayName(platform.MyGoDevIdentity()); got != "Dringg Phone ("+platform.MyGoDevAppID+")" {
		t.Errorf("development name changed: %q", got)
	}
}
