package platform

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

func TestMyGoProductionIdentityHasIndependentProductionNamespaces(t *testing.T) {
	my := MyGoProductionIdentity()
	if !my.IsProduction() || my.AppID() != "org.dringg.phone.mygo" || my.DataFolderName() != "DringgPhoneDesktop.org.dringg.phone.mygo" || my.CredentialService() != "org.dringg.phone.mygo.sip" || my.PrefKey("appearance") != "org.dringg.phone.mygo.pref.appearance" || my.LogSubsystem() != my.AppID() {
		t.Fatalf("incorrect MyGo production namespace: %+v / %s", my, my.DataFolderName())
	}
	for name, other := range map[string]AppIdentity{
		"legacy Rust production": ProductionIdentity(), "native macOS": NewAppIdentity(domain.Some("org.dringg.phone")),
		"MyGo Dev": MyGoDevIdentity(), "Rust Dev": DevAppIdentity(), "unbundled": {},
	} {
		if strings.EqualFold(my.DataFolderName(), other.DataFolderName()) || strings.EqualFold(my.CredentialService(), other.CredentialService()) || strings.EqualFold(my.PrefKey("appearance"), other.PrefKey("appearance")) || my.DatabasePath("/temporary") == other.DatabasePath("/temporary") {
			t.Errorf("MyGo production collides with %s", name)
		}
	}
	if ProductionIdentity().DataFolderName() != "DringgPhoneDesktop" || MyGoDevIdentity().IsProduction() {
		t.Fatal("legacy production mapping or MyGo Dev classification changed")
	}
}
