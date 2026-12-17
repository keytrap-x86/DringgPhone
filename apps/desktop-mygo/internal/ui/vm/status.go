package vm

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/intents"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/internal/core/state"
	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/realtime"
	uistr "dringgphone/desktop/internal/ui"
)

// Facts is the part of the application snapshot the status area reads.
type Facts struct {
	State    *state.AppState
	Realtime realtime.View
	Meta     intents.Meta
	// Now overrides time.Now() when evaluating upstream provider staleness (zero uses time.Now()).
	Now time.Time
}

func providerHealthOf(f Facts, local domain.UUID) realtime.ProviderHealth {
	now := f.Now
	if now.IsZero() {
		now = time.Now()
	}
	return f.Realtime.ProviderHealthAt(local, now)
}

// health is the registration health of one saved account, as the tray aggregate decides it: an account the user switched off
// does not count, one that is saved but unknown to the engine is failed.
type health int

const (
	healthIgnored health = iota
	healthOK
	healthPending
	healthFailed
)

func healthOf(s *state.AppState, p state.AccountProfile) health {
	if !p.Settings.Enabled {
		return healthIgnored
	}
	if p.PasswordRequired || p.EngineError.IsSome() {
		return healthFailed
	}
	a, ok := s.RegistrationOf(p).Get()
	if !ok {
		return healthFailed
	}
	switch a.Registration {
	case domain.RegistrationRegistered:
		return healthOK
	case domain.RegistrationFailed:
		return healthFailed
	}
	return healthPending
}

// Chip is the title bar's status chip: one state, one short text, a longer detail for the tooltip.
type Chip struct {
	State kit.ChipState
	Text  string
	// Detail names the account behind a failure ("Office: Failed: 403").
	Detail string
}

