package intents

// Test stand-ins for the seams of seams.go. They are faithful copies of the Rust functions the intents call
// (presentation::dial, presentation::audio, storage::load_accounts, ...), kept in this one file so they can be replaced
// by adapters over the real packages `present` and `store` once those are wired. Every test that depends on one of
// them is marked in the report; the presentation assertions that Rust makes through them are listed there too.

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

// ---- Rules: presentation::dial, TransferPresentation::can_start, text::sanitize ----

type testRules struct{}

func (testRules) CallDisabledReason(loc i18n.Localizer, eng state.EngineStatus, hasAccounts, hasRegistered bool, text string, placing bool, liveCalls int) domain.Option[string] {
	switch eng.Kind {
	case state.EngineStarting:
		return domain.Some(loc.T(i18n.EngineIsStarting))
	case state.EngineFailed:
		return domain.Some(loc.T(i18n.EngineFailedToStart))
	case state.EngineStopped:
		return domain.Some(loc.T(i18n.EngineIsStopped))
	}
	if !hasAccounts {
		return domain.Some(loc.T(i18n.AddAccountFirst))
	}
	if !hasRegistered {
		return domain.Some(loc.T(i18n.NoAccountRegistered))
	}
	if liveCalls >= engine.MaxCalls {
		return domain.Some(loc.Tr(i18n.MaxCallsReached, i18n.A("max", engine.MaxCalls)))
	}
	if strings.TrimSpace(text) == "" {
		return domain.Some(loc.T(i18n.EnterNumberOrAddress))
	}
	if placing {
		return domain.Some(loc.T(i18n.CallCalling))
	}
	return domain.None[string]()
}

func (testRules) Destination(text string) string { return strings.TrimSpace(text) }

func (testRules) IsDTMFCharacter(c rune) bool { return c >= '0' && c <= '9' || c == '*' || c == '#' }

func (testRules) DTMFTarget(focused domain.Option[domain.CallInfo]) domain.Option[domain.CallID] {
	c, ok := focused.Get()
	if ok && c.State == domain.CallActive && c.Media == domain.MediaActive && !c.IsLocallyHeld() {
		return domain.Some(c.ID)
	}
	return domain.None[domain.CallID]()
}

func (testRules) SanitiseChange(old, new string) string {
	if utf8.RuneCountInString(new) > utf8.RuneCountInString(old)+1 {
		return sanitisePaste(new)
	}
	return new
}

func sanitisePaste(s string) string {
	noControls := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	t := strings.TrimSpace(noControls)
	looksLikeNumber := t != "" && strings.IndexFunc(t, func(r rune) bool {
		return !strings.ContainsRune("0123456789+*#-().  ", r)
	}) < 0 && strings.IndexFunc(t, unicode.IsNumber) >= 0
	if !looksLikeNumber {
		return t
	}
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune("0123456789+*#", r) {
			return r
		}
		return -1
	}, t)
}

func (testRules) CanStartTransfer(t domain.Option[domain.TransferProgress]) bool {
	p, ok := t.Get()
	return !(ok && p.IsInProgress())
}

// Sanitize is a reduced text::sanitize: drops control and format characters (bidi overrides included), reads tab, CR
// and LF as one space, collapses runs of spaces, trims, and cuts at max characters with an ellipsis.
func (testRules) Sanitize(raw string, maxCharacters int) string {
	var b strings.Builder
	lastSpace := true
	for _, r := range raw {
		switch {
		case unicode.IsControl(r):
			if (r == '\t' || r == '\n' || r == '\r') && !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		case unicode.Is(unicode.Cf, r), r == 0x2028, r == 0x2029:
		case unicode.IsSpace(r):
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		default:
			lastSpace = false
			b.WriteRune(r)
		}
	}
	text := strings.Trim(b.String(), " ")
	if utf8.RuneCountInString(text) > maxCharacters {
		cut := []rune(text)[:maxCharacters]
		text = strings.Trim(string(cut), " ") + "…"
	}
	return text
}

func (r testRules) SanitizeDefault(raw string) string { return r.Sanitize(raw, 64) }

// ---- AccountStorage: storage::load_accounts and PasswordHints ----

type testStorage struct{}

