package intents_test

// Tests that are NOT ports of Rust tests (no `// Rust:` comment): pins of the suspected Rust defects and extra checks
// of the port's own contracts.

import (
	. "dringgphone/desktop/internal/core/intents"
	"fmt"
	"strings"
	"sync"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
)

// Defect (a), kept: a failed read of the saved accounts leaves the storage mode at Core, so later account writes go to
// the database (storage/mod.rs:99 sets Core, :115-124 returns on error without resetting it; accounts.rs:85 copies it;
// accounts.rs:57 guards persist_save on it).
func TestPinDefectAFailedAccountReadLeavesStorageModeCore(t *testing.T) {
	r := newUnstartedRig()
	r.Engine.FailOp("savedAccounts", engineErr(8, "disk I/O error"))
	r.Store.Start()
	assertEq(t, r.Store.Meta().AccountStorageMode, store.StorageCore, "mode stays Core after a failed read")
	assertEq(t, r.Store.Meta().StorageIssues[0].Kind, store.IssueLoadFailed, "issue")
	assertNoErr(t, r.Store.SaveAccount(storedAcc(1, "u"), domain.NoSecret()), "save")
	assertEq(t, len(hasPrefix(r.Engine.DBCalls(), "saveAccount:")), 1, "the write guard let the write through")
}

// Defect (b), kept: SaveAccount returns the database write error but the account stays live (engine, state, secret).
// Pins CORE-420.
func TestPinDefectBSaveAccountKeepsAccountLiveWhenTheDatabaseWriteFails(t *testing.T) {
	r := newRig()
	r.Engine.FailOp("saveAccount", engineErr(8, "disk I/O error"))
	s := storedAcc(1, "u")
	assertErr(t, r.Store.SaveAccount(s, domain.SomeSecret("pw")), "save")
	st := r.Store.State()
	assertEq(t, len(st.Profiles), 1, "profile stays")
	assertTrue(t, st.Profiles[0].EngineID.IsSome(), "engine account stays")
	got, _ := r.Secrets.Password(s.ID)
	assertSecretOpt(t, got, domain.SomeSecret("pw"), "secret stays")
	assertEq(t, len(r.Engine.Saved()), 0, "but nothing is saved")
}

// Defect (b), kept: SetAccountEnabled updates the state (and the registration) before the database write fails.
func TestPinDefectBSetAccountEnabledKeepsNewFlagWhenTheDatabaseWriteFails(t *testing.T) {
	r := newRig()
	s := storedAcc(1, "u")
	assertNoErr(t, r.Store.SaveAccount(s, domain.NoSecret()), "save")
	r.Engine.FailOp("saveAccount", engineErr(8, "disk I/O error"))
	assertErr(t, r.Store.SetAccountEnabled(false, s.ID), "disable")
	assertTrue(t, !r.Store.State().Profiles[0].Settings.Enabled, "state says disabled")
	assertTrue(t, contains(r.Engine.Calls(), "setRegistered:1:false"), "engine unregistered")
	assertTrue(t, r.Engine.Saved()[0].Enabled, "the database still says enabled")
}

// Defect (b), kept: DeleteAccount has already deleted the secret, the hint, the engine account and the profile when the
// database delete fails.
func TestPinDefectBDeleteAccountHasRemovedEverythingElseWhenTheDatabaseDeleteFails(t *testing.T) {
	r := newRig()
	s := storedAcc(1, "u")
	assertNoErr(t, r.Store.SaveAccount(s, domain.SomeSecret("pw")), "save")
	r.Engine.FailOp("deleteSavedAccount", engineErr(8, "disk I/O error"))
	e := assertErr(t, r.Store.DeleteAccount(s.ID), "delete")
	assertTrue(t, strings.Contains(e.Detail, "disk I/O error"), "detail")
	assertEq(t, r.Secrets.Count(), 0, "secret gone")
	assertEq(t, len(r.Store.State().Profiles), 0, "profile gone")
	assertTrue(t, contains(r.Engine.Calls(), "removeAccount:1"), "engine account removed")
	assertEq(t, len(r.Engine.Saved()), 1, "the saved row remains and will come back at the next launch")
	assertEq(t, platform.GetBool(r.Prefs, r.Store.Identity().PrefKey("hasPassword."+s.ID.String())), domain.None[bool](), "hint gone")
}

