package wiring

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/core/store"
)

func devs() []domain.AudioDevice {
	return []domain.AudioDevice{
		{ID: 0, Name: "Built-in Mic", Driver: "WASAPI", InputChannels: 2, IsDefaultInput: true},
		{ID: 1, Name: "Built-in Speakers", Driver: "WASAPI", OutputChannels: 2, IsDefaultOutput: true},
		{ID: 2, Name: "USB Headset", Driver: "WASAPI", InputChannels: 1, OutputChannels: 2},
	}
}

func TestAudioAdapterEqualsThePresentationFunctions(t *testing.T) {
	loc := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	prefs := platform.NewInMemoryPreferences()
	id := platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.test"))
	pref := present.AudioPreference{Input: domain.Some(present.NewAudioDeviceKey("Gone", "WASAPI")), Output: domain.Some(present.NewAudioDeviceKey("USB Headset", "WASAPI"))}
	Audio{}.SavePreference(pref, prefs, id)
	real := present.LoadAudioPreference(prefs, id)
	if real != pref {
		t.Fatalf("saved through the adapter, read through present: %+v", real)
	}
	if (Audio{}).LoadPreference(prefs, id) != pref {
		t.Fatal("load")
	}
	plan := Audio{}.Resolve(pref, devs())
	if plan != present.ResolveAudioSelection(real, devs()) {
		t.Fatal("resolve")
	}
	if plan.Playback != domain.DeviceSelection(2) || plan.MissingInput.IsNone() {
		t.Fatalf("plan = %+v", plan)
	}
	want := present.AudioSelectionNotices(loc, plan)
	if got := (Audio{}).Notices(loc, plan); !reflect.DeepEqual(got, want) || len(got) != 1 {
		t.Fatalf("notices %q want %q", got, want)
	}
	ch := Audio{}.Choices(loc, devs(), pref.Input, true)
	rch := present.AudioChoices(loc, devs(), real.Input, true)
	if len(ch) != len(rch) || len(ch) != 4 {
		t.Fatalf("choices %v vs %v", ch, rch)
	}
	for i := range ch {
		if ch[i] != rch[i] {
			t.Errorf("choice %d: %+v vs %+v", i, ch[i], rch[i])
		}
	}
	if ch[3].Connected {
		t.Error("the absent saved device is listed as not connected")
	}
}

func TestRulesAdapterEqualsThePresentationFunctions(t *testing.T) {
	loc := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	for _, e := range []state.EngineStatus{state.EngineStatus{Kind: state.EngineStarting}, {Kind: state.EngineRunning}} {
		for _, accounts := range []bool{false, true} {
			for _, reg := range []bool{false, true} {
				for _, text := range []string{"", "  ", "600"} {
					for _, placing := range []bool{false, true} {
						for _, live := range []int{0, engine.MaxCalls} {
							a := Rules{}.CallDisabledReason(loc, e, accounts, reg, text, placing, live)
							b := present.CallDisabledReason(loc, e, accounts, reg, text, placing, live)
							if a != b {
								t.Fatalf("%v %v %v %q %v %v: %v vs %v", e, accounts, reg, text, placing, live, a, b)
							}
						}
					}
				}
			}
		}
	}
	r := Rules{}
	for _, s := range []string{"", " 600 ", "a\u202Eb\n"} {
		if r.Destination(s) != present.Destination(s) || r.Sanitize(s, 3) != present.Sanitize(s, 3) || r.SanitizeDefault(s) != present.SanitizeDefault(s) {
			t.Errorf("%q", s)
		}
	}
	if r.SanitiseChange("", "(555) 123-4567\n") != "5551234567" || r.SanitiseChange("12", "123") != "123" {
		t.Error("SanitiseChange")
	}
	for _, c := range []rune("0123456789*#+a ") {
		if r.IsDTMFCharacter(c) != present.IsDTMFCharacter(c) {
			t.Errorf("%q", c)
		}
	}
	if !r.CanStartTransfer(domain.None[domain.TransferProgress]()) {
		t.Error("nothing in flight: can start")
	}
	if r.DTMFTarget(domain.None[domain.CallInfo]()).IsSome() {
		t.Error("no focused call")
	}
}

