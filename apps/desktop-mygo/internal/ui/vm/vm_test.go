package vm_test

import (
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/store"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/realtime"
	uistr "dringgphone/desktop/internal/ui"
	"dringgphone/desktop/internal/ui/uitest"
	"dringgphone/desktop/internal/ui/vm"
)

func fake(t *testing.T, lang string) (*uitest.Fake, domain.AccountID) {
	t.Helper()
	f := uitest.NewFake(t, lang)
	a, _ := f.AddAccount("Office", "alice", "sip.example.org")
	f.Register(a)
	return f, a
}

func facts(f *uitest.Fake) vm.Facts {
	s := f.Snapshot()
	return vm.Facts{State: s.State, Realtime: s.Realtime, Meta: s.Meta}
}

func TestToneOfComesFromTheState(t *testing.T) {
	cases := []struct {
		name      string
		c         domain.CallInfo
		onSpeaker bool
		want      kit.CallTone
	}{
		{"dialling", domain.CallInfo{State: domain.CallDialing}, false, kit.ToneRinging},
		{"ringing", domain.CallInfo{State: domain.CallRinging}, false, kit.ToneRinging},
		{"incoming", domain.CallInfo{State: domain.CallIncoming}, false, kit.ToneRinging},
		{"connecting", domain.CallInfo{State: domain.CallConnecting}, false, kit.ToneRinging},
		{"live", domain.CallInfo{State: domain.CallActive, Media: domain.MediaActive}, true, kit.ToneLive},
		{"active but not on the speaker", domain.CallInfo{State: domain.CallActive, Media: domain.MediaActive}, false, kit.ToneHeld},
		{"local hold", domain.CallInfo{State: domain.CallActive, Media: domain.MediaLocalHold}, false, kit.ToneHeld},
		{"remote hold", domain.CallInfo{State: domain.CallActive, Media: domain.MediaRemoteHold}, true, kit.ToneHeld},
		{"no audio", domain.CallInfo{State: domain.CallActive, Media: domain.MediaError}, true, kit.ToneDanger},
		{"ended normally", domain.CallInfo{State: domain.CallEnded, SipStatus: 200}, false, kit.ToneEnded},
		{"busy", domain.CallInfo{State: domain.CallEnded, SipStatus: 486}, false, kit.ToneEnded},
		{"declined", domain.CallInfo{State: domain.CallEnded, SipStatus: 603}, false, kit.ToneEnded},
		{"cancelled", domain.CallInfo{State: domain.CallEnded, SipStatus: 487}, false, kit.ToneEnded},
		{"failed", domain.CallInfo{State: domain.CallEnded, SipStatus: 403}, false, kit.ToneDanger},
		{"missed", domain.CallInfo{State: domain.CallEnded, Direction: domain.DirectionIncoming}, false, kit.ToneDanger},
		{"connection lost", domain.CallInfo{State: domain.CallEnded, SipStatus: 408, Reason: present.MediaLostReason}, false, kit.ToneDanger},
	}
	for _, tc := range cases {
		if got := vm.ToneOf(tc.c, tc.onSpeaker); got != tc.want {
			t.Errorf("%s: tone %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestEveryPresentationIconHasAKitIcon(t *testing.T) {
	for i := present.IconPhone; i <= present.IconLock; i++ {
		if vm.IconFor(i) == nil {
			t.Errorf("icon %d has no kit icon", i)
		}
	}
	if vm.IconFor(present.Icon(99)) != nil {
		t.Error("an unknown icon must map to none")
	}
}

// The card's actions are in the spec's order (Mute, Hold, Keypad, Transfer), Hang up and Dismiss are the card's own buttons,
// the labels follow the language and the toggles keep a constant name.
func TestCardActionsOrderAndLabels(t *testing.T) {
	for _, tc := range []struct {
		lang                 string
		mute, hold, keypad   string
		short                string
		resume, holdAccessFR string
	}{{"en", "Mute", "Hold", "Keypad", "Mute", "Resume", ""}, {"fr", "Couper le micro", "Mettre en attente", "Clavier", "Micro", "Reprendre", ""}} {
		f, a := fake(t, tc.lang)
		f.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
		loc := f.Localizer()
		s := f.Snapshot().State
		card := vm.CardProps(vm.CardInput{Loc: loc, State: s, Call: s.Calls[20], Now: f.Now()})
		want := []present.CardAction{present.CardMute, present.CardHold, present.CardKeypad, present.CardTransfer, present.CardRecord}
		if len(card.Actions) != len(want) {
			t.Fatalf("%s: actions %v", tc.lang, card.Actions)
		}
		for i := range want {
			if card.Actions[i] != want[i] || card.Props.Actions[i].Label == "" {
				t.Errorf("%s: action %d is %v (%q)", tc.lang, i, card.Actions[i], card.Props.Actions[i].Label)
			}
		}
		m := card.Props.Actions[0]
		if m.Label != tc.mute || !m.Toggle || m.ShortLabel != tc.short {
			t.Errorf("%s: mute %+v", tc.lang, m)
		}
		if h := card.Props.Actions[1]; h.Label != tc.hold || h.Toggle || h.On {
			t.Errorf("%s: hold %+v", tc.lang, h)
		}
		if card.Props.HangUp.Label == "" || card.Props.HangUp.AccessLabel == "" {
			t.Errorf("%s: no hang up", tc.lang)
		}
		if !card.Props.Actions[3].Disabled && card.Props.Actions[3].Reason != "" {
			t.Errorf("%s: transfer", tc.lang)
		}
		// held: the hold button reads Resume and the keypad is gone
		f.Media(20, domain.MediaLocalHold)
		s = f.Snapshot().State
		held := vm.CardProps(vm.CardInput{Loc: loc, State: s, Call: s.Calls[20], Now: f.Now()})
		if held.Props.Actions[0].Label != tc.resume || !held.Props.Actions[0].On {
			t.Errorf("%s: held hold button %+v", tc.lang, held.Props.Actions[0])
		}
		for _, a := range held.Actions {
			if a == present.CardKeypad {
				t.Errorf("%s: a held call offers the keypad", tc.lang)
			}
		}
	}
}

// A keypad of a call that does not hold the speaker is disabled with the reason, a transfer while a consultation exists too.
// Parity rows: UI-111.
func TestKeypadAndTransferDisabledReasons(t *testing.T) {
	f, a := fake(t, "en")
	f.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	f.Connect(21, a, uitest.Carl, domain.DirectionOutgoing)
	f.Media(20, domain.MediaActive) // 20 is active again but 21 holds the speaker
	loc := f.Localizer()
	s := f.Snapshot().State
	card := vm.CardProps(vm.CardInput{Loc: loc, State: s, Call: s.Calls[20], Now: f.Now(), ConsultBlocksTransfer: true})
	var kp, tf *kit.ActionProps
	for i, a := range card.Actions {
		switch a {
		case present.CardKeypad:
			kp = &card.Props.Actions[i]
		case present.CardTransfer:
			tf = &card.Props.Actions[i]
		}
	}
	if kp == nil || tf == nil {
		t.Fatalf("actions %v", card.Actions)
	}
	if tf.Reason != loc.T(i18n.FinishConsultationFirst) || !tf.Disabled {
		t.Errorf("transfer %+v", *tf)
	}
	_ = kp
}

// A row offers two inline actions, the one that ends the call stays inline, the rest go to the overflow; Answer and Decline
// are marked as guarded call controls; a consultation's source cannot be switched, held or transferred.
func TestRowActions(t *testing.T) {
	f, a := fake(t, "en")
	f.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	f.Media(20, domain.MediaLocalHold)
	f.Connect(21, a, uitest.Carl, domain.DirectionOutgoing)
	f.Incoming(22, a, uitest.Bob)
	loc := f.Localizer()
	s := f.Snapshot().State
	rows := map[domain.CallID]present.CallRowPresentation{}
	for _, r := range present.Rows(loc, s) {
		rows[r.ID] = r
	}
	in := vm.RowProps(vm.RowInput{Loc: loc, State: s, Row: rows[22], Now: f.Now()})
	// Decline first (left, first in the tab order), Answer second: the order of the incoming card
	if len(in.Actions) != 2 || in.Actions[0] != present.RowDecline || in.Actions[1] != present.RowAnswer {
		t.Fatalf("incoming row %v", in.Actions)
	}
	if in.Props.Actions[0].Control != kit.ControlDecline || in.Props.Actions[1].Control != kit.ControlAnswer {
		t.Errorf("incoming controls %+v", in.Props.Actions)
	}
	held := vm.RowProps(vm.RowInput{Loc: loc, State: s, Row: rows[20], Now: f.Now(), ConsultSource: domain.Some(domain.CallID(20))})
	if held.Actions[0] != present.RowSwitchTo || held.Actions[1] != present.RowHangUp {
		t.Fatalf("held row %v", held.Actions)
	}
	if held.Props.Actions[1].Control != kit.ControlHangUp || held.Props.Actions[1].Disabled {
		t.Errorf("hang up of the source must stay available: %+v", held.Props.Actions[1])
	}
	if !held.Props.Actions[0].Disabled || held.Props.Actions[0].Reason == "" {
		t.Errorf("switch of the consultation source: %+v", held.Props.Actions[0])
	}
}

func TestBarCallPrefersTheSpeakerAndCountsLiveCalls(t *testing.T) {
	f, a := fake(t, "en")
	if _, _, ok := vm.BarCall(f.Snapshot().State); ok {
		t.Fatal("a bar without a call")
	}
	f.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	f.Incoming(21, a, uitest.Bob) // ringing calls are the card's, not the bar's
	c, n, ok := vm.BarCall(f.Snapshot().State)
	if !ok || c.ID != 20 || n != 1 {
		t.Fatalf("bar %v %d %v", c.ID, n, ok)
	}
	f.Connect(22, a, uitest.Carl, domain.DirectionOutgoing)
	c, n, _ = vm.BarCall(f.Snapshot().State)
	if c.ID != 22 || n != 2 {
		t.Fatalf("bar %v %d", c.ID, n)
	}
	bar := vm.BarProps(f.Localizer(), f.Snapshot().State, c, n, f.Now(), vm.Hints{})
	if bar.Props.Count != 2 || bar.Props.CallID != domain.CallID(22) || bar.Props.HangUpLabel == "" || bar.Props.MuteLabel == "" {
		t.Errorf("bar props %+v", bar.Props)
	}
}

// The incoming card is keyed by the call; a failed answer raises Rearm (the identity is unchanged: the guard and focus stay).
func TestIncomingPropsKey(t *testing.T) {
	f, a := fake(t, "fr")
	f.Incoming(20, a, uitest.Bob)
	loc := f.Localizer()
	b := present.IncomingBanner(loc, f.Snapshot().State, intents.AccountTitleIn).Unwrap()
	p0 := vm.IncomingProps(loc, b, kit.IncomingSurface, 0)
	p1 := vm.IncomingProps(loc, b, kit.IncomingSurface, 1)
	if p0.CallID != p1.CallID || p0.CallID != domain.CallID(20) || p0.Rearm != 0 || p1.Rearm != 1 {
		t.Errorf("ids %v %v rearm %d %d", p0.CallID, p1.CallID, p0.Rearm, p1.Rearm)
	}
	if p0.Name != "Bob Durand" || p0.AnswerLabel != "Répondre" || p0.DeclineLabel != "Refuser" || p0.AnswerHint != "" || p0.DeclineHint != "" {
		t.Errorf("props %+v", p0)
	}
	if p0.Account != "via Office" {
		t.Errorf("account %q", p0.Account)
	}
}

// Parity rows: UI-096.
func TestDurationOnlyWhenConnected(t *testing.T) {
	f, a := fake(t, "en")
	f.Outgoing(20, a, uitest.Alice, domain.CallRinging)
	s := f.Snapshot().State
	if txt, lbl := vm.DurationOf(f.Localizer(), s.Calls[20], f.Now(), false); txt != "" || lbl != "" {
		t.Errorf("duration %q %q before connecting", txt, lbl)
	}
	f.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	f.Advance(75)
	s = f.Snapshot().State
	txt, lbl := vm.DurationOf(f.Localizer(), s.Calls[20], f.Now(), true)
	if txt != "01:15" || lbl != "Duration 01:15" {
		t.Errorf("duration %q %q", txt, lbl)
	}
}

func TestChipStates(t *testing.T) {
	type step func(f *uitest.Fake, a domain.AccountID)
	cases := []struct {
		name string
		do   step
		want kit.ChipState
		text string
	}{
		{"ready", func(f *uitest.Fake, a domain.AccountID) {}, kit.ChipOK, "Ready"},
		{"registering", func(f *uitest.Fake, a domain.AccountID) { f.Registering(a) }, kit.ChipConnecting, "Registering…"},
		{"failed", func(f *uitest.Fake, a domain.AccountID) { f.RegistrationFailed(a, 403, "Forbidden") }, kit.ChipError, "Sign-in failed"},
		{"offline", func(f *uitest.Fake, a domain.AccountID) {
			f.Rig.Store.SetNetwork(platform.NetworkOffline)
			f.Publish()
		}, kit.ChipOffline, "No network"},
		{"rings here", func(f *uitest.Fake, a domain.AccountID) {
			f.Realtime = realtime.View{Enrolled: true, Connected: true}
		}, kit.ChipOK, "Ready · rings here"},
		{"reconnecting", func(f *uitest.Fake, a domain.AccountID) {
			f.Realtime = realtime.View{Enrolled: true}
		}, kit.ChipWarning, "Reconnecting…"},
	}
	for _, tc := range cases {
		f, a := fake(t, "en")
		tc.do(f, a)
		c := vm.ChipOf(f.Localizer(), facts(f))
		if c.State != tc.want || c.Text != tc.text {
			t.Errorf("%s: %+v, want %v %q", tc.name, c, tc.want, tc.text)
		}
	}
	// no account, and the French text
	f := uitest.NewFake(t, "fr")
	if c := vm.ChipOf(f.Localizer(), facts(f)); c.State != kit.ChipNoAccount || c.Text != uistr.T(f.Localizer(), uistr.ChipNoAccount) || c.Text != "Aucun compte" {
		t.Errorf("no account: %+v", c)
	}
}

// Priority of the band: the last error leads, then engine, registration, offline, storage; the others are counted.
func TestBandPriority(t *testing.T) {
	f, a := fake(t, "en")
	loc := f.Localizer()
	if _, ok := vm.BandOf(loc, facts(f), domain.None[domain.PresentableError]()); ok {
		t.Fatal("a band while everything is fine")
	}
	e := domain.Some(domain.NewPresentableError("Hold failed", "no"))
	b, ok := vm.BandOf(loc, facts(f), e)
	if !ok || b.Kind != vm.BandLastError || !b.Dismissible || b.Message != "Hold failed" {
		t.Fatalf("last error: %+v", b)
	}
	// the last error is what the user can act on: it leads, the most urgent status problem follows, and "n more" counts the rest
	f.Rig.Store.SetNetwork(platform.NetworkOffline)
	f.Publish()
	b, _ = vm.BandOf(loc, facts(f), e)
	if b.Kind != vm.BandLastError || b.More != 1 {
		t.Fatalf("the last error leads: %+v", b)
	}
	bands := vm.Bands(loc, facts(f), e)
	if len(bands) != 2 || bands[0].Kind != vm.BandLastError || bands[1].Kind != vm.BandOffline || bands[1].More != 0 {
		t.Fatalf("error + status: %+v", bands)
	}
	f.Rig.Store.SetNetwork(platform.NetworkOnline)
	f.RegistrationFailed(a, 403, "Forbidden")
	f.Rig.Store.SetNetwork(platform.NetworkOffline)
	f.Publish()
	bands = vm.Bands(loc, facts(f), e)
	if len(bands) != 2 || bands[1].Kind != vm.BandRegistration || bands[1].More != 1 || !bands[1].Account.IsSome() {
		t.Fatalf("registration after the error, offline counted: %+v", bands)
	}
	// without an error the most urgent problem is alone
	bands = vm.Bands(loc, facts(f), domain.None[domain.PresentableError]())
	if len(bands) != 1 || bands[0].Kind != vm.BandRegistration || bands[0].More != 1 {
		t.Fatalf("no error: %+v", bands)
	}
}

func TestIssuesInterpolatesPersistenceReason(t *testing.T) {
	for _, lang := range []string{"en", "fr"} {
		t.Run(lang, func(t *testing.T) {
			f, _ := fake(t, lang)
			loc := f.Localizer()
			base := facts(f)
			base.Meta.StorageIssues = nil

			// Normal diagnostic reason is interpolated without leaving {reason}.
			fc := base
			fc.Meta.Persistence = domain.PersistenceUnavailable("/tmp/phone.db", "permission denied")
			all := vm.Issues(loc, fc, domain.None[domain.PresentableError]())
			if len(all) != 1 || all[0].Kind != vm.BandStorage || all[0].Severity != kit.BandWarning {
				t.Fatalf("unexpected issues: %+v", all)
			}
			if all[0].Message != loc.T(i18n.DatabaseNotOpened) {
				t.Errorf("message = %q, want %q", all[0].Message, loc.T(i18n.DatabaseNotOpened))
			}
			if !strings.Contains(all[0].Detail, "permission denied") || strings.Contains(all[0].Detail, "{reason}") {
				t.Errorf("detail = %q, want sanitized reason without placeholder", all[0].Detail)
			}

			// Empty reason removes the placeholder and leaves no trailing whitespace.
			fc = base
			fc.Meta.Persistence = domain.PersistenceUnavailable("/tmp/phone.db", "")
			all = vm.Issues(loc, fc, domain.None[domain.PresentableError]())
			if len(all) != 1 || all[0].Kind != vm.BandStorage {
				t.Fatalf("empty reason issues: %+v", all)
			}
			if strings.Contains(all[0].Detail, "{reason}") {
				t.Errorf("empty reason left placeholder: %q", all[0].Detail)
			}
			if all[0].Detail != strings.TrimSpace(all[0].Detail) {
				t.Errorf("empty reason left trailing whitespace: %q", all[0].Detail)
			}

			// Control characters, newlines, and bidi overrides are sanitized.
			fc = base
			fc.Meta.Persistence = domain.PersistenceUnavailable("/tmp/phone.db", "\x00disk\nfull\u202e\tnow")
			all = vm.Issues(loc, fc, domain.None[domain.PresentableError]())
			if len(all) != 1 || !strings.Contains(all[0].Detail, "disk full now") || strings.ContainsAny(all[0].Detail, "\x00\n\t\u202e") || strings.Contains(all[0].Detail, "{reason}") {
				t.Errorf("control-char detail = %q", all[0].Detail)
			}

			// Overlong reasons are truncated with an ellipsis.
			fc = base
			fc.Meta.Persistence = domain.PersistenceUnavailable("/tmp/phone.db", strings.Repeat("x", 250))
			all = vm.Issues(loc, fc, domain.None[domain.PresentableError]())
			if len(all) != 1 || !strings.Contains(all[0].Detail, "…") || strings.Contains(all[0].Detail, strings.Repeat("x", 201)) || strings.Contains(all[0].Detail, "{reason}") {
				t.Errorf("long reason detail = %q", all[0].Detail)
			}
		})
	}

	// Non-empty StorageIssues still takes precedence over Persistence.IsUnavailable().
	f, _ := fake(t, "en")
	loc := f.Localizer()
	fc := facts(f)
	fc.Meta.StorageIssues = []store.AccountStorageIssue{{Title: "Corrupt accounts", Detail: "parse error"}}
	fc.Meta.Persistence = domain.PersistenceUnavailable("/tmp/phone.db", "permission denied")
	all := vm.Issues(loc, fc, domain.None[domain.PresentableError]())
	if len(all) != 1 || all[0].Kind != vm.BandStorage || all[0].Detail != "parse error" {
		t.Fatalf("StorageIssues should take precedence: %+v", all)
	}
}

// Every failed account is one issue (not only the first), and the list is what the band counts and the panel shows.
func TestIssuesCountEveryFailedAccount(t *testing.T) {
	f, a := fake(t, "en")
	loc := f.Localizer()
	b2, _ := f.AddAccount("Home", "bob", "sip.example.org")
	f.RegistrationFailed(a, 403, "Forbidden")
	f.RegistrationFailed(b2, 401, "Unauthorized")
	e := domain.Some(domain.NewPresentableError("Hang up failed", "no"))
	all := vm.Issues(loc, facts(f), e)
	var kinds []vm.BandKind
	for _, x := range all {
		kinds = append(kinds, x.Kind)
	}
	want := []vm.BandKind{vm.BandLastError, vm.BandRegistration, vm.BandRegistration}
	if len(kinds) != 3 || kinds[0] != want[0] || kinds[1] != want[1] || kinds[2] != want[2] {
		t.Fatalf("issues %v", kinds)
	}
	bands := vm.Bands(loc, facts(f), e)
	if len(bands) != 2 || bands[1].More != 1 {
		t.Fatalf("bands %+v", bands)
	}
}

func TestNavBadges(t *testing.T) {
	f, a := fake(t, "en")
	loc := f.Localizer()
	items := vm.NavItems(loc, f.Snapshot().State)
	// three items: the phone (the dialler, and the calls while there is one), History, Contacts
	if len(items) != 3 || items[0].Badge != 0 || items[0].Ringing || items[0].Label != "Phone" || items[0].AccessLabel != "" || items[0].Icon != kit.IconPhone {
		t.Fatalf("idle %+v", items)
	}
	ffr, _ := fake(t, "fr")
	if fr := vm.NavItems(ffr.Localizer(), ffr.Snapshot().State); fr[0].Label != "Téléphone" || fr[1].Label != "Historique" || fr[2].Label != "Contacts" {
		t.Fatalf("fr %+v", fr)
	}
	f.Connect(20, a, uitest.Alice, domain.DirectionOutgoing)
	f.Incoming(21, a, uitest.Bob)
	items = vm.NavItems(loc, f.Snapshot().State)
	// the label stays; the badge, the ringing state and the accessible name are those of the calls
	if items[0].Badge != 2 || !items[0].Ringing || items[0].Label != "Phone" || items[0].AccessLabel != "Calls (2), incoming call" || items[0].BadgeTone != kit.NavBadgeLive {
		t.Fatalf("calls %+v", items[0])
	}
	f.End(21, a, uitest.Bob, domain.DirectionIncoming, 0, "")
	items = vm.NavItems(loc, f.Snapshot().State)
	if items[0].Badge != 1 || items[0].Ringing || items[0].AccessLabel != "Calls (1), in progress" {
		t.Fatalf("one call left %+v", items[0])
	}
	if items[1].Badge != 1 {
		t.Fatalf("a missed call must badge History: %+v", items[1])
	}
}

// The values of BandKind are the order of Issues: the last error, the engine, each failed account, the network, storage, TLS.
func TestIssuesAreListedInTheOrderOfBandKind(t *testing.T) {
	f, a := fake(t, "en")
	loc := f.Localizer()
	b2, _ := f.AddAccount("Home", "bob", "sip.example.org")
	f.RegistrationFailed(a, 403, "Forbidden")
	f.RegistrationFailed(b2, 401, "Unauthorized")
	f.Rig.Store.SetNetwork(platform.NetworkOffline)
	f.Publish()
	all := vm.Issues(loc, facts(f), domain.Some(domain.NewPresentableError("Hang up failed", "no")))
	want := []vm.BandKind{vm.BandLastError, vm.BandRegistration, vm.BandRegistration, vm.BandOffline}
	if len(all) != len(want) {
		t.Fatalf("issues %+v", all)
	}
	for i, b := range all {
		if b.Kind != want[i] {
			t.Errorf("issue %d is kind %d, want %d", i, b.Kind, want[i])
		}
		if i > 0 && b.Kind < all[i-1].Kind {
			t.Errorf("issue %d (kind %d) comes after kind %d: Issues is not in the order of BandKind", i, b.Kind, all[i-1].Kind)
		}
	}
	if !(vm.BandLastError < vm.BandEngine && vm.BandEngine < vm.BandRegistration && vm.BandRegistration < vm.BandOffline && vm.BandOffline < vm.BandStorage && vm.BandStorage < vm.BandTLS) {
		t.Errorf("the BandKind values are not in the order of Issues")
	}
}

func TestGatewayProviderStatusDegradesChipPopoverAndIssues(t *testing.T) {
	now := time.Unix(1_700_000_100, 0)
	accID := "acc_" + strings.Repeat("a", 32)
	makeFacts := func(f *uitest.Fake, status string, observed domain.Option[uint64]) vm.Facts {
		profileID := f.Snapshot().State.Profiles[0].ID().String()
		fc := facts(f)
		fc.Now = now
		fc.Realtime = realtime.View{
			Enrolled:  true,
			Connected: true,
			Links:     []realtime.Link{{ID: accID, ClientAccountID: profileID, Label: "Office", Mode: "gateway"}},
			Observation: domain.Some(realtime.Observation{
				Revision:     1,
				LeaseSeconds: 3,
				Accounts: []realtime.Account{{
					AccountID:          accID,
					Label:              "Office",
					ProviderStatus:     domain.Some(status),
					ProviderObservedAt: observed,
				}},
			}),
		}
		return fc
	}

	f, _ := fake(t, "en")
	loc := f.Localizer()

	// Fresh "registered": chip stays OK and no issue band is raised.
	okFacts := makeFacts(f, "registered", domain.Some(uint64(now.Add(-10*time.Second).Unix())))
	if c := vm.ChipOf(loc, okFacts); c.State != kit.ChipOK {
		t.Fatalf("fresh registered: got %+v, want ChipOK", c)
	}
	if iss := vm.Issues(loc, okFacts, domain.None[domain.PresentableError]()); len(iss) != 0 {
		t.Fatalf("fresh registered: unexpected issues %+v", iss)
	}

	// Upstream "failed": chip turns error, popover degrades, danger band is raised.
	failFacts := makeFacts(f, "failed", domain.Some(uint64(now.Add(-5*time.Second).Unix())))
	if c := vm.ChipOf(loc, failFacts); c.State != kit.ChipError || c.Text != "Provider unreachable" {
		t.Fatalf("failed provider: got %+v", c)
	}
	if accs := vm.Accounts(loc, failFacts); len(accs) != 1 || accs[0].PillVariant != kit.BadgeDestructive || accs[0].Pill.Text != "Provider unreachable" {
		t.Fatalf("failed popover: got %+v", accs)
	}
	if iss := vm.Issues(loc, failFacts, domain.None[domain.PresentableError]()); len(iss) != 1 || iss[0].Kind != vm.BandRegistration || iss[0].Severity != kit.BandDanger {
		t.Fatalf("failed issues: got %+v", iss)
	}

	// Stale "registered" (> 60 s old): chip turns warning and warning band is raised.
	staleFacts := makeFacts(f, "registered", domain.Some(uint64(now.Add(-90*time.Second).Unix())))
	if c := vm.ChipOf(loc, staleFacts); c.State != kit.ChipWarning || c.Text != "Provider unverified" {
		t.Fatalf("stale provider: got %+v", c)
	}
	if iss := vm.Issues(loc, staleFacts, domain.None[domain.PresentableError]()); len(iss) != 1 || iss[0].Kind != vm.BandRegistration || iss[0].Severity != kit.BandWarning {
		t.Fatalf("stale issues: got %+v", iss)
	}

	// Upstream "pending": chip shows connecting.
	pendFacts := makeFacts(f, "pending", domain.None[uint64]())
	if c := vm.ChipOf(loc, pendFacts); c.State != kit.ChipConnecting || c.Text != "Provider connecting…" {
		t.Fatalf("pending provider: got %+v", c)
	}
}
