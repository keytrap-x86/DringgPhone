package intents_test

// Small parity tests for CORE rows of group D (Rust src/intents/*) that no ported Rust test pins. Pure logic over the
// fake engine; fabricated data only.

import (
	. "dringgphone/desktop/internal/core/intents"
	"strings"
	"testing"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/core/wiring"
)

// new (no Rust test): CORE-409 a failing engine removal propagates the error and leaves the state unchanged; no database write.
func TestParityDRemoveAccountErrorKeepsState(t *testing.T) {
	r := newRig()
	id, err := r.Store.AddAccount(domain.NewAccountConfiguration("u", "d"), domain.NoSecret())
	assertNoErr(t, err, "add")
	r.Engine.FailOp("removeAccount", engineErr(3, "no such account"))
	assertErr(t, r.Store.RemoveAccount(id), "remove")
	_, present := r.Store.State().Accounts[id]
	assertTrue(t, present, "account still in the state")
	assertEq(t, len(hasPrefix(r.Engine.DBCalls(), "saveAccount")), 0, "no database write")
	assertEq(t, len(hasPrefix(r.Engine.DBCalls(), "deleteSavedAccount")), 0, "no database delete")
}

// new (no Rust test): CORE-415 save_account needs a Running engine: inline "Save account failed" / "The phone engine is not running.".
func TestParityDSaveAccountNeedsRunningEngine(t *testing.T) {
	r := newUnstartedRig()
	e := assertErr(t, r.Store.SaveAccount(storedAcc(1, "u"), domain.NoSecret()), "save")
	assertEq(t, e.Title, "Save account failed", "title")
	assertEq(t, e.Detail, "The phone engine is not running.", "detail")
}

// new (no Rust test): CORE-430 DialPadModel::new defaults.
func TestParityDDialPadDefaults(t *testing.T) {
	r := newRig()
	m := NewDialPadModel(r.Store)
	assertEq(t, m.Text, "", "text")
	assertTrue(t, m.SelectedProfile.IsNone(), "no selected profile")
	assertEq(t, m.PadMode, PadTones, "mode Tones")
	assertTrue(t, m.Error().IsNone(), "no error")
	assertTrue(t, !m.Placing(), "not placing")
	assertEq(t, m.SentTones(), "", "no sent tones")
}

// new (no Rust test): CORE-429 clear() empties text and error only; sent tones stay. backspace removes the last character.
func TestParityDClearKeepsSentTones(t *testing.T) {
	r, m := dialRig()
	active(r, 10)
	m.Press(r.Store, '5')
	assertEq(t, m.SentTones(), "5", "tone sent")
	m.Text = "12"
	m.Backspace()
	assertEq(t, m.Text, "1", "backspace")
	m.Clear()
	assertEq(t, m.Text, "", "text cleared")
	assertTrue(t, m.Error().IsNone(), "error cleared")
	assertEq(t, m.SentTones(), "5", "sent tones are not reset by clear")
}

// new (no Rust test): CORE-447 TransferSheetModel::new: sanitised remote name, empty destination, no contact, no number, no error.
func TestParityDTransferSheetDefaults(t *testing.T) {
	r := newRig()
	m := NewTransferSheetModel(r.Store, 10, strings.Repeat("n", 100))
	n := utf8.RuneCountInString(m.RemoteName)
	assertTrue(t, n >= 64 && n <= 65, "remote name limited to 64 characters (plus the ellipsis)")
	assertEq(t, m.Destination, "", "destination")
	assertTrue(t, m.SelectedContact == nil, "no contact")
	assertTrue(t, m.SelectedNumber.IsNone(), "no number")
	assertTrue(t, m.Error().IsNone(), "no error")
}

