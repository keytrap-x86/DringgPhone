package intents_test

// Tests that are NOT ports of Rust tests: the same paths as the ports, run with a French Localizer through the real
// presentation rules and storage. Expected texts come from the i18n table (TrIn/TnIn on the French language), so a
// message that is not translated, or a seam that ignores the store's Localizer, fails here.

import (
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	. "dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/wiring"
)

func frLang() *i18n.Language { return i18n.LanguageFor("fr") }

func frRig() *Rig { return wiring.NewRigIn(i18n.NewLocalizer(frLang())) }

// fr is the French text of a message; it must differ from the English one (otherwise the test proves nothing).
func fr(t *testing.T, m i18n.Msg, args ...i18n.Arg) string {
	t.Helper()
	got := i18n.TrIn(frLang(), m, args...)
	if got == i18n.TrIn(i18n.English(), m, args...) {
		t.Fatalf("message %v has the same text in English and French: %q", m, got)
	}
	return got
}

func TestFrenchPlaceCallDisabledReasons(t *testing.T) {
	r := frRig()
	none := domain.None[domain.UUID]()
	_, err := r.Store.PlaceCall("600", none)
	assertEq(t, assertErr(t, err, "no account").Detail, fr(t, i18n.AddAccountFirst), "no account")
	_ = r.Store.SaveAccount(storedAcc(1, "1003"), domain.None[string]())
	_, err = r.Store.PlaceCall("600", none)
	assertEq(t, assertErr(t, err, "not registered").Detail, fr(t, i18n.NoAccountRegistered), "not registered")
	registered(r, 1)
	_, err = r.Store.PlaceCall("  ", none)
	assertEq(t, assertErr(t, err, "empty").Detail, fr(t, i18n.EnterNumberOrAddress), "empty")
	for i := int32(0); i < 4; i++ {
		r.Send(callEv(20+i, domain.CallRinging, domain.DirectionOutgoing, "sip:x", 0))
	}
	_, err = r.Store.PlaceCall("600", none)
	assertEq(t, assertErr(t, err, "limit").Detail, fr(t, i18n.MaxCallsReached, i18n.A("max", 4)), "limit")
	assertTrue(t, strings.Contains(assertErr(t, err, "limit").Detail, "4"), "the limit is in the text")

	// The engine-not-running reasons, from an unstarted store.
	u := wiring.NewUnstartedRigIn(i18n.NewLocalizer(frLang()))
	_, err = u.Store.PlaceCall("600", none)
	assertEq(t, assertErr(t, err, "starting").Detail, fr(t, i18n.EngineIsStarting), "engine starting")

	// The dial pad model asks the same rules.
	r2 := frRig()
	_ = r2.Store.SaveAccount(storedAcc(1, "1003"), domain.None[string]())
	registered(r2, 1)
	m := NewDialPadModel(r2.Store)
	assertEq(t, m.DisabledReason(r2.Store.State()), domain.Some(fr(t, i18n.EnterNumberOrAddress)), "dial pad empty")
}

func TestFrenchTransferSheet(t *testing.T) {
	r := frRig()
	r.Send(callEv(10, domain.CallActive, domain.DirectionOutgoing, "sip:600@x", 200))
	m := NewTransferSheetModel(r.Store, 10, "600")
	assertEq(t, m.DisabledReason(r.Store.State()), domain.Some(fr(t, i18n.EnterNumberOrAddress)), "empty")
	m.Destination = "601"
	r.Send(trEv(domain.TransferRequested, 0, ""))
	assertEq(t, m.DisabledReason(r.Store.State()), domain.Some(fr(t, i18n.TransferAlreadyInProgress)), "in progress")
	r.Send(callEv(10, domain.CallEnded, domain.DirectionOutgoing, "sip:600@x", 200))
	assertEq(t, m.DisabledReason(r.Store.State()), domain.Some(fr(t, i18n.CallNoLongerActive)), "ended")
}

func TestFrenchTransferFailureCardAndContactPlural(t *testing.T) {
	r := frRig()
	r.Send(callEv(10, domain.CallActive, domain.DirectionOutgoing, "sip:600@x", 200))
	r.Send(trEv(domain.TransferFailed, 400, "Bad Request"))
	c := r.Store.State().Calls[10]
	got := present.MakeCallCardPresentation(r.Store.Localizer(), c, domain.None[string]()).Transfer.Unwrap().Text
	assertTrue(t, got != "Transfer failed (400 Bad Request)" && strings.Contains(got, "400"), "the card text is French: "+got)

	book := transferBook()
	people := GroupTransferContacts(book, book, 1000)
	assertEq(t, people[0].Label(r.Store.Localizer(), wiring.Rules{}),
		i18n.TnIn(frLang(), i18n.TransferContactNumbers, 2, i18n.A("name", "Alice Martin")), "plural label: other")
	// The singular and plural forms of the French table differ in the count text.
	one := i18n.TnIn(frLang(), i18n.TransferContactNumbers, 1, i18n.A("name", "Alice Martin"))
	other := i18n.TnIn(frLang(), i18n.TransferContactNumbers, 2, i18n.A("name", "Alice Martin"))
	assertTrue(t, one != other, "French plural forms differ")
}

