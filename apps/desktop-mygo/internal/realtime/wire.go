package realtime

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode"

	"dringgphone/desktop/internal/core/domain"
)

// This file is the first part of lib.rs: the constants, the wire types with their validation, the View published to
// the UI and the lease arithmetic (lib.rs lines 28-182, 184-217, 302-352).

// Origin is the hosted service. It appears here only, as the Rust constant ORIGIN: it is also part of the signed
// enrolment text (see session.go), whatever base URL a test injects.
const Origin = "https://phone.dringg.com"

// Messages of lib.rs. They are shown to the user as they are (Rust hard-codes the English text).
const (
	// MsgFailure is FAILURE.
	MsgFailure = "Real time unavailable. Reconnecting automatically."
	// MsgStorage is STORAGE.
	MsgStorage = "Real time credentials could not be read or saved securely."
	// MsgAuthorization is the 401/403 message.
	MsgAuthorization = "Real time authorization unavailable. Reconnecting automatically."
	// MsgMasterNotReady is the 409 message of /v1/realtime/master.
	MsgMasterNotReady = "This device is not ready to receive calls. Check its account connection and try again."
	// MsgMasterFailed is any other failure of /v1/realtime/master.
	MsgMasterFailed = "Unable to change where calls ring. Reconnect and try again."
	// MsgReconnectFirst is select refused for want of a fresh connection.
	MsgReconnectFirst = "Reconnect real time before choosing where calls ring."
	// MsgSelectionInProgress is select refused while another one is pending.
	MsgSelectionInProgress = "A device selection is already in progress."
	// MsgBusy is select refused because the queue is full.
	MsgBusy = "Real time is busy. Try again."
	// MsgAddAccount is the pre-condition of an empty account list.
	MsgAddAccount = "Add a SIP account to connect automatically."
	// MsgAccountState is the pass rejected because the account state changed.
	MsgAccountState = "Account state changed"
	// MsgAccountStateRetry is the same, shown for a selection.
	MsgAccountStateRetry = "Account state changed. Try again."
	// MsgStopped is the pass rejected because real time stopped.
	MsgStopped = "Real time stopped"
	// MsgChooseFailed is a selection that failed because the sync of its pass failed.
	MsgChooseFailed = "Unable to choose this device. Reconnect and try again."
	// MsgAccountUnavailable is a selection whose account has no link.
	MsgAccountUnavailable = "Account unavailable"
	// MsgThreeAccounts is claims() with more than three profiles.
	MsgThreeAccounts = "Real time supports up to three saved SIP accounts."
	// MsgInvalidDomain is account_proof on an unusable domain.
	MsgInvalidDomain = "Invalid SIP account domain"
	// MsgInvalidRoute is a hosted route response that fails validation.
	MsgInvalidRoute = "Invalid hosted route response"
)

const (
	// syncWaitSeconds: peer revisions wake held polls immediately. A short hold also bounds our own newly-ready
	// registration and queued user actions without concurrent, out-of-order readiness writes.
	syncWaitSeconds uint64 = 1
	// authoritySeconds caps how long an observation is trusted whatever lease the wire says.
	authoritySeconds uint64 = 3
	// realtimeTimeout is the request timeout of /v1/realtime/sync and /v1/realtime/master.
	realtimeTimeout = 2200 * time.Millisecond
)

// Error is a message shown to the user. Rust passes plain Strings; the Go error is the same text, comparable, so
// errors.Is(err, ErrFailure) works.
type Error string

func (e Error) Error() string { return string(e) }

// The two errors the code compares against.
const (
	ErrFailure Error = MsgFailure
	ErrStorage Error = MsgStorage
)

func errText(err error) string { return err.Error() }

// Master is the device that receives the calls of an account.
type Master struct {
	InstallationID string
	Name           string
	Kind           string
}

// Account is an account of an observation (wire type; not the provider account of the route response).
type Account struct {
	AccountID string
	Label     string
	Master    domain.Option[Master]
	// DirectRegistrationEpoch is negotiated by the direct-recovery header.
	// Absence means an older backend; zero is a valid initial baseline.
	DirectRegistrationEpoch domain.Option[uint64]
	// ProviderStatus and ProviderObservedAt are negotiated by the provider-status header
	// for gateway-routed accounts. Absence means a direct account or an older backend.
	ProviderStatus     domain.Option[string]
	ProviderObservedAt domain.Option[uint64]
}