// ChipOf is the aggregate of the accounts and of the call-receiving device (docs/ui-spec.md 5, worst account wins). The device
// part appears only when the realtime link is in use.
func ChipOf(loc i18n.Localizer, f Facts) Chip {
	s := f.State
	switch s.Engine.Kind {
	case state.EngineStarting:
		return Chip{State: kit.ChipConnecting, Text: loc.T(i18n.EngineStarting)}
	case state.EngineFailed:
		return Chip{State: kit.ChipError, Text: loc.T(i18n.EngineFailed), Detail: present.EngineStatusPresentation(loc, s.Engine).Detail.UnwrapOr("")}
	case state.EngineStopped:
		return Chip{State: kit.ChipWarning, Text: loc.T(i18n.EngineStopped)}
	}
	if len(s.Profiles) == 0 {
		return Chip{State: kit.ChipNoAccount, Text: uistr.T(loc, uistr.ChipNoAccount)}
	}
	statuses := present.AccountStatuses(loc, s)
	var failed, pending, ok, enabled int
	var firstFailed = -1
	for i, p := range s.Profiles {
		switch healthOf(s, p) {
		case healthFailed:
			failed++
			enabled++
			if firstFailed < 0 {
				firstFailed = i
			}
		case healthPending:
			pending++
			enabled++
		case healthOK:
			ok++
			enabled++
		}
	}
	if enabled == 0 {
		return Chip{State: kit.ChipWarning, Text: loc.T(i18n.NotRegistered)}
	}
	if s.Network == platform.NetworkOffline {
		return Chip{State: kit.ChipOffline, Text: loc.T(i18n.NoNetwork), Detail: loc.T(i18n.NoNetworkConnection)}
	}
	if failed > 0 {
		st := statuses[firstFailed]
		return Chip{State: kit.ChipError, Text: st.Pill.Text,
			Detail: uistr.T(loc, uistr.ChipDetailAccount, i18n.A("account", st.Title), i18n.A("status", st.Pill.Text))}
	}
	if pending > 0 {
		return Chip{State: kit.ChipConnecting, Text: loc.T(i18n.Registering)}
	}
	// Everything registered locally: verify upstream gateway provider registration too.
	rt := f.Realtime
	if rt.Enrolled {
		if !rt.Connected {
			return Chip{State: kit.ChipWarning, Text: loc.T(i18n.RealtimeReconnecting), Detail: loc.T(i18n.RealtimeDisconnected)}
		}
		var providerWarn, providerPending, providerDisabled int
		firstWarn, firstPending, firstDisabled := -1, -1, -1
		for i, p := range s.Profiles {
			if !p.Settings.Enabled {
				continue
			}
			switch providerHealthOf(f, p.ID()) {
			case realtime.ProviderHealthFailed:
				text := uistr.T(loc, uistr.ProviderFailed)
				return Chip{State: kit.ChipError, Text: text,
					Detail: uistr.T(loc, uistr.ChipDetailAccount, i18n.A("account", statuses[i].Title), i18n.A("status", text))}
			case realtime.ProviderHealthStale:
				providerWarn++
				if firstWarn < 0 {
					firstWarn = i
				}
			case realtime.ProviderHealthConnecting:
				providerPending++
				if firstPending < 0 {
					firstPending = i
				}
			case realtime.ProviderHealthDisabled:
				providerDisabled++
				if firstDisabled < 0 {
					firstDisabled = i
				}
			}
		}
		if providerWarn > 0 {
			text := uistr.T(loc, uistr.ProviderStale)
			return Chip{State: kit.ChipWarning, Text: text,
				Detail: uistr.T(loc, uistr.ChipDetailAccount, i18n.A("account", statuses[firstWarn].Title), i18n.A("status", text))}
		}
		if providerPending > 0 {
			text := uistr.T(loc, uistr.ProviderConnecting)
			return Chip{State: kit.ChipConnecting, Text: text,
				Detail: uistr.T(loc, uistr.ChipDetailAccount, i18n.A("account", statuses[firstPending].Title), i18n.A("status", text))}
		}
		if providerDisabled > 0 {
			text := uistr.T(loc, uistr.ProviderDisabled)
			return Chip{State: kit.ChipWarning, Text: text,
				Detail: uistr.T(loc, uistr.ChipDetailAccount, i18n.A("account", statuses[firstDisabled].Title), i18n.A("status", text))}
		}
		for _, p := range s.Profiles {
			if p.Settings.Enabled && rt.OtherMaster(p.ID()) {
				name := masterName(rt, p.ID())
				return Chip{State: kit.ChipOtherDevice, Text: uistr.T(loc, uistr.ChipRingsOn, i18n.A("name", name)),
					Detail: loc.Tr(i18n.CallsRingOn, i18n.A("name", name))}
			}
		}
		return Chip{State: kit.ChipOK, Text: uistr.T(loc, uistr.ChipRingsHere), Detail: loc.T(i18n.CallsRingHere)}
	}
	return Chip{State: kit.ChipOK, Text: uistr.T(loc, uistr.ChipReady)}
}

// masterName is the name of the device that receives the calls of the local account, "" when unknown.
func masterName(rt realtime.View, local domain.UUID) string {
	id := local.String()
	for _, l := range rt.Links {
		if l.ClientAccountID != id {
			continue
		}
		o, ok := rt.Observation.Get()
		if !ok {
			return ""
		}
		for _, a := range o.Accounts {
			if a.AccountID != l.ID {
				continue
			}
			if m, ok := a.Master.Get(); ok {
				return present.SanitizeDeviceName(m.Name)
			}
		}
	}
	return ""
}

// Ring is the call-receiving device of one account: what the popover says and offers.
type Ring struct {
	// Text is "Calls ring here", "Calls ring on Laptop", "Reconnecting…".
	Text string
	// Pending: a device change is under way ("Switching devices…" follows the text).
	Pending bool
	// Error is the text of a failed device change, "" when none.
	Error string
	// CanReceiveHere is true when another device receives the calls and this one could.
	CanReceiveHere bool
	// CanAutomatic is true when the choice can be put back to automatic.
	CanAutomatic bool
}

