package engine

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"sync"

	"dringgphone/desktop/internal/core/domain"
)

// RouteValidator decides whether a hosted route's proof still holds for an account configuration and password: when it
// returns false the account is registered directly with its original configuration. It may be called from any
// goroutine.
type RouteValidator func(config domain.AccountConfiguration, password domain.Option[domain.Secret], proof string) bool

// GatewayRoute is a hosted SIP route of one saved account. It holds a password: formatting it (%v, %+v, %#v, %s),
// JSON and slog output show a redacted placeholder only. Comparable value type.
type GatewayRoute struct {
	Username string
	Domain   string
	// Password is a domain.Secret: it never shows in fmt, encoding/json or log/slog output. Build with
	// domain.NewSecret.
	Password domain.Secret
	// Proof is an optional token handed to the RouteValidator.
	Proof domain.Option[string]
}

// Format redacts: a route never prints its password (nor its other fields).
func (GatewayRoute) Format(f fmt.State, verb rune) {
	_, _ = io.WriteString(f, "GatewayRoute{<redacted>}")
}

// MarshalJSON redacts the whole route.
func (GatewayRoute) MarshalJSON() ([]byte, error) { return json.Marshal(domain.RedactedText) }

// MarshalText redacts the whole route.
func (GatewayRoute) MarshalText() ([]byte, error) { return []byte(domain.RedactedText), nil }

// LogValue redacts the whole route (log/slog).
func (GatewayRoute) LogValue() slog.Value { return slog.StringValue(domain.RedactedText) }

// GatewayEngine is the native-only hosted SIP routing wrapper: saved provider settings and credentials remain
// unchanged; accounts with a hosted route are registered through the gateway instead. Everything else is forwarded to
// the inner engine. Safe for concurrent use: the route map, the hosted set and the validator are each guarded by their
// own mutex (as in Rust). Callers that touch Routes must hold RoutesMu.
type GatewayEngine struct {
	inner EngineClient
	// RoutesMu guards Routes. A reserved route with no readable secret (an Option holding None) must never fall back to
	// the provider.
	RoutesMu sync.Mutex
	// Routes maps a saved account uuid to its route: absent key = no hosted route; None = reserved but no readable
	// secret; Some = routed.
	Routes    map[domain.UUID]domain.Option[GatewayRoute]
	hostedMu  sync.Mutex
	hosted    map[domain.AccountID]struct{}
	validator sync.Mutex
	validate  RouteValidator
}

// NewGatewayEngine wraps inner with the given routes.
func NewGatewayEngine(inner EngineClient, routes map[domain.UUID]domain.Option[GatewayRoute]) *GatewayEngine {
	return &GatewayEngine{inner: inner, Routes: routes, hosted: map[domain.AccountID]struct{}{}}
}

// Format redacts: the engine holds route passwords.
func (g *GatewayEngine) Format(f fmt.State, verb rune) {
	_, _ = io.WriteString(f, "GatewayEngine{<redacted>}")
}

// MarshalJSON redacts: the engine holds route passwords.
func (g *GatewayEngine) MarshalJSON() ([]byte, error) { return json.Marshal(domain.RedactedText) }

// MarshalText redacts.
func (g *GatewayEngine) MarshalText() ([]byte, error) { return []byte(domain.RedactedText), nil }

// LogValue redacts (log/slog).
func (g *GatewayEngine) LogValue() slog.Value { return slog.StringValue(domain.RedactedText) }

// SetRouteValidator installs the validator consulted for routes that carry a proof.
func (g *GatewayEngine) SetRouteValidator(v RouteValidator) {
	g.validator.Lock()
	g.validate = v
	g.validator.Unlock()
}

func (g *GatewayEngine) proofRejected(c domain.AccountConfiguration, p domain.Option[domain.Secret], proof string) bool {
	g.validator.Lock()
	defer g.validator.Unlock()
	return g.validate != nil && !g.validate(c, p, proof)
}

func (g *GatewayEngine) isHosted(id domain.AccountID) bool {
	g.hostedMu.Lock()
	defer g.hostedMu.Unlock()
	_, ok := g.hosted[id]
	return ok
}