func hintKey(id platform.AppIdentity, account domain.UUID) string {
	return id.PrefKey("hasPassword." + account.String())
}

func (testStorage) SetPasswordHint(prefs platform.Preferences, id platform.AppIdentity, account domain.UUID, has bool) {
	if has {
		platform.SetBool(prefs, hintKey(id, account), true)
	} else {
		prefs.Remove(hintKey(id, account))
	}
}

// LoadAccounts reproduces storage/mod.rs:96-153 including its suspected defect (a): mode is set to Core before
// saved_accounts() is read, and a read failure returns with the mode still Core.
func (testStorage) LoadAccounts(loc i18n.Localizer, eng engine.EngineClient, secrets platform.SecretStore, prefs platform.Preferences, id platform.AppIdentity) AccountLoad {
	var load AccountLoad
	status := eng.PersistenceStatus()
	switch {
	case status.IsEnabled():
		load.Mode = domain.Some(StorageCore)
	case status.IsUnavailable():
		load.Mode = domain.Some(StorageSessionOnly)
		load.Issues = append(load.Issues, AccountStorageIssue{
			Kind: IssueDatabaseUnavailable, Title: loc.T(i18n.DatabaseNotOpened),
			Detail: loc.Tr(i18n.DatabaseNotOpenedDetail, i18n.A("reason", status.Reason())), Path: domain.Some(status.Path()),
		})
		return load
	default:
		load.Mode = domain.Some(StorageSessionOnly)
		return load
	}
	saved, err := eng.SavedAccounts()
	if err != nil {
		ee := asEngineError(err)
		load.Issues = append(load.Issues, AccountStorageIssue{
			Kind: IssueLoadFailed, Title: loc.T(i18n.SavedAccountsNotRead),
			Detail: domain.PresentableErrorFromEngine(loc, ee, i18n.ActionReadSavedAccounts).Detail,
		})
		return load // mode stays Core: defect (a)
	}
	for _, row := range saved {
		s, ok := domain.StoredAccountFromSaved(row, false).Get()
		if !ok {
			continue
		}
		hint := platform.GetBool(prefs, hintKey(id, s.ID)).UnwrapOr(false)
		pw, err := secrets.Password(s.ID)
		switch {
		case err != nil:
			load.Errors = append(load.Errors, domain.NewPresentableError(domain.FailedTitle(loc, i18n.ActionReadSavedPassword), secretText(loc, err)))
			s.HasPassword = true
			load.Accounts = append(load.Accounts, LoadedAccount{Settings: s, PasswordRequired: true})
		case pw.IsSome():
			s.HasPassword = true
			load.Accounts = append(load.Accounts, LoadedAccount{Settings: s, Password: pw})
		case hint:
			s.HasPassword = true
			load.Accounts = append(load.Accounts, LoadedAccount{Settings: s, PasswordRequired: true})
		default:
			s.HasPassword = false
			load.Accounts = append(load.Accounts, LoadedAccount{Settings: s})
		}
	}
	return load
}

// ---- AudioPolicy: presentation::audio ----

type testAudio struct{}

func encodeKey(k AudioDeviceKey) string { return k.Driver + "\x1f" + k.Name }

func decodeKey(s string) domain.Option[AudioDeviceKey] {
	driver, name, ok := strings.Cut(s, "\x1f")
	if !ok || name == "" {
		return domain.None[AudioDeviceKey]()
	}
	return domain.Some(AudioDeviceKey{Name: name, Driver: driver})
}

func (testAudio) LoadPreference(prefs platform.Preferences, id platform.AppIdentity) AudioPreference {
	read := func(k string) domain.Option[AudioDeviceKey] {
		s, ok := prefs.GetString(id.PrefKey(k)).Get()
		if !ok {
			return domain.None[AudioDeviceKey]()
		}
		return decodeKey(s)
	}
	return AudioPreference{Input: read("audioInput"), Output: read("audioOutput")}
}

func (testAudio) SavePreference(p AudioPreference, prefs platform.Preferences, id platform.AppIdentity) {
	for _, kv := range []struct {
		k string
		v domain.Option[AudioDeviceKey]
	}{{"audioInput", p.Input}, {"audioOutput", p.Output}} {
		if key, ok := kv.v.Get(); ok {
			prefs.SetString(id.PrefKey(kv.k), encodeKey(key))
		} else {
			prefs.Remove(id.PrefKey(kv.k))
		}
	}
}