// new (no Rust test): CORE-455 number label limits (note 40, address 160); CORE-456 name limit 120 and the label shapes.
func TestParityDTransferLabelLimits(t *testing.T) {
	loc := newRig().Store.Localizer()
	long := contacts.Contact{ID: cuuid(1), Name: strings.Repeat("N", 200), Address: strings.Repeat("a", 300), Notes: strings.Repeat("z", 90) + "\nsecond"}
	label := TransferNumberLabel(wiring.Rules{}, long)
	parts := strings.Split(label, " · ")
	assertEq(t, len(parts), 2, "address and note joined by a middle dot")
	assertTrue(t, utf8.RuneCountInString(parts[0]) <= 161 && utf8.RuneCountInString(parts[0]) >= 160, "address limited to 160")
	assertTrue(t, utf8.RuneCountInString(parts[1]) <= 41 && utf8.RuneCountInString(parts[1]) >= 40, "note limited to 40")
	assertEq(t, TransferNumberLabel(wiring.Rules{}, contacts.Contact{Address: "602"}), "602", "address alone without notes")
	person := GroupTransferContacts([]contacts.Contact{long}, []contacts.Contact{long}, 10)[0]
	name := strings.SplitN(person.Label(loc, wiring.Rules{}), " · ", 2)[0]
	assertTrue(t, utf8.RuneCountInString(name) <= 121 && utf8.RuneCountInString(name) >= 120, "name limited to 120")
	two := person
	two.Numbers = append(append([]contacts.Contact{}, person.Numbers...), contacts.Contact{ID: cuuid(2), Address: "603"})
	assertTrue(t, strings.HasSuffix(two.Label(loc, wiring.Rules{}), " · 2 numbers"), "plural count")
}

// new (no Rust test): CORE-478 persistence Unknown explains that the engine has not started.
func TestParityDHistoryUnavailableWhenEngineNotStarted(t *testing.T) {
	r := newUnstartedRig()
	assertEq(t, HistoryUnavailableReason(r.Store), domain.Some("The phone engine has not started yet."), "unknown persistence")
}

// new (no Rust test): CORE-489 a load_more read error sets the error only; entries unchanged.
func TestParityDLoadMoreReadErrorKeepsEntries(t *testing.T) {
	r, m := historyRig(120)
	m.Reload(r.Store)
	r.Engine.FailOp("history", engineErr(8, "disk I/O error"))
	m.LoadMore(r.Store)
	assertTrue(t, strings.Contains(m.Error().Unwrap().Detail, "disk I/O error"), "error set")
	assertEq(t, len(m.Entries()), 50, "entries unchanged")
	assertEq(t, m.Total(), 120, "total unchanged")
}

// new (no Rust test): CORE-495 rows() maps every loaded entry through the presentation function.
func TestParityDHistoryRowsMapEveryEntry(t *testing.T) {
	r, m := historyRig(3)
	m.Reload(r.Store)
	ids := HistoryRows(m, "ctx", func(e domain.HistoryEntry, c string) string { return c + strings.Repeat("x", int(e.ID)) })
	assertStrings(t, ids, []string{"ctxxxx", "ctxxx", "ctxx"}, "rows follow the entries in order")
}

// new (no Rust test): CORE-544 admission is not consulted when no profile matches the event's account.
func TestParityDAdmissionNotConsultedWithoutMatchingProfile(t *testing.T) {
	r := newRig()
	asked := 0
	r.Store.SetIncomingAdmission(func(domain.UUID) bool { asked++; return false })
	r.Send(callEv(11, domain.CallIncoming, domain.DirectionIncoming, "sip:x@x", 0))
	_, present := r.Store.State().Calls[11]
	assertTrue(t, present, "the call is kept")
	assertEq(t, asked, 0, "admission not consulted")
}

// new (no Rust test): CORE-551 Store::new defaults: persistence Unknown, SessionOnly, no issues, TLS Unknown, engine Starting.
// CORE-562 TLS Unknown gives the lower-case "the phone engine has not started yet.".
func TestParityDStoreDefaultsAndTLSUnknownReason(t *testing.T) {
	r := newUnstartedRig()
	m := r.Store.Meta()
	assertTrue(t, m.Persistence.IsUnknown(), "persistence unknown")
	assertEq(t, m.AccountStorageMode, store.StorageSessionOnly, "session only")
	assertEq(t, len(m.StorageIssues), 0, "no issues")
	assertTrue(t, m.TLS.IsUnknown(), "tls unknown")
	assertEq(t, r.Store.State().Engine.Kind, state.EngineStarting, "starting")
	assertEq(t, m.TLSUnavailableReason(r.Store.Localizer()), domain.Some("the phone engine has not started yet."), "reason")
}