// Device is a device of an observation.
type Device struct {
	InstallationID string
	Name           string
	Kind           string
	Online         bool
}

// Observation is what /v1/realtime/sync and /v1/realtime/master return.
type Observation struct {
	Revision     uint64
	LeaseSeconds uint64
	Accounts     []Account
	Devices      []Device
	// HandoffRevision is the per-installation handoff revision a gateway with the handoff routes answers to the
	// X-Dringg-Realtime-Handoff header (it changes only when this installation's /v1/handoff/list would). Absent: no handoff.
	HandoffRevision domain.Option[uint64]
}

// Link ties a local account (client_account_id) to its hosted account (id).
type Link struct {
	ID              string
	ClientAccountID string
	Label           string
	Mode            string
}

// Equal compares field by field.
func (o Observation) Equal(p Observation) bool {
	return o.Revision == p.Revision && o.LeaseSeconds == p.LeaseSeconds && o.HandoffRevision == p.HandoffRevision &&
		slices.Equal(o.Accounts, p.Accounts) && slices.Equal(o.Devices, p.Devices)
}

func (o Observation) clone() Observation {
	o.Accounts = slices.Clone(o.Accounts)
	o.Devices = slices.Clone(o.Devices)
	return o
}

// ---- strict decoding of the wire types (#[serde(deny_unknown_fields)]) ----

func decodeObservationAccount(r json.RawMessage) (Account, error) {
	o, err := parseObject(r, true)
	if err != nil {
		return Account{}, err
	}
	a := Account{AccountID: o.str("account_id"), Label: o.str("label")}
	if _, present := o.fields["direct_registration_epoch"]; present {
		epoch := o.u64("direct_registration_epoch")
		if epoch > maxDirectRegistrationEpoch {
			o.fail()
		}
		a.DirectRegistrationEpoch = domain.Some(epoch)
	}
	if _, present := o.fields["provider_status"]; present {
		st := o.str("provider_status")
		if !validProviderStatus(st) {
			o.fail()
		}
		a.ProviderStatus = domain.Some(st)
	}
	if _, present := o.fields["observed_at"]; present {
		if raw, ok := o.raw("observed_at"); ok {
			ts, valid := decodeU64(raw)
			if !valid || ts > maxObservedTimestamp {
				o.fail()
			}
			a.ProviderObservedAt = domain.Some(ts)
		}
	}
	if sub, ok := o.optObject("master", true); ok {
		m := Master{InstallationID: sub.str("installation_id"), Name: sub.str("name"), Kind: sub.str("kind")}
		sub.denyUnknown()
		if sub.err() != nil {
			o.fail()
		}
		a.Master = domain.Some(m)
	}
	o.denyUnknown()
	return a, o.err()
}

func decodeDevice(r json.RawMessage) (Device, error) {
	o, err := parseObject(r, true)
	if err != nil {
		return Device{}, err
	}
	d := Device{InstallationID: o.str("installation_id"), Name: o.str("name"), Kind: o.str("kind"), Online: o.boolean("online")}
	o.denyUnknown()
	return d, o.err()
}

func decodeLink(r json.RawMessage) (Link, error) {
	o, err := parseObject(r, true)
	if err != nil {
		return Link{}, err
	}
	l := Link{ID: o.str("id"), ClientAccountID: o.str("client_account_id"), Label: o.str("label"), Mode: o.str("mode")}
	o.denyUnknown()
	return l, o.err()
}

// decodeObservation reads a response body the way post_bearer + from_value::<Observation> do (value mode).
func decodeObservation(body []byte) (Observation, error) {
	o, err := parseObject(body, true)
	if err != nil {
		return Observation{}, err
	}
	obs := Observation{Revision: o.u64("revision"), LeaseSeconds: o.u64("lease_seconds")}
	if _, present := o.fields["handoff_revision"]; present { // optional; any other unknown field still fails
		obs.HandoffRevision = domain.Some(o.u64("handoff_revision"))
	}
	for _, r := range o.array("accounts") {
		a, err := decodeObservationAccount(r)
		if err != nil {
			return Observation{}, err
		}
		obs.Accounts = append(obs.Accounts, a)
	}
	for _, r := range o.array("devices") {
		d, err := decodeDevice(r)
		if err != nil {
			return Observation{}, err
		}
		obs.Devices = append(obs.Devices, d)
	}
	o.denyUnknown()
	return obs, o.err()
}