func (testAudio) Resolve(p AudioPreference, devices []domain.AudioDevice) AudioPlan {
	pick := func(key domain.Option[AudioDeviceKey], usable func(domain.AudioDevice) bool) (domain.AudioDeviceSelection, domain.Option[AudioDeviceKey]) {
		k, ok := key.Get()
		if !ok {
			return domain.SystemDefaultSelection(), domain.None[AudioDeviceKey]()
		}
		for _, d := range devices {
			if usable(d) && d.Name == k.Name && d.Driver == k.Driver {
				return domain.DeviceSelection(d.ID), domain.None[AudioDeviceKey]()
			}
		}
		return domain.SystemDefaultSelection(), domain.Some(k)
	}
	ci, mi := pick(p.Input, func(d domain.AudioDevice) bool { return d.InputChannels > 0 })
	co, mo := pick(p.Output, func(d domain.AudioDevice) bool { return d.OutputChannels > 0 })
	return AudioPlan{Capture: ci, Playback: co, MissingInput: mi, MissingOutput: mo}
}

func (testAudio) Notices(loc i18n.Localizer, plan AudioPlan) []string {
	var n []string
	if k, ok := plan.MissingInput.Get(); ok {
		n = append(n, loc.Tr(i18n.MicrophoneNotConnected, i18n.A("name", k.Name)))
	}
	if k, ok := plan.MissingOutput.Get(); ok {
		n = append(n, loc.Tr(i18n.SpeakerNotConnected, i18n.A("name", k.Name)))
	}
	return n
}

func (testAudio) Choices(loc i18n.Localizer, devices []domain.AudioDevice, saved domain.Option[AudioDeviceKey], input bool) []AudioChoice {
	var usable []domain.AudioDevice
	for _, d := range devices {
		if (input && d.InputChannels > 0) || (!input && d.OutputChannels > 0) {
			usable = append(usable, d)
		}
	}
	title := loc.T(i18n.SystemDefault)
	for _, d := range usable {
		if (input && d.IsDefaultInput) || (!input && d.IsDefaultOutput) {
			title = loc.Tr(i18n.SystemDefaultNamed, i18n.A("name", d.Name))
			break
		}
	}
	out := []AudioChoice{{Title: title, Connected: true}}
	for _, d := range usable {
		out = append(out, AudioChoice{Key: domain.Some(AudioDeviceKey{Name: d.Name, Driver: d.Driver}), Title: d.Name, Connected: true})
	}
	if s, ok := saved.Get(); ok {
		found := false
		for _, d := range usable {
			if d.Name == s.Name && d.Driver == s.Driver {
				found = true
			}
		}
		if !found {
			out = append(out, AudioChoice{Key: saved, Title: loc.Tr(i18n.DeviceNotConnected, i18n.A("name", s.Name)), Connected: false})
		}
	}
	return out
}

// ---- rigs and fixtures ----

func seams() RigSeams { return RigSeams{Rules: testRules{}, Storage: testStorage{}} }

func newRig() *Rig          { return NewRig(seams()) }
func newUnstartedRig() *Rig { return NewUnstartedRig(seams()) }

func uuid(n uint64) domain.UUID { return domain.UUIDFromUint64(n) }

func storedAcc(n uint64, user string) domain.StoredAccount {
	return domain.NewStoredAccount(uuid(n), user, "pbx")
}

func assertEq[T comparable](t *testing.T, got, want T, what string) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}
}

func assertTrue(t *testing.T, cond bool, what string) {
	t.Helper()
	if !cond {
		t.Fatalf("expected: %s", what)
	}
}

func assertStrings(t *testing.T, got, want []string, what string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %q, want %q", what, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s: got %q, want %q", what, got, want)
		}
	}
}

func assertNoErr(t *testing.T, err error, what string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: unexpected error %v", what, err)
	}
}

func assertErr(t *testing.T, err error, what string) domain.PresentableError {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: expected an error", what)
	}
	p, ok := Presentable(err)
	if !ok {
		t.Fatalf("%s: error %v is not an intents.Error", what, err)
	}
	return p
}