// new (no Rust test): CORE-561 statistics: any error gives None.
func TestParityDStatisticsErrorGivesNone(t *testing.T) {
	r := newUnstartedRig()
	assertTrue(t, r.Store.Statistics(10).IsNone(), "engine not running")
	r2 := newRig()
	r2.Engine.FailOp("statistics", engineErr(3, "no such call"))
	assertTrue(t, r2.Store.Statistics(10).IsNone(), "engine error")
	assertTrue(t, r2.Store.State().LastError.IsNone(), "error discarded")
}

// new (no Rust test): CORE-564 account title: the profile's title, else the engine account's configured title, else none.
func TestParityDAccountTitle(t *testing.T) {
	r := newRig()
	s := storedAcc(1, "work")
	assertNoErr(t, r.Store.SaveAccount(s, domain.NoSecret()), "save")
	call := domain.CallInfo{ID: 1, Account: domain.Some(domain.AccountID(1))}
	assertEq(t, r.Store.AccountTitle(call), domain.Some(r.Store.State().Profiles[0].Settings.Title()), "profile title")
	id, err := r.Store.AddAccount(domain.NewAccountConfiguration("bare", "d"), domain.NoSecret())
	assertNoErr(t, err, "add")
	title := r.Store.AccountTitle(domain.CallInfo{ID: 2, Account: domain.Some(id)})
	assertTrue(t, title.IsSome() && strings.Contains(title.Unwrap(), "bare"), "engine account title")
	assertTrue(t, r.Store.AccountTitle(domain.CallInfo{ID: 3, Account: domain.Some(domain.AccountID(99))}).IsNone(), "unknown account")
	assertTrue(t, r.Store.AccountTitle(domain.CallInfo{ID: 4}).IsNone(), "no account")
}

// new (no Rust test): CORE-462 AudioDeviceModel::new defaults, not started: no reaction to a device revision change;
// CORE-471 a later reload does not clear the error.
// Pins CORE-463.
func TestParityDAudioModelDefaultsAndErrorSurvivesReload(t *testing.T) {
	r := newUnstartedRig()
	r.Engine.SetDevices(devices())
	wiring.Audio{}.SavePreference(present.AudioPreference{Input: headsetKey()}, r.Prefs, r.Store.Identity())
	r.Store.Start()
	m := NewAudioDeviceModel(r.Store, wiring.Audio{})
	assertEq(t, len(m.Devices()), 0, "empty list")
	assertEq(t, m.Capture(), domain.SystemDefaultSelection(), "capture default")
	assertEq(t, m.Playback(), domain.SystemDefaultSelection(), "playback default")
	assertEq(t, m.Preference().Input, headsetKey(), "saved preference loaded")
	assertEq(t, len(m.Notices()), 0, "no notices")
	before := r.Store.State()
	r.Send(domain.AudioDevicesChangedEvent{})
	assertTrue(t, !m.NeedsReload(before, r.Store.State()), "not started: no reaction")
	m.EngineStarted(r.Store)
	r.Engine.FailOp("setAudioDevices", engineErr(3, "no such device"))
	m.SelectOutput(r.Store, headsetKey())
	r.Engine.FailOp("setAudioDevices", noEngineErr())
	assertTrue(t, m.Error().IsSome(), "error shown")
	m.Reload(r.Store, false)
	assertTrue(t, m.Error().IsSome(), "a reload does not clear the error")
}