func TestHistoryRowBindsTheLocalizer(t *testing.T) {
	e := domain.HistoryEntry{ID: 1, Direction: domain.DirectionOutgoing, Answered: true, RemoteURI: "sip:600@pbx", DurationSecs: 12,
		StartedAt: domain.Some(domain.TimestampFromSecs(1_600_000_000))}
	ctx := present.TimeContext{Now: domain.TimestampFromSecs(1_600_000_100)}
	for _, l := range []i18n.Localizer{{}, i18n.NewLocalizer(i18n.LanguageFor("fr"))} {
		if HistoryRow(l)(e, ctx) != present.MakeHistoryRow(l, e, ctx) {
			t.Error("row differs from present.MakeHistoryRow")
		}
	}
}

func TestLoadAccountsAdapterEqualsStoreLoadAccounts(t *testing.T) {
	id := platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.test"))
	eng := engine.NewFakeEngine()
	row := func(n uint64, name string) domain.SavedAccount {
		s := domain.NewSavedAccount(name, "pbx")
		s.UUID = domain.Some(domain.UUIDFromUint64(n))
		return s
	}
	eng.SeedSaved([]domain.SavedAccount{row(1, "a"), row(2, "b"), row(3, "c")})
	secrets := platform.NewInMemorySecretStore()
	_ = secrets.SetPassword(domain.NewSecret("pw-a"), domain.UUIDFromUint64(1))
	prefs := platform.NewInMemoryPreferences()
	Storage{}.SetPasswordHint(prefs, id, domain.UUIDFromUint64(2), true)
	if !(store.PasswordHints{Prefs: prefs, Identity: id}).Get(domain.UUIDFromUint64(2)) {
		t.Fatal("the hint is stored where store reads it")
	}
	loc := i18n.Localizer{}
	got := Storage{}.LoadAccounts(loc, eng, secrets, prefs, id)
	want := (store.LoadAccounts(loc, eng, secrets, store.PasswordHints{Prefs: prefs, Identity: id}))
	if len(got.Accounts) != 3 || len(got.Accounts) != len(want.Accounts) || got.Mode != want.Mode || len(got.Issues) != len(want.Issues) {
		t.Fatalf("got %+v want %+v", got, want)
	}
	if !got.Accounts[1].PasswordRequired || got.Accounts[2].PasswordRequired {
		t.Error("hints drive PasswordRequired")
	}
	if strings.Contains(fmt.Sprintf("%v %+v %#v", got.Accounts[0], got.Accounts[0], got.Accounts[0]), "pw-a") {
		t.Error("the password is printed")
	}
	Storage{}.SetPasswordHint(prefs, id, domain.UUIDFromUint64(2), false)
	if (store.PasswordHints{Prefs: prefs, Identity: id}).Get(domain.UUIDFromUint64(2)) {
		t.Error("hint forgotten")
	}
}

func TestNewStoreUsesTheRealSeamsAndOneLocalizer(t *testing.T) {
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	cfg := Config{Engine: engine.NewFakeEngine(), Clock: platform.NewManualClock(domain.TimestampFromSecs(1)),
		Secrets: platform.NewInMemorySecretStore(), Prefs: platform.NewInMemoryPreferences(),
		Identity: platform.NewAppIdentity(domain.Some("org.dringg.phone.desktop.test")), Loc: fr}
	s := NewStore(cfg)
	if _, ok := s.Rules().(Rules); !ok {
		t.Fatalf("rules are %T", s.Rules())
	}
	if s.Localizer().Language() != fr.Language() {
		t.Error("the store uses the configured Localizer")
	}
	sc := cfg.StoreConfig()
	if _, ok := sc.Storage.(Storage); !ok || sc.Loc != fr {
		t.Errorf("config = %+v", sc)
	}
	// The rules answer in the language of the Localizer they are called with (the store's).
	_, err := s.PlaceCall("600", domain.None[domain.UUID]())
	e, _ := intents.Presentable(err)
	if e.Detail != i18n.TrIn(i18n.LanguageFor("fr"), i18n.EngineIsStarting) {
		t.Errorf("detail %q", e.Detail)
	}
	defer func() {
		if recover() == nil {
			t.Error("a missing engine is a wiring bug and must panic")
		}
	}()
	NewStore(Config{})
}

func TestRigs(t *testing.T) {
	if st := NewRig().Store.State().Engine.Kind; st != state.EngineRunning {
		t.Errorf("NewRig is started: %v", st)
	}
	if st := NewUnstartedRig().Store.State().Engine.Kind; st != state.EngineStarting {
		t.Errorf("NewUnstartedRig is not started: %v", st)
	}
	fr := i18n.NewLocalizer(i18n.LanguageFor("fr"))
	if NewRigIn(fr).Store.Localizer().Language() != fr.Language() || NewUnstartedRigIn(fr).Store.Localizer().Language() != fr.Language() {
		t.Error("language")
	}
}