func TestFrenchQuitPluralTexts(t *testing.T) {
	loc := i18n.NewLocalizer(frLang())
	for _, n := range []int{1, 2, 3} {
		msg, button := present.QuitConfirmation(loc, n)
		assertEq(t, msg, i18n.TnIn(frLang(), i18n.QuitConfirmation, uint64(n)), "quit message")
		assertEq(t, button, i18n.TrIn(frLang(), i18n.EndCallsAndQuit), "quit button")
	}
	m1, _ := present.QuitConfirmation(loc, 1)
	m2, _ := present.QuitConfirmation(loc, 2)
	assertTrue(t, m1 != m2, "singular and plural quit texts differ in French")
	en1, _ := present.QuitConfirmation(i18n.Localizer{}, 1)
	assertTrue(t, m1 != en1, "French differs from English")
}

func TestFrenchHistoryCallBackAndRows(t *testing.T) {
	r := frRig()
	r.Engine.SetHistory([]domain.HistoryEntry{historyEntry(1)})
	m := NewHistoryModel()
	m.Reload(r.Store)
	_ = r.Store.SaveAccount(storedAcc(1, "work"), domain.None[string]())
	_ = r.Store.SaveAccount(storedAcc(2, "home"), domain.None[string]())
	registered(r, 1)
	entry := historyEntry(1)
	assertEq(t, m.CallBackDisabledReason(r.Store, entry), domain.None[string](), "callable")
	// Not registered account of the entry: the detail names the account, in French.
	entry.AccountUUID = domain.Some(uuid(2))
	assertTrue(t, m.CallBack(r.Store, entry).IsNone(), "no silent switch")
	e := m.Error().Unwrap()
	assertEq(t, e.Title, domain.FailedTitle(r.Store.Localizer(), i18n.ActionCallBack), "title")
	assertTrue(t, e.Title != domain.FailedTitle(i18n.Localizer{}, i18n.ActionCallBack), "French title")
	assertEq(t, e.Detail, fr(t, i18n.AccountNotRegistered, i18n.A("account", "home@pbx")), "detail")
	m.DismissError()
	entry.RemoteURI = ""
	entry.AccountUUID = domain.None[domain.UUID]()
	m.CallBack(r.Store, entry)
	assertEq(t, m.Error().Unwrap().Detail, fr(t, i18n.EnterNumberOrAddress), "empty destination")

	// Rows through the real presentation function with the same Localizer.
	rows := HistoryRows(m, present.TimeContext{Now: domain.TimestampFromSecs(1_600_000_100)}, wiring.HistoryRow(r.Store.Localizer()))
	assertEq(t, len(rows), 1, "one row")
	assertEq(t, rows[0].Label, fr(t, i18n.HistoryOutgoing), "row label")
	assertTrue(t, rows[0].CanCallBack, "row can call back")
}

func TestFrenchAccountSaveErrors(t *testing.T) {
	r := frRig()
	r.Engine.FailOp("saveAccount", engineErr(8, "disk I/O error"))
	e := assertErr(t, r.Store.SaveAccount(storedAcc(1, "u"), domain.None[string]()), "save")
	assertEq(t, e.Title, domain.FailedTitle(i18n.NewLocalizer(frLang()), i18n.ActionSaveAccount), "title")
	assertTrue(t, e.Title != "Save account failed", "French title: "+e.Title)
	assertTrue(t, strings.Contains(e.Detail, "disk I/O error"), "core detail kept")

	// A storage load failure is reported with French issue texts.
	u := wiring.NewUnstartedRigIn(i18n.NewLocalizer(frLang()))
	u.Engine.FailOp("savedAccounts", engineErr(8, "disk I/O error"))
	u.Store.Start()
	issues := u.Store.Meta().StorageIssues
	assertEq(t, len(issues), 1, "one issue")
	assertEq(t, issues[0].Title, fr(t, i18n.SavedAccountsNotRead), "issue title")
}

func TestFrenchAudioChoices(t *testing.T) {
	r := frRig()
	r.Engine.SetDevices(slicesClone2(devices()))
	wiring.Audio{}.SavePreference(AudioPreference{Input: headsetKey()}, r.Prefs, r.Store.Identity())
	r.Store.Start()
	m := NewAudioDeviceModel(r.Store, wiring.Audio{})
	m.EngineStarted(r.Store)
	choices := m.InputChoices()
	last := choices[len(choices)-1]
	assertEq(t, last.Title, fr(t, i18n.DeviceNotConnected, i18n.A("name", "USB Headset")), "saved device not connected")
	assertEq(t, m.Notices()[0], fr(t, i18n.MicrophoneNotConnected, i18n.A("name", "USB Headset")), "notice")
}

func slicesClone2(d []domain.AudioDevice) []domain.AudioDevice {
	return append([]domain.AudioDevice(nil), d[:2]...)
}