// new (no Rust test): CORE-596 receive_path is ignored while the coordinator is not started: no status update.
// Pins CORE-595.
func TestParityDReceivePathIgnoredWhenNotStarted(t *testing.T) {
	r := newRig()
	c := NewNetworkCoordinator(1.0)
	c.ReceivePath(r.Store, down(), t0)
	assertEq(t, r.Store.State().Network, platform.NetworkOnline, "no status update")
	c.Start()
	c.ReceivePath(r.Store, wifi(), t0)
	assertTrue(t, !c.PollAndRun(r.Store, t0.PlusSecs(10)), "the earlier ignored report left no baseline: first report after start never triggers")
}

// new (no Rust test): CORE-408 a failing add_account sets the global banner "Add account failed" and adds nothing.
func TestParityDAddAccountFailureSetsBanner(t *testing.T) {
	r := newRig()
	r.Engine.FailOp("addAccount", engineErr(1, "bad domain"))
	_, err := r.Store.AddAccount(domain.NewAccountConfiguration("u", "d"), domain.SomeSecret("pw"))
	assertErr(t, err, "add")
	assertEq(t, r.Store.State().LastError.Unwrap().Title, "Add account failed", "banner title")
	assertEq(t, len(r.Store.State().Accounts), 0, "no account in the state")
}

// new (no Rust test): CORE-411 the database-write error text; CORE-412 persist_delete: NotFound counts as success, other
// errors give the "could not be removed" text.
func TestParityDPersistTexts(t *testing.T) {
	r := newRig()
	r.Engine.FailOp("saveAccount", engineErr(8, "disk I/O error"))
	e := assertErr(t, r.Store.SaveAccount(storedAcc(1, "u"), domain.NoSecret()), "save")
	assertEq(t, e.Title, "Save account failed", "title")
	assertTrue(t, strings.HasPrefix(e.Detail, "The account could not be written to the database: ") && strings.HasSuffix(e.Detail, "disk I/O error"), e.Detail)
	r2 := newRig()
	s := storedAcc(1, "u")
	assertNoErr(t, r2.Store.SaveAccount(s, domain.NoSecret()), "save")
	r2.Engine.FailOp("deleteSavedAccount", engineErr(3, "no such row"))
	assertNoErr(t, r2.Store.DeleteAccount(s.ID), "NotFound counts as success")
	r3 := newRig()
	assertNoErr(t, r3.Store.SaveAccount(s, domain.NoSecret()), "save")
	r3.Engine.FailOp("deleteSavedAccount", engineErr(8, "disk I/O error"))
	e = assertErr(t, r3.Store.DeleteAccount(s.ID), "delete")
	assertTrue(t, strings.HasPrefix(e.Detail, "The account could not be removed from the database: ") && strings.HasSuffix(e.Detail, "disk I/O error"), e.Detail)
}

// new (no Rust test): CORE-414 when the previous engine account cannot be re-added after a failed edit the profile gets
// the engine_error text; CORE-418 a failing removal of the old engine account changes nothing.
func TestParityDEditRollbackAndRemoveFailure(t *testing.T) {
	r := newRig()
	assertNoErr(t, r.Store.SaveAccount(storedAcc(1, "u"), domain.SomeSecret("pw")), "save")
	edited := r.Store.State().Profiles[0].Settings
	edited.DisplayName = domain.Some("Work")
	r.Engine.FailOp("removeAccount", engineErr(2, "busy"))
	assertErr(t, r.Store.SaveAccount(edited, domain.NoSecret()), "edit with a failing removal")
	p := r.Store.State().Profiles[0]
	assertTrue(t, p.EngineID.IsSome() && p.Settings.DisplayName.IsNone(), "nothing changed")
	r.Engine.FailOp("removeAccount", noEngineErr())
	r.Engine.FailOp("addAccount", engineErr(1, "rejected"))
	assertErr(t, r.Store.SaveAccount(edited, domain.NoSecret()), "edit")
	p = r.Store.State().Profiles[0]
	assertEq(t, p.EngineError, domain.Some("Could not be restored after a failed edit."), "rollback failure text")
	assertTrue(t, p.EngineID.IsNone(), "no engine account")
}