func (g *GatewayEngine) setHosted(id domain.AccountID, on bool) {
	g.hostedMu.Lock()
	defer g.hostedMu.Unlock()
	if on {
		g.hosted[id] = struct{}{}
	} else {
		delete(g.hosted, id)
	}
}

// SetAvailability forwards to the inner engine.
func (g *GatewayEngine) SetAvailability(a domain.Availability) error {
	return g.inner.SetAvailability(a)
}

// AddAccount registers the account directly, or through its hosted route (see the rewrite below), or refuses it when
// the route is reserved without a readable secret.
func (g *GatewayEngine) AddAccount(c domain.AccountConfiguration, p domain.Option[domain.Secret]) (domain.AccountID, error) {
	g.RoutesMu.Lock()
	defer g.RoutesMu.Unlock()
	var route domain.Option[GatewayRoute]
	var present bool
	if id, ok := c.UUID.Get(); ok {
		route, present = g.Routes[id]
	}
	if !present {
		return g.inner.AddAccount(c, p)
	}
	r, ok := route.Get()
	if !ok {
		return 0, domain.NewEngineError(domain.ErrInvalidState, "Hosted credentials unavailable; direct registration is blocked")
	}
	if proof, hasProof := r.Proof.Get(); hasProof {
		// As in Rust, the validator runs while the validator lock is held: it must not call SetRouteValidator.
		if g.proofRejected(c, p, proof) {
			return g.inner.AddAccount(c, p)
		}
	}
	routed := c
	routed.Username = r.Username
	routed.Domain = r.Domain
	routed.AuthUsername = domain.Some(r.Username)
	routed.OutboundProxy = domain.Some(r.Domain)
	routed.Transport = domain.TransportTLS
	routed.Srtp = domain.SrtpMandatory
	routed.SrtpAllowInsecureSignaling = false
	id, err := g.inner.AddAccount(routed, domain.Some(r.Password))
	if err != nil {
		return 0, err
	}
	g.setHosted(id, true)
	return id, nil
}

// RemoveAccount forwards, then clears the hosted mark.
func (g *GatewayEngine) RemoveAccount(id domain.AccountID) error {
	if err := g.inner.RemoveAccount(id); err != nil {
		return err
	}
	g.setHosted(id, false)
	return nil
}

// SetRegistered forwards to the inner engine.
func (g *GatewayEngine) SetRegistered(id domain.AccountID, r bool) error {
	return g.inner.SetRegistered(id, r)
}

// RemoveAccountIfIdle forwards, then clears the hosted mark.
func (g *GatewayEngine) RemoveAccountIfIdle(id domain.AccountID) error {
	if err := g.inner.RemoveAccountIfIdle(id); err != nil {
		return err
	}
	g.setHosted(id, false)
	return nil
}

// MakeCall forwards to the inner engine.
func (g *GatewayEngine) MakeCall(a domain.AccountID, d string) (domain.CallID, error) {
	return g.inner.MakeCall(a, d)
}

// SubscribePresence is refused for hosted accounts (InvalidState "Provider presence is unavailable through hosted
// calling"); otherwise forwarded.
func (g *GatewayEngine) SubscribePresence(a domain.AccountID, d string) (domain.PresenceID, error) {
	if g.isHosted(a) {
		return 0, domain.NewEngineError(domain.ErrInvalidState, "Provider presence is unavailable through hosted calling")
	}
	return g.inner.SubscribePresence(a, d)
}

// UnsubscribePresence forwards to the inner engine.
func (g *GatewayEngine) UnsubscribePresence(id domain.PresenceID) error {
	return g.inner.UnsubscribePresence(id)
}

// Answer forwards to the inner engine.
func (g *GatewayEngine) Answer(c domain.CallID) error { return g.inner.Answer(c) }

// HangUp forwards to the inner engine.
func (g *GatewayEngine) HangUp(c domain.CallID) error { return g.inner.HangUp(c) }

// DeclineIncoming forwards to the inner engine.
func (g *GatewayEngine) DeclineIncoming(c domain.CallID) error { return g.inner.DeclineIncoming(c) }

// SetHold forwards to the inner engine.
func (g *GatewayEngine) SetHold(c domain.CallID, h bool) error { return g.inner.SetHold(c, h) }

// SetMute forwards to the inner engine.
func (g *GatewayEngine) SetMute(c domain.CallID, m bool) error { return g.inner.SetMute(c, m) }