// Account is one account of the status popover.
type Account struct {
	Profile     domain.UUID
	Title       string
	Pill        present.StatePresentation
	PillVariant kit.BadgeVariant
	PillIcon    *ui.SVG
	Notice      domain.Option[present.RegistrationNotice]
	// Dialable: registered and known to the engine.
	Dialable bool
	Ring     *Ring
}

// Accounts are the accounts of the status popover, in list order, each with its notice and, when the realtime link is in use
// for it, the call-receiving device.
func Accounts(loc i18n.Localizer, f Facts) []Account {
	s := f.State
	dialable := map[domain.UUID]bool{}
	for _, p := range s.DialableProfiles() {
		dialable[p.ID()] = true
	}
	var out []Account
	for i, st := range present.AccountStatuses(loc, s) {
		a := Account{Profile: st.Profile, Title: st.Title, Pill: st.Pill, Notice: st.Notice, Dialable: dialable[st.Profile]}
		h := healthOf(s, s.Profiles[i])
		a.PillVariant, a.PillIcon = pillOf(h)
		if h == healthOK {
			switch providerHealthOf(f, st.Profile) {
			case realtime.ProviderHealthFailed:
				a.Pill.Text = uistr.T(loc, uistr.ProviderFailed)
				a.PillVariant, a.PillIcon = kit.BadgeDestructive, kit.IconCircleAlert
			case realtime.ProviderHealthStale:
				a.Pill.Text = uistr.T(loc, uistr.ProviderStale)
				a.PillVariant, a.PillIcon = kit.BadgeOutline, kit.IconTriangleAlert
			case realtime.ProviderHealthConnecting:
				a.Pill.Text = uistr.T(loc, uistr.ProviderConnecting)
				a.PillVariant, a.PillIcon = kit.BadgeOutline, kit.IconLoaderCircle
			case realtime.ProviderHealthDisabled:
				a.Pill.Text = uistr.T(loc, uistr.ProviderDisabled)
				a.PillVariant, a.PillIcon = kit.BadgeSecondary, kit.IconTriangleAlert
			}
		}
		a.Ring = ringOf(loc, f, st.Profile, a.Dialable)
		out = append(out, a)
	}
	return out
}

func pillOf(h health) (kit.BadgeVariant, *ui.SVG) {
	switch h {
	case healthOK:
		return kit.BadgeStatusActive, kit.IconCircleCheck
	case healthFailed:
		return kit.BadgeDestructive, kit.IconCircleAlert
	case healthPending:
		return kit.BadgeOutline, kit.IconLoaderCircle
	}
	return kit.BadgeSecondary, nil
}

func ringOf(loc i18n.Localizer, f Facts, local domain.UUID, dialable bool) *Ring {
	rt := f.Realtime
	if !rt.Enrolled {
		return nil
	}
	id := local.String()
	linked := false
	for _, l := range rt.Links {
		if l.ClientAccountID == id {
			linked = true
		}
	}
	if !linked {
		return nil
	}
	r := &Ring{}
	switch {
	case !rt.Connected:
		r.Text = loc.T(i18n.RealtimeReconnecting)
	case rt.OtherMaster(local):
		name := masterName(rt, local)
		if name == "" {
			r.Text = loc.T(i18n.MasterNone)
		} else {
			r.Text = loc.Tr(i18n.CallsRingOn, i18n.A("name", name))
		}
	default:
		r.Text = loc.T(i18n.CallsRingHere)
	}
	if sel, ok := rt.Selection.Get(); ok && sel.LocalAccountID == id {
		r.Pending = sel.Pending
		if e, ok := sel.Error.Get(); ok && e != "" {
			r.Error = loc.T(i18n.DeviceSelectionFailed)
		}
	}
	if rt.Connected && !r.Pending {
		r.CanReceiveHere = dialable && rt.OtherMaster(local)
		r.CanAutomatic = true
	}
	return r
}

// BandKind names what a band (or one problem of the status panel) is about. The order of the values is the order Issues lists them in:
// the last error of an intent first (the user did something and it failed: it is always shown first, and it is dismissible), then the
// status problems, most urgent first (docs/ui-spec.md 5). TestIssuesAreListedInTheOrderOfBandKind keeps the two in step.
type BandKind int