// new (no Rust test): CORE-421 a profile without an engine id cannot be enabled or disabled.
func TestParityDSetEnabledWithoutEngineID(t *testing.T) {
	r := newUnstartedRig()
	s := storedAcc(1, "u")
	s.HasPassword = true
	r.Engine.SeedSaved([]domain.SavedAccount{s.Saved()})
	platform.SetBool(r.Prefs, r.Store.Identity().PrefKey("hasPassword."+s.ID.String()), true)
	r.Store.Start()
	e := assertErr(t, r.Store.SetAccountEnabled(false, s.ID), "disable")
	assertEq(t, e.Title, "Account unavailable", "title")
	assertEq(t, e.Detail, "The account is not known to the phone engine.", "detail")
}

// new (no Rust test): CORE-422 delete_account: the secret failure title, the engine removal failure handling.
func TestParityDDeleteAccountEngineFailures(t *testing.T) {
	r := newRig()
	s := storedAcc(1, "u")
	assertNoErr(t, r.Store.SaveAccount(s, domain.SomeSecret("pw")), "save")
	r.Secrets.SetFailingOp("delete", "denied")
	e := assertErr(t, r.Store.DeleteAccount(s.ID), "delete")
	assertEq(t, e.Title, "Delete saved password failed", "title")
	assertEq(t, len(r.Store.State().Profiles), 1, "aborted: nothing removed")
	r1 := newRig()
	assertNoErr(t, r1.Store.SaveAccount(s, domain.SomeSecret("pw")), "save")
	r1.Engine.FailOp("removeAccount", engineErr(3, "unknown account"))
	assertNoErr(t, r1.Store.DeleteAccount(s.ID), "NotFound is ignored")
	assertTrue(t, r1.Store.State().LastError.IsNone(), "no banner for NotFound")
	assertEq(t, len(r1.Store.State().Profiles), 0, "profile removed")
	assertEq(t, len(r1.Engine.Saved()), 0, "database row deleted")
	r2 := newRig()
	assertNoErr(t, r2.Store.SaveAccount(s, domain.NoSecret()), "save")
	r2.Engine.FailOp("removeAccount", engineErr(2, "busy"))
	assertNoErr(t, r2.Store.DeleteAccount(s.ID), "other engine error does not stop the delete")
	assertTrue(t, r2.Store.State().LastError.IsSome(), "banner for another engine error")
	assertEq(t, len(r2.Store.State().Profiles), 0, "profile removed")
	assertEq(t, len(r2.Engine.Saved()), 0, "database row deleted")
}

// new (no Rust test): CORE-434 send_dtmf without a target; the target check runs before the digit check.
// CORE-435 the digit validation text.
func TestParityDSendDTMFTexts(t *testing.T) {
	r := newRig()
	e := assertErr(t, r.Store.SendDTMF("not digits"), "no target")
	assertEq(t, e.Title, "Send tone failed", "title")
	assertEq(t, e.Detail, "No call is connected to the speaker.", "the target check is first")
	active(r, 10)
	assertNoErr(t, r.Store.SwitchTo(10), "focus")
	for _, bad := range []string{"", strings.Repeat("1", 33), "1a"} {
		e = assertErr(t, r.Store.SendDTMFTo(10, bad), "bad digits")
		assertEq(t, e.Detail, "Only 0-9, * and # can be sent as tones.", "digits text")
	}
}