// decodeLinkList reads {"accounts":[Link]} (struct List in run(); unknown fields tolerated).
func decodeLinkList(body []byte) ([]Link, error) {
	o, err := parseObject(body, true)
	if err != nil {
		return nil, err
	}
	var links []Link
	for _, r := range o.array("accounts") {
		l, err := decodeLink(r)
		if err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, o.err()
}

// ---- validation ----

// opaque is `prefix` followed by exactly 32 lower-case hex digits.
func opaque(value, prefix string) bool {
	s, ok := strings.CutPrefix(value, prefix)
	if !ok || len(s) != 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// validName is name(): 1 to 80 bytes, no control character (Unicode Cc).
func validName(value string) bool {
	return value != "" && len(value) <= 80 && !strings.ContainsFunc(value, unicode.IsControl)
}

// boundedLabel truncates to 80 bytes on a character boundary and drops control characters; empty gives "SIP account".
func boundedLabel(value string) string {
	end := min(len(value), 80)
	for end > 0 && end < len(value) && !runeStart(value[end]) {
		end--
	}
	text := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, value[:end])
	if text == "" {
		return "SIP account"
	}
	return text
}

func runeStart(b byte) bool { return b&0xC0 != 0x80 }

func validLinks(links []Link, claims []accountClaim) error {
	used := map[string]struct{}{}
	if len(links) != len(claims) {
		return ErrFailure
	}
	for _, l := range links {
		_, dup := used[l.ClientAccountID]
		used[l.ClientAccountID] = struct{}{}
		if !opaque(l.ID, "acc_") || !(l.Mode == "direct" || l.Mode == "gateway") || !validName(l.Label) || dup ||
			!slices.ContainsFunc(claims, func(c accountClaim) bool { return c.ClientAccountID == l.ClientAccountID }) {
			return ErrFailure
		}
	}
	return nil
}

func validDevice(id, label, kind string) bool {
	return opaque(id, "ins_") && validName(label) && (kind == "desktop" || kind == "mobile")
}

const (
	// maxObservedTimestamp matches the gateway/Android upper bound (2100-01-01T00:00:00Z).
	maxObservedTimestamp uint64 = 4102444800
	// ProviderStaleThreshold bounds how old a gateway upstream observation can be before it is unverified.
	ProviderStaleThreshold = 60 * time.Second
)

func validProviderStatus(st string) bool {
	switch st {
	case "pending", "registered", "failed", "disabled":
		return true
	}
	return false
}

func validateObservationShape(o Observation) error {
	if !(o.LeaseSeconds == 3 || o.LeaseSeconds == 15) || len(o.Accounts) > 3 || len(o.Devices) > 24 {
		return ErrFailure
	}
	for _, d := range o.Devices {
		if !validDevice(d.InstallationID, d.Name, d.Kind) {
			return ErrFailure
		}
	}
	for _, a := range o.Accounts {
		if !opaque(a.AccountID, "acc_") || len(a.Label) > 320 {
			return ErrFailure
		}
		if st, ok := a.ProviderStatus.Get(); ok && !validProviderStatus(st) {
			return ErrFailure
		}
		if ts, ok := a.ProviderObservedAt.Get(); ok && ts > maxObservedTimestamp {
			return ErrFailure
		}
		if m, ok := a.Master.Get(); ok && !validDevice(m.InstallationID, m.Name, m.Kind) {
			return ErrFailure
		}
	}
	return nil
}

func validateObservation(o Observation, links []Link) error {
	if err := validateObservationShape(o); err != nil {
		return err
	}
	for _, a := range o.Accounts {
		if !slices.ContainsFunc(links, func(l Link) bool { return l.ID == a.AccountID }) {
			return ErrFailure
		}
	}
	return nil
}

// ---- selection ----

// SelectionMode is where the calls of an account ring. The wire text is snake_case.
type SelectionMode int

// SelectionMode values (Rust order).
const (
	ThisDevice SelectionMode = iota
	Automatic
)

// String is the wire text: "this_device" or "automatic".
func (m SelectionMode) String() string {
	if m == ThisDevice {
		return "this_device"
	}
	return "automatic"
}

// Selection is the status of the user's last "ring here / automatic" request. Mode never reaches the UI JSON.
type Selection struct {
	LocalAccountID string
	Pending        bool
	Error          domain.Option[string]
	Mode           SelectionMode
}

// ---- view ----

// View is the only snapshot of the realtime state handed to the UI. It never holds a bearer, a proof, a password or a
// key. Treat it as a value: copy it with Clone before changing it.
type View struct {
	Enrolled       bool
	Connected      bool
	InstallationID domain.Option[string]
	Observation    domain.Option[Observation]
	Error          domain.Option[string]
	Links          []Link
	Selection      domain.Option[Selection]
	// ValidForMs is the remaining validity of the observation; it is not part of Equal.
	ValidForMs uint64
}

// Clone copies the slices (Rust Clone).
func (v View) Clone() View {
	v.Links = slices.Clone(v.Links)
	if o, ok := v.Observation.Get(); ok {
		v.Observation = domain.Some(o.clone())
	}
	return v
}

// Equal is Rust's PartialEq: every field except ValidForMs.
func (v View) Equal(o View) bool {
	if v.Enrolled != o.Enrolled || v.Connected != o.Connected || v.InstallationID != o.InstallationID ||
		v.Error != o.Error || !slices.Equal(v.Links, o.Links) || v.Selection != o.Selection {
		return false
	}
	a, aok := v.Observation.Get()
	b, bok := o.Observation.Get()
	return aok == bok && (!aok || a.Equal(b))
}

// MarshalJSON writes the UI snapshot: camelCase keys (enrolled, connected, installationId, observation, error, links,
// selection, validForMs); the observation keeps its snake_case wire names; the selection mode is skipped.
func (v View) MarshalJSON() ([]byte, error) {
	w := newWriter()
	w.raw("enrolled", boolJSON(v.Enrolled)).raw("connected", boolJSON(v.Connected))
	w.optStr("installationId", v.InstallationID)
	if o, ok := v.Observation.Get(); ok {
		w.raw("observation", observationJSON(o))
	} else {
		w.null("observation")
	}
	w.optStr("error", v.Error)
	links := []byte{'['}
	for i, l := range v.Links {
		if i > 0 {
			links = append(links, ',')
		}
		links = append(links, newWriter().str("id", l.ID).str("client_account_id", l.ClientAccountID).str("label", l.Label).str("mode", l.Mode).bytes()...)
	}
	w.raw("links", append(links, ']'))
	if s, ok := v.Selection.Get(); ok {
		w.raw("selection", newWriter().str("localAccountId", s.LocalAccountID).raw("pending", boolJSON(s.Pending)).optStr("error", s.Error).bytes())
	} else {
		w.null("selection")
	}
	w.u64("validForMs", v.ValidForMs)
	return w.bytes(), nil
}

func boolJSON(b bool) []byte {
	if b {
		return []byte("true")
	}
	return []byte("false")
}

func masterJSON(m Master) []byte {
	return newWriter().str("installation_id", m.InstallationID).str("name", m.Name).str("kind", m.Kind).bytes()
}

func observationJSON(o Observation) []byte {
	accounts := []byte{'['}
	for i, a := range o.Accounts {
		if i > 0 {
			accounts = append(accounts, ',')
		}
		w := newWriter().str("account_id", a.AccountID).str("label", a.Label)
		if epoch, ok := a.DirectRegistrationEpoch.Get(); ok {
			w.u64("direct_registration_epoch", epoch)
		}
		if st, ok := a.ProviderStatus.Get(); ok {
			w.str("provider_status", st)
			if ts, hasTS := a.ProviderObservedAt.Get(); hasTS {
				w.u64("observed_at", ts)
			} else {
				w.null("observed_at")
			}
		}
		if m, ok := a.Master.Get(); ok {
			w.raw("master", masterJSON(m))
		} else {
			w.null("master")
		}
		accounts = append(accounts, w.bytes()...)
	}
	accounts = append(accounts, ']')
	devices := []byte{'['}
	for i, d := range o.Devices {
		if i > 0 {
			devices = append(devices, ',')
		}
		devices = append(devices, newWriter().str("installation_id", d.InstallationID).str("name", d.Name).str("kind", d.Kind).raw("online", boolJSON(d.Online)).bytes()...)
	}
	devices = append(devices, ']')
	w := newWriter().u64("revision", o.Revision).u64("lease_seconds", o.LeaseSeconds).raw("accounts", accounts).raw("devices", devices)
	if rev, ok := o.HandoffRevision.Get(); ok {
		w.u64("handoff_revision", rev)
	}
	return w.bytes()
}

// freshView applies the validity window: the observation is trusted for min(lease, 3 s) counted from started (the
// request start, not the response time). Past it, or when not connected, the view is disconnected and loses its
// observation.
func freshView(v View, started time.Time, now time.Time) View {
	limit := uint64(0)
	if o, ok := v.Observation.Get(); ok {
		limit = min(o.LeaseSeconds, authoritySeconds)
	}
	remaining := max(time.Duration(limit)*time.Second-now.Sub(started), 0)
	if v.Connected {
		v.ValidForMs = uint64(remaining.Milliseconds())
	} else {
		v.ValidForMs = 0
	}
	if v.ValidForMs == 0 {
		v.Connected = false
		v.Observation = domain.None[Observation]()
	}
	return v
}

// OtherMaster reports whether the master of the hosted account linked to localID is another device. False when not
// connected or when anything is unknown.
func (v View) OtherMaster(localID domain.UUID) bool {
	if !v.Connected {
		return false
	}
	id := localID.String()
	i := slices.IndexFunc(v.Links, func(l Link) bool { return l.ClientAccountID == id })
	if i < 0 {
		return false
	}
	o, ok := v.Observation.Get()
	if !ok {
		return false
	}
	j := slices.IndexFunc(o.Accounts, func(a Account) bool { return a.AccountID == v.Links[i].ID })
	if j < 0 {
		return false
	}
	m, ok := o.Accounts[j].Master.Get()
	if !ok {
		return false
	}
	own, hasOwn := v.InstallationID.Get()
	return !hasOwn || m.InstallationID != own
}

// ProviderHealth summarizes the gateway's observed upstream SIP provider registration for a local account.
type ProviderHealth int

const (
	// ProviderHealthNotApplicable means direct SIP, disconnected realtime, or an older gateway.
	ProviderHealthNotApplicable ProviderHealth = iota
	ProviderHealthRegistered
	ProviderHealthConnecting
	ProviderHealthFailed
	ProviderHealthDisabled
	ProviderHealthStale
)

// ProviderHealthAt reports the gateway's upstream provider registration health for localID at now.
func (v View) ProviderHealthAt(localID domain.UUID, now time.Time) ProviderHealth {
	if !v.Connected {
		return ProviderHealthNotApplicable
	}
	id := localID.String()
	i := slices.IndexFunc(v.Links, func(l Link) bool { return l.ClientAccountID == id })
	if i < 0 || v.Links[i].Mode != "gateway" {
		return ProviderHealthNotApplicable
	}
	o, ok := v.Observation.Get()
	if !ok {
		return ProviderHealthNotApplicable
	}
	j := slices.IndexFunc(o.Accounts, func(a Account) bool { return a.AccountID == v.Links[i].ID })
	if j < 0 {
		return ProviderHealthNotApplicable
	}
	st, ok := o.Accounts[j].ProviderStatus.Get()
	if !ok {
		return ProviderHealthNotApplicable
	}
	switch st {
	case "failed":
		return ProviderHealthFailed
	case "disabled":
		return ProviderHealthDisabled
	case "pending":
		return ProviderHealthConnecting
	case "registered":
		ts, hasTS := o.Accounts[j].ProviderObservedAt.Get()
		if !hasTS {
			return ProviderHealthStale
		}
		if now.Sub(time.Unix(int64(ts), 0)) > ProviderStaleThreshold {
			return ProviderHealthStale
		}
		return ProviderHealthRegistered
	default:
		return ProviderHealthNotApplicable
	}
}
