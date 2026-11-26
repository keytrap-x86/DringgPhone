package notify

import (
	"testing"

	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
)

// Parity tests for the PLAT rows: the Settings row text per authorisation.
// Parity rows: PLAT-095.
func TestStatusKeyTable(t *testing.T) {
	for a, want := range map[platform.NotificationAuthorization]i18n.Msg{
		platform.AuthAuthorized: i18n.NotificationsOn, platform.AuthDenied: i18n.NotificationsOff, platform.AuthNotDetermined: i18n.Checking,
	} {
		if got, ok := StatusKey(a); !ok || got != want {
			t.Errorf("%v: %v %v", a, got, ok)
		}
	}
	if _, ok := StatusKey(platform.AuthUnavailable); ok {
		t.Error("unavailable has no row")
	}
}