// new (no Rust test): CORE-443 transfer errors are inline with the exact texts; CORE-556 perform_result without a running engine.
func TestParityDTransferAndNotRunningTexts(t *testing.T) {
	r := transferRig()
	e := assertErr(t, r.Store.Transfer(99, "602"), "unknown call")
	assertEq(t, e.Title, "Transfer failed", "title")
	assertEq(t, e.Detail, "The call is no longer active.", "no longer active")
	r.Send(trEv(domain.TransferRequested, 0, ""))
	e = assertErr(t, r.Store.Transfer(10, "602"), "in progress")
	assertEq(t, e.Detail, "A transfer of this call is already in progress.", "in progress")
	assertTrue(t, r.Store.State().LastError.IsNone(), "inline")
	u := newUnstartedRig()
	_, err := u.Store.PlaceCallOn(acc1, "600")
	e = assertErr(t, err, "not running")
	assertEq(t, e.Title, "Place call failed", "title")
	assertEq(t, e.Detail, "The phone engine is not running.", "detail")
	assertTrue(t, u.Store.State().LastError.IsNone(), "no global error")
}

// new (no Rust test): CORE-457 presence_account: only with a Running engine and an Online network.
func TestParityDPresenceAccount(t *testing.T) {
	r := presenceReady(t)
	none := domain.None[domain.UUID]()
	assertEq(t, PresenceAccount(r.Store.State(), none), domain.Some(domain.AccountID(1)), "first dialable profile")
	assertEq(t, PresenceAccount(r.Store.State(), domain.Some(uuid(1))), domain.Some(domain.AccountID(1)), "selected dialable profile")
	r.Store.SetNetwork(platform.NetworkOffline)
	assertTrue(t, PresenceAccount(r.Store.State(), none).IsNone(), "offline")
	assertTrue(t, PresenceAccount(newUnstartedRig().Store.State(), none).IsNone(), "engine not running")
}

// new (no Rust test): CORE-480 the unavailable explanation with path and reason; CORE-487 load_more drops ids already
// held; CORE-488 an empty page sets total to the number of entries held.
func TestParityDHistoryDedupeAndShrinkAndTexts(t *testing.T) {
	u := newUnstartedRig()
	u.Engine.SetPersistence(domain.PersistenceUnavailable("/x/dringg.sqlite", "file is not a database"))
	u.Store.Start()
	assertEq(t, HistoryUnavailableReason(u.Store),
		domain.Some("Call history is off because the database could not be opened (/x/dringg.sqlite): file is not a database"), "text")
	r, m := historyRig(120)
	m.Reload(r.Store)
	rows := []domain.HistoryEntry{historyEntry(121)}
	for i := 0; i < 120; i++ {
		rows = append(rows, historyEntry(int64(120-i)))
	}
	r.Engine.SetHistory(rows)
	m.LoadMore(r.Store)
	ids := map[int64]struct{}{}
	for _, e := range m.Entries() {
		ids[e.ID] = struct{}{}
	}
	assertEq(t, len(ids), len(m.Entries()), "no duplicate id")
	assertEq(t, len(m.Entries()), 99, "the overlapping row was dropped")
	r2, m2 := historyRig(120)
	m2.Reload(r2.Store)
	r2.Engine.SetHistory(rows[1:51])
	m2.LoadMore(r2.Store)
	assertEq(t, m2.Total(), 50, "the table shrank: total follows the entries held")
	assertTrue(t, !m2.CanLoadMore(), "nothing more to load")
}