// BandKind values, in the order of Issues.
const (
	BandLastError BandKind = iota
	BandEngine
	BandRegistration
	BandOffline
	BandStorage
	BandTLS
)

// Band is one band shown under the title bar, and one problem of the status panel.
type Band struct {
	Kind     BandKind
	Severity kit.BandSeverity
	Icon     *ui.SVG
	Message  string
	// Detail is the line under the message.
	Detail string
	// More is how many other problems wait behind the bands that are shown (set on the last band of Bands).
	More int
	// Dismissible: the band can be closed (the last error).
	Dismissible bool
	// Account is the profile a registration band is about (the popover's Edit and Try again act on it).
	Account domain.Option[domain.UUID]
}

// Issues is EVERY current problem, in the order they are shown: the last error of an intent first (the user did something and it
// failed: it is the one thing they can act on, and it is dismissible), then the engine, each failed account (one issue each, not
// only the first), the network, storage, TLS. lastError is the error the UI keeps until the user dismisses it (the store's own
// LastError wins when it has one). The band's "n more" and the status panel both read this one list, so they cannot disagree.
func Issues(loc i18n.Localizer, f Facts, lastError domain.Option[domain.PresentableError]) []Band {
	var all []Band
	s := f.State
	if e, ok := s.LastError.Get(); ok {
		lastError = domain.Some(e)
	}
	if e, ok := lastError.Get(); ok {
		title := e.Title
		if title == "" {
			title = uistr.T(loc, uistr.ErrorTitleFallback)
		}
		all = append(all, Band{Kind: BandLastError, Severity: kit.BandDanger, Icon: kit.IconCircleAlert, Message: present.Sanitize(title, 120),
			Detail: present.Sanitize(e.Detail, 300), Dismissible: true})
	}
	if s.Engine.Kind == state.EngineFailed {
		p := present.EngineStatusPresentation(loc, s.Engine)
		all = append(all, Band{Kind: BandEngine, Severity: kit.BandDanger, Icon: kit.IconCircleAlert, Message: p.Text, Detail: p.Detail.UnwrapOr("")})
	}
	for i, st := range present.AccountStatuses(loc, s) {
		h := healthOf(s, s.Profiles[i])
		if h == healthFailed {
			text := st.Pill.Text
			if n, ok := st.Notice.Get(); ok && n.Text != "" {
				text = n.Text
			}
			all = append(all, Band{Kind: BandRegistration, Severity: kit.BandDanger, Icon: kit.IconCircleAlert,
				Message: uistr.T(loc, uistr.BandRegistrationFailed, i18n.A("account", st.Title), i18n.A("text", text)),
				Detail:  st.Pill.Detail.UnwrapOr(""), Account: domain.Some(st.Profile)})
			continue
		}
		if h == healthOK {
			switch providerHealthOf(f, st.Profile) {
			case realtime.ProviderHealthFailed:
				all = append(all, Band{Kind: BandRegistration, Severity: kit.BandDanger, Icon: kit.IconCircleAlert,
					Message: uistr.T(loc, uistr.BandProviderFailed, i18n.A("account", st.Title)),
					Account: domain.Some(st.Profile)})
			case realtime.ProviderHealthStale:
				all = append(all, Band{Kind: BandRegistration, Severity: kit.BandWarning, Icon: kit.IconTriangleAlert,
					Message: uistr.T(loc, uistr.BandProviderStale, i18n.A("account", st.Title)),
					Account: domain.Some(st.Profile)})
			}
		}
	}
	if s.Network == platform.NetworkOffline && hasEnabled(s) {
		all = append(all, Band{Kind: BandOffline, Severity: kit.BandWarning, Icon: kit.IconWifiOff, Message: present.OfflineNoticeText(loc)})
	}
	if iss := f.Meta.StorageIssues; len(iss) > 0 {
		for _, is := range iss {
			all = append(all, Band{Kind: BandStorage, Severity: kit.BandWarning, Icon: kit.IconTriangleAlert,
				Message: uistr.T(loc, uistr.BandStorageIssue, i18n.A("title", present.Sanitize(is.Title, 120))), Detail: present.Sanitize(is.Detail, 300)})
		}
	} else if f.Meta.Persistence.IsUnavailable() {
		all = append(all, Band{Kind: BandStorage, Severity: kit.BandWarning, Icon: kit.IconTriangleAlert, Message: loc.T(i18n.DatabaseNotOpened),
			Detail: strings.TrimSpace(loc.Tr(i18n.DatabaseNotOpenedDetail, i18n.A("reason", present.Sanitize(f.Meta.Persistence.Reason(), 200))))})
	}
	if f.Meta.TLS.IsUnavailable() {
		all = append(all, Band{Kind: BandTLS, Severity: kit.BandWarning, Icon: kit.IconTriangleAlert, Message: loc.Tr(i18n.TlsUnavailable, i18n.A("why", present.Sanitize(f.Meta.TLS.Reason(), 200)))})
	}
	return all
}