// SendDtmf forwards to the inner engine.
func (g *GatewayEngine) SendDtmf(c domain.CallID, d string) error { return g.inner.SendDtmf(c, d) }

// Transfer forwards to the inner engine.
func (g *GatewayEngine) Transfer(c domain.CallID, d string) error { return g.inner.Transfer(c, d) }

// TransferAttended forwards to the inner engine.
func (g *GatewayEngine) TransferAttended(c, d domain.CallID) error {
	return g.inner.TransferAttended(c, d)
}

// HandleNetworkChange forwards to the inner engine.
func (g *GatewayEngine) HandleNetworkChange() error { return g.inner.HandleNetworkChange() }

// Statistics forwards to the inner engine.
func (g *GatewayEngine) Statistics(c domain.CallID) (domain.CallStatistics, error) {
	return g.inner.Statistics(c)
}

// AudioLevel forwards to the inner engine (ReadAudioLevel).
func (g *GatewayEngine) AudioLevel(c domain.CallID) (float32, float32, error) {
	return ReadAudioLevel(g.inner, c)
}

// StartRecording forwards to the inner engine.
func (g *GatewayEngine) StartRecording(c domain.CallID, wavPath string) error {
	return StartCallRecording(g.inner, c, wavPath)
}

// StopRecording forwards to the inner engine.
func (g *GatewayEngine) StopRecording(c domain.CallID) error {
	return StopCallRecording(g.inner, c)
}

// RecordingState forwards to the inner engine.
func (g *GatewayEngine) RecordingState(c domain.CallID) (domain.RecordingState, error) {
	return CallRecordingState(g.inner, c)
}

// SaveAccount forwards to the inner engine.
func (g *GatewayEngine) SaveAccount(a domain.SavedAccount) (domain.UUID, error) {
	return g.inner.SaveAccount(a)
}

// SavedAccounts forwards to the inner engine.
func (g *GatewayEngine) SavedAccounts() ([]domain.SavedAccount, error) {
	return g.inner.SavedAccounts()
}

// DeleteSavedAccount forwards to the inner engine.
func (g *GatewayEngine) DeleteSavedAccount(u domain.UUID) error { return g.inner.DeleteSavedAccount(u) }

// History forwards to the inner engine.
func (g *GatewayEngine) History(o, l int) ([]domain.HistoryEntry, error) {
	return g.inner.History(o, l)
}

// HistoryCount forwards to the inner engine.
func (g *GatewayEngine) HistoryCount() (int, error) { return g.inner.HistoryCount() }

// DeleteHistoryEntry forwards to the inner engine.
func (g *GatewayEngine) DeleteHistoryEntry(id int64) error { return g.inner.DeleteHistoryEntry(id) }

// ClearHistory forwards to the inner engine.
func (g *GatewayEngine) ClearHistory() error { return g.inner.ClearHistory() }

// PersistenceStatus forwards to the inner engine.
func (g *GatewayEngine) PersistenceStatus() domain.PersistenceStatus {
	return g.inner.PersistenceStatus()
}

// TLSStatus forwards to the inner engine.
func (g *GatewayEngine) TLSStatus() domain.TlsStatus { return g.inner.TLSStatus() }

// AudioDevices forwards to the inner engine.
func (g *GatewayEngine) AudioDevices() ([]domain.AudioDevice, error) { return g.inner.AudioDevices() }

// SelectedAudioDevices forwards to the inner engine.
func (g *GatewayEngine) SelectedAudioDevices() (domain.AudioDeviceSelection, domain.AudioDeviceSelection, error) {
	return g.inner.SelectedAudioDevices()
}

// SetAudioDevices forwards to the inner engine.
func (g *GatewayEngine) SetAudioDevices(c, p domain.AudioDeviceSelection) error {
	return g.inner.SetAudioDevices(c, p)
}

// RefreshAudioDevices forwards to the inner engine.
func (g *GatewayEngine) RefreshAudioDevices() error { return g.inner.RefreshAudioDevices() }

// Shutdown forwards to the inner engine.
func (g *GatewayEngine) Shutdown() { g.inner.Shutdown() }

var _ EngineClient = (*GatewayEngine)(nil)