// The password never appears in an error, the banner, the state or the meta, on any failing path.
func TestPasswordNeverAppearsInErrorsStateOrMeta(t *testing.T) {
	const pw = "hunter2-secret"
	check := func(r *Rig, errs ...error) {
		t.Helper()
		var all []string
		for _, e := range errs {
			if e != nil {
				all = append(all, e.Error(), fmt.Sprintf("%v %+v %#v", e, e, e))
			}
		}
		all = append(all, fmt.Sprintf("%v %+v %#v", r.Store.State(), r.Store.State(), r.Store.State()), fmt.Sprintf("%+v", r.Store.Meta()))
		for _, s := range all {
			if strings.Contains(s, pw) {
				t.Fatalf("password leaked: %s", s)
			}
		}
	}
	r := newRig()
	r.Secrets.SetFailingOp("write", "interaction not allowed")
	check(r, r.Store.SaveAccount(storedAcc(1, "u"), domain.SomeSecret(pw)))
	r = newRig()
	r.Engine.FailOp("addAccount", engineErr(1, "rejected"))
	check(r, r.Store.SaveAccount(storedAcc(1, "u"), domain.SomeSecret(pw)))
	_, err := r.Store.AddAccount(domain.NewAccountConfiguration("u", "d"), domain.SomeSecret(pw))
	check(r, err)
	r = newRig()
	r.Engine.FailOp("saveAccount", engineErr(8, "disk"))
	check(r, r.Store.SaveAccount(storedAcc(1, "u"), domain.SomeSecret(pw)))
}

// Concurrent use of the store (events, reads, intents, subscriptions) is race-free.
func TestStoreIsSafeForConcurrentUse(t *testing.T) {
	r := newRig()
	assertNoErr(t, r.Store.SaveAccount(storedAcc(1, "u"), domain.NoSecret()), "save")
	registered(r, 1)
	r.Store.Subscribe(func(old, new *state.AppState) { _ = new.LiveCalls() })
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				id := int32(100 + g)
				r.Send(callEv(id, domain.CallActive, domain.DirectionOutgoing, "sip:x", 200))
				_ = r.Store.State()
				_ = r.Store.ToggleMute(domain.CallID(id))
				r.Store.SetNetwork(platform.NetworkStatus(i % 2))
				_, _ = r.Store.PlaceCall("600", domain.None[domain.UUID]())
			}
		}(g)
	}
	wg.Wait()
}

// Subscribers are told about the change that includes the presence-revision bump, and see old and new states that are
// independent copies of the live one.
// Pins CORE-546, CORE-550.
func TestSubscribersGetCopiesAndPresenceRevisionBump(t *testing.T) {
	r := newRig()
	var olds, news []*state.AppState
	r.Store.Subscribe(func(old, new *state.AppState) { olds, news = append(olds, old), append(news, new) })
	r.Store.SetNetwork(platform.NetworkOffline)
	assertEq(t, len(news), 1, "one notification")
	assertEq(t, news[0].PresenceRevision, olds[0].PresenceRevision+1, "network change bumps the presence revision")
	news[0].Calls[99] = domain.CallInfo{ID: 99}
	_, leaked := r.Store.State().Calls[99]
	assertTrue(t, !leaked, "the notified state is not the live one")
}

// RefreshAccountRouteIfIdle: unknown profile (hard-coded English), and a re-add on a new engine id.
func TestRefreshAccountRouteIfIdle(t *testing.T) {
	r := newRig()
	e := assertErr(t, r.Store.RefreshAccountRouteIfIdle(uuid(5)), "unknown")
	assertEq(t, e.Title, "SIP account unavailable", "title")
	s := storedAcc(1, "u")
	assertNoErr(t, r.Store.SaveAccount(s, domain.SomeSecret("pw")), "save")
	assertNoErr(t, r.Store.RefreshAccountRouteIfIdle(s.ID), "refresh")
	p := r.Store.State().Profiles[0]
	assertTrue(t, p.EngineID.IsSome(), "linked again")
	pws := r.Engine.Passwords()
	assertSecretOpt(t, pws[len(pws)-1], domain.SomeSecret("pw"), "the saved password is handed to the engine")
}