// Bands are the bands to show: at most two. The last error leads (it is what the user can act on) and the most urgent status
// problem follows; with no error the most urgent problem is alone. The last band carries More: how many problems are not shown,
// each failed account counting for one; the status panel lists them all.
func Bands(loc i18n.Localizer, f Facts, lastError domain.Option[domain.PresentableError]) []Band {
	all := Issues(loc, f, lastError)
	if len(all) == 0 {
		return nil
	}
	shown := all[:1]
	if all[0].Kind == BandLastError && len(all) > 1 {
		shown = all[:2]
	}
	out := append([]Band(nil), shown...)
	out[len(out)-1].More = len(all) - len(shown)
	return out
}

// BandOf is the first band of Bands (the one that matters most), ok false when everything is quiet.
func BandOf(loc i18n.Localizer, f Facts, lastError domain.Option[domain.PresentableError]) (Band, bool) {
	all := Issues(loc, f, lastError)
	if len(all) == 0 {
		return Band{}, false
	}
	b := all[0]
	b.More = len(all) - 1
	return b, true
}

func hasEnabled(s *state.AppState) bool {
	for _, p := range s.Profiles {
		if p.Settings.Enabled {
			return true
		}
	}
	return false
}

// NavItems are the three items of the bottom bar and the rail: Phone (the dialler, and the calls while there is one: live-call
// count, or the ringing badge), History (missed calls, cleared when it is opened), Contacts.
func NavItems(loc i18n.Localizer, s *state.AppState) []kit.NavItem {
	live := len(s.LiveCalls())
	ringing := false
	for _, c := range s.LiveCalls() {
		if c.State == domain.CallIncoming {
			ringing = true
		}
	}
	// the count of live calls is green (in progress) and says so in the accessible name; the missed count is red (needs a look)
	// one stable label; with no call the accessible name is the label, with one it says the calls and their state
	phone := kit.NavItem{Icon: kit.IconPhone, Label: uistr.T(loc, uistr.NavPhone), Badge: live, BadgeTone: kit.NavBadgeLive, Ringing: ringing}
	switch {
	case ringing:
		phone.AccessLabel = uistr.T(loc, uistr.NavCallsIncoming, i18n.A("title", present.CallsTabTitle(loc, s)))
	case live > 0:
		phone.AccessLabel = uistr.T(loc, uistr.NavCallsLive, i18n.A("title", present.CallsTabTitle(loc, s)))
	}
	history := kit.NavItem{Icon: kit.IconHistory, Label: loc.T(i18n.TabHistory), Badge: len(s.MissedCalls), BadgeTone: kit.NavBadgeAlert}
	if n := len(s.MissedCalls); n > 0 {
		history.AccessLabel = uistr.Tn(loc, uistr.NavHistoryMissed, n, i18n.A("title", loc.T(i18n.TabHistory)))
	}
	return []kit.NavItem{
		phone,
		history,
		{Icon: kit.IconUsers, Label: loc.T(i18n.TabContacts)},
	}
}