// new (no Rust test): CORE-490 delete and CORE-491 clear are always followed by a reload (as in Rust, the successful reload clears the error);
// CORE-493 the read error title; CORE-497 call_back with a disabled reason; CORE-504 no dialable account.
func TestParityDHistoryErrorsAndCallBackTitles(t *testing.T) {
	r, m := historyRig(3)
	m.Reload(r.Store)
	r.Engine.FailOp("deleteHistoryEntry", engineErr(8, "disk I/O error"))
	reads := len(historyReads(r))
	m.Delete(r.Store, 2)
	assertEq(t, len(historyReads(r)), reads+1, "a failed delete is still followed by a reload")
	assertEq(t, len(m.Entries()), 3, "nothing deleted")
	r.Engine.FailOp("deleteHistoryEntry", noEngineErr())
	r.Engine.FailOp("clearHistory", engineErr(8, "disk I/O error"))
	m.Clear(r.Store)
	assertEq(t, len(historyReads(r)), reads+2, "a failed clear is still followed by a reload")
	assertEq(t, len(m.Entries()), 3, "nothing cleared")
	r.Engine.FailOp("clearHistory", noEngineErr())
	r.Engine.FailOp("history", engineErr(8, "disk I/O error"))
	m.Reload(r.Store)
	assertEq(t, m.Error().Unwrap().Title, "Load call history failed", "read error title")
	r2, m2 := historyRig(0)
	r2.Engine.FailWith(noEngineErr())
	assertTrue(t, m2.CallBack(r2.Store, withEntry("sip:a@b", domain.None[domain.UUID]())).IsNone(), "no account")
	e := m2.Error().Unwrap()
	assertEq(t, e.Title, "Call back failed", "title")
	assertEq(t, len(hasPrefix(r2.Engine.Calls(), "makeCall")), 0, "no engine call")
	loc := r2.Store.Localizer()
	_, err := AccountForCallBack(loc, wiring.Rules{}, domain.Some(uuid(99)), nil, nil)
	e = assertErr(t, err, "no dialable profile")
	assertEq(t, e.Title, "Call back failed", "title")
	assertEq(t, e.Detail, "No account is registered.", "detail")
}

// new (no Rust test): CORE-547 event subscribers are dropped when they return false; plain subscribers stay.
func TestParityDEventSubscribersAreRetainedUntilFalse(t *testing.T) {
	r := newRig()
	calls := 0
	r.Store.SubscribeEvents(func(domain.Event) bool { calls++; return calls < 2 })
	for i := 0; i < 4; i++ {
		r.Send(domain.HistoryChangedEvent{})
	}
	assertEq(t, calls, 2, "dropped after returning false")
}

// new (no Rust test): CORE-608 begin refuses a second session, an empty, over-long or control destination; CORE-609 missing
// source and the call limit; CORE-614 and CORE-615 the error texts of complete and cancel.
func TestParityDSupervisedErrorTexts(t *testing.T) {
	rig := newRig()
	var model SupervisedTransferModel
	e := assertErr(t, model.Complete(rig.Store, 1), "complete without session")
	assertEq(t, e.Detail, "No supervised transfer for this call.", "complete")
	e = assertErr(t, model.Cancel(rig.Store, 1), "cancel without session")
	assertEq(t, e.Detail, "No supervised transfer for this call.", "cancel")
	e = assertErr(t, model.Begin(rig.Store, 99, "601"), "missing source")
	assertEq(t, e.Detail, "The call is no longer active.", "missing source")
	supCall(rig, 1, domain.CallActive)
	for _, bad := range []string{"", "  ", strings.Repeat("1", 4097), "6\u00010"} {
		e = assertErr(t, model.Begin(rig.Store, 1, bad), "bad destination")
		assertEq(t, e.Detail, "Enter a number or address.", "destination text")
	}
	assertEq(t, len(rig.Engine.Calls()), 0, "no engine call")
	assertNoErr(t, model.Begin(rig.Store, 1, "601"), "begin")
	e = assertErr(t, model.Begin(rig.Store, 1, "602"), "second begin")
	assertEq(t, e.Detail, "Complete or cancel the current supervised transfer first.", "second session")
	e = assertErr(t, model.Complete(rig.Store, 1), "not answered")
	assertEq(t, e.Detail, "Wait for the recipient to answer before completing the transfer.", "wait")
	supCall(rig, 10, domain.CallActive)
	assertNoErr(t, model.Complete(rig.Store, 1), "complete")
	e = assertErr(t, model.Cancel(rig.Store, 1), "cancel while completing")
	assertEq(t, e.Detail, "The transfer has been sent. Wait for its outcome.", "outcome")
	full := newRig()
	for i := int32(1); i <= 4; i++ {
		supCall(full, i, domain.CallActive)
	}
	var m2 SupervisedTransferModel
	e = assertErr(t, m2.Begin(full.Store, 1, "601"), "limit")
	assertEq(t, e.Detail, "End another call before starting a consultation.", "limit text")
}
