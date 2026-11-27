package tray

import (
	"errors"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
)

func TestMyGoReleaseTrayRequiresReleaseBuild(t *testing.T) {
	for _, raw := range []string{platform.MyGoReleaseAppID, "ORG.DRINGG.PHONE.MYGO", "Org.Dringg.Phone.MyGo"} {
		identity := platform.NewAppIdentity(domain.Some(raw))
		if _, err := newMyGoSurface(identity, "windows", false); !errors.Is(err, ErrProductionTrayID) {
			t.Errorf("development accepted release tray identity %q: %v", raw, err)
		}
		tray, err := newMyGoSurface(identity, "windows", true)
		if err != nil || tray.ID() != identity.AppID()+TrayIDSuffix {
			t.Errorf("release rejected its isolated tray identity %q: %v", raw, err)
		}
	}
}