// A model without a Running engine fails cleanly (no panic, no engine call).
func TestIntentsWithoutRunningEngineFailCleanly(t *testing.T) {
	r := newUnstartedRig()
	_, err := r.Store.PlaceCall("600", domain.None[domain.UUID]())
	assertErr(t, err, "place call")
	assertErr(t, r.Store.SaveAccount(storedAcc(1, "u"), domain.NoSecret()), "save")
	m := NewHistoryModel()
	m.Reload(r.Store)
	assertTrue(t, m.Loaded(), "loaded")
	assertEq(t, len(r.Engine.Calls()), 0, "engine untouched")
}

// Defect (b), kept: after a successful save, an EDIT whose database write fails leaves the engine and the state on the
// new settings while the database keeps the old ones (accounts.rs:188-193).
func TestPinDefectBEditKeepsNewSettingsLiveWhenTheDatabaseWriteFails(t *testing.T) {
	r := newRig()
	s := storedAcc(1, "u")
	assertNoErr(t, r.Store.SaveAccount(s, domain.NoSecret()), "save")
	edited := r.Store.State().Profiles[0].Settings
	edited.DisplayName = domain.Some("Work")
	r.Engine.FailOp("saveAccount", engineErr(8, "disk I/O error"))
	assertErr(t, r.Store.SaveAccount(edited, domain.NoSecret()), "edit")
	assertEq(t, r.Store.State().Profiles[0].Settings.DisplayName, domain.Some("Work"), "state has the new settings")
	cfgs := r.Engine.AddedConfigs()
	assertEq(t, cfgs[len(cfgs)-1].DisplayName, domain.Some("Work"), "the engine account has the new settings")
	assertEq(t, r.Engine.Saved()[0].DisplayName, domain.None[string](), "the database keeps the old settings")
}

// As-is oddity, kept: when the edit of a profile that has NO engine id (password required) fails in the engine, restore_old
// still runs and adds the OLD settings to the engine without a password (accounts.rs:116-130, call sites :174, :183).
func TestPinRestoreOldRunsForAProfileThatWasNotInTheEngine(t *testing.T) {
	r := newUnstartedRig()
	s := storedAcc(1, "u")
	s.HasPassword = true
	r.Engine.SeedSaved([]domain.SavedAccount{s.Saved()})
	platform.SetBool(r.Prefs, r.Store.Identity().PrefKey("hasPassword."+s.ID.String()), true)
	r.Store.Start()
	assertTrue(t, r.Store.State().Profiles[0].PasswordRequired, "password required")
	r.Engine.FailNext("addAccount", domain.EngineErrorFromStatus(1, "rejected"), 1)
	assertErr(t, r.Store.SaveAccount(s, domain.SomeSecret("new")), "edit")
	p := r.Store.State().Profiles[0]
	assertTrue(t, p.EngineID.IsSome(), "the old account was added to the engine")
	assertTrue(t, !p.PasswordRequired, "and the password-required flag is gone")
	pws := r.Engine.Passwords()
	assertSecretOpt(t, pws[len(pws)-1], domain.NoSecret(), "without a password")
}

// A store.LoadedAccount (and an store.AccountLoad holding one) never prints its password.
func TestLoadedAccountNeverPrintsItsPassword(t *testing.T) {
	a := store.LoadedAccount{Settings: storedAcc(1, "u"), Password: domain.SomeSecret("hunter2-secret")}
	load := store.AccountLoad{Accounts: []store.LoadedAccount{a}}
	for _, f := range []string{"%v", "%+v", "%#v"} {
		for _, v := range []any{a, load, &load, []store.LoadedAccount{a}} {
			if strings.Contains(fmt.Sprintf(f, v), "hunter2-secret") {
				t.Fatalf("password printed with %s", f)
			}
		}
	}
}
