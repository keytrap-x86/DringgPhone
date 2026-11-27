package uitest

import (
	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/realtime"
	"dringgphone/desktop/internal/ui/shell"
)

// WindowStates are the destinations History, Contacts and Settings (General, Accounts, Audio) in the main window as the application
// mounts it: the shell around them (title bar, status chip, navigation, call bar) and the destination in the layout of the width.
// Their names start with "mounted-": the screenshots the packages draw on their own carry the destination's name alone.
var WindowStates = []State{
	{Name: "mounted-history", Mounted: true, TextHeavy: true,
		Setup: func(h *Harness) {
			Office(h)
			h.Fake.Advance(1741780800 - 1000) // 2025-03-12 12:00 UTC: the day groups read as a real day, not as 1970
			h.Fake.Rig.Engine.SetHistory([]domain.HistoryEntry{
				{ID: 1, Direction: domain.DirectionIncoming, Missed: true, StartedAt: ago(h, 25*60), RemoteURI: "sip:+33123456789@sip.example.org", RemoteDisplay: "Alicia Keys", AccountLabel: "alice@sip.example.org"},
				{ID: 2, Direction: domain.DirectionOutgoing, Answered: true, StartedAt: ago(h, 3*3600), RemoteURI: "sip:710@sip.example.org", RemoteDisplay: "Carl Dupont", DurationSecs: 134, Srtp: true, AccountLabel: "alice@sip.example.org"},
				{ID: 3, Direction: domain.DirectionIncoming, Answered: true, StartedAt: ago(h, 5*3600), RemoteURI: "sip:602@sip.example.org", RemoteDisplay: "Alice Martin", DurationSecs: 61, Srtp: true, AccountLabel: "alice@sip.example.org"},
				{ID: 4, Direction: domain.DirectionOutgoing, StartedAt: ago(h, 30*3600), RemoteURI: "sip:555@sip.example.org", RemoteDisplay: "Standard", AccountLabel: "alice@sip.example.org"},
				{ID: 5, Direction: domain.DirectionIncoming, Missed: true, StartedAt: ago(h, 31*3600), RemoteURI: "sip:+33456789012@sip.example.org", RemoteDisplay: "Bob Durand", AccountLabel: "alice@sip.example.org"},
			})
		},
		Act: func(h *Harness) { h.Win.Go(shell.DestHistory) }},
	{Name: "mounted-contacts", Mounted: true, TextHeavy: true,
		Setup: func(h *Harness) {
			Office(h)
			h.Fake.SetContacts(
				contacts.ContactDraft{Name: "Alice Martin", Address: "602", Email: "alice.martin@example.org", Notes: "Reception desk, floor 2."},
				contacts.ContactDraft{Name: "Alina Roy", Address: "710"},
				contacts.ContactDraft{Name: "Amélie Lefèvre-Hautmont", Address: "sip:amelie.lefevre-hautmont@sip.example-company.org"},
				contacts.ContactDraft{Name: "Bob Durand", Address: "sip:b@sip.example.org", Email: "bob@example.org"},
				contacts.ContactDraft{Name: "Carl Dupont", Address: "+33611223344"},
				contacts.ContactDraft{Name: "Élodie Faure", Address: "1003"})
		},
		Act: func(h *Harness) {
			h.Win.Go(shell.DestContacts)
			h.Settle()
			h.Click("Alice Martin, 602")
		}},
	{Name: "mounted-settings-general", Mounted: true, TextHeavy: true,
		Setup: func(h *Harness) { Office(h) },
		Act: func(h *Harness) {
			h.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneGeneral)})
		}},
	{Name: "mounted-settings-accounts", Mounted: true, TextHeavy: true,
		Setup: func(h *Harness) {
			a, id := h.Fake.AddAccount("Office", "alice", "sip.example.org")
			h.Fake.Register(a)
			b, _ := h.Fake.AddAccount("Home", "bob", "sip.home.example")
			h.Fake.RegistrationFailed(b, 403, "Forbidden")
			h.Fake.Realtime = realtime.View{Enrolled: true, Connected: true, InstallationID: domain.Some("mine"),
				Links: []realtime.Link{{ID: "h1", ClientAccountID: id.String(), Label: "Office"}},
				Observation: domain.Some(realtime.Observation{Accounts: []realtime.Account{{AccountID: "h1",
					Master: domain.Some(realtime.Master{InstallationID: "mine", Name: "This computer", Kind: "desktop"})}}})}
			h.Fake.Publish()
		},
		Act: func(h *Harness) {
			h.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAccounts)})
		}},
	{Name: "mounted-settings-audio", Mounted: true, TextHeavy: true,
		Setup: func(h *Harness) {
			Office(h)
			h.Fake.Rig.Engine.SetDevices([]domain.AudioDevice{
				{ID: 0, Name: "Built-in Mic", Driver: "CoreAudio", InputChannels: 1, IsDefaultInput: true},
				{ID: 1, Name: "USB Mic", Driver: "CoreAudio", InputChannels: 1},
				{ID: 2, Name: "Built-in Speakers", Driver: "CoreAudio", OutputChannels: 2, IsDefaultOutput: true},
				{ID: 3, Name: "Headset", Driver: "CoreAudio", InputChannels: 1, OutputChannels: 2},
			})
			h.M.Core.Audio.Reload(h.Fake.Rig.Store, false)
		},
		Act: func(h *Harness) {
			h.Win.OpenSettings(present.NavigationRequest{Kind: present.NavOpenSettings, Pane: domain.Some(present.SettingsPaneAudio)})
		}},
}
