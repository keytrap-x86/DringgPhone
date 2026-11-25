package domain

import "dringgphone/desktop/internal/core/i18n"

// StoredTransport is the transport choice the app offers (the core may report others; see StoredAccountFromSaved).
type StoredTransport int

// StoredTransport values.
const (
	StoredUDP StoredTransport = iota
	StoredTCP
	StoredTLS
)

// AllStoredTransports lists the choices in display order (Rust `StoredTransport::ALL`).
func AllStoredTransports() []StoredTransport {
	return []StoredTransport{StoredUDP, StoredTCP, StoredTLS}
}

// Transport is the core transport of this choice.
func (t StoredTransport) Transport() Transport {
	switch t {
	case StoredTCP:
		return TransportTCP
	case StoredTLS:
		return TransportTLS
	}
	return TransportUDP
}

// Label is "UDP", "TCP" or "TLS".
func (t StoredTransport) Label() string {
	switch t {
	case StoredTCP:
		return "TCP"
	case StoredTLS:
		return "TLS"
	}
	return "UDP"
}

// StoredSrtp is how the media of an account is protected.
type StoredSrtp int

// StoredSrtp values.
const (
	StoredSrtpDisabled StoredSrtp = iota
	StoredSrtpOptional
	StoredSrtpMandatory
)

// AllStoredSrtp lists the choices in display order (Rust `StoredSrtp::ALL`).
func AllStoredSrtp() []StoredSrtp {
	return []StoredSrtp{StoredSrtpDisabled, StoredSrtpOptional, StoredSrtpMandatory}
}

// Mode is the core SRTP mode of this choice.
func (s StoredSrtp) Mode() SrtpMode {
	switch s {
	case StoredSrtpOptional:
		return SrtpOptional
	case StoredSrtpMandatory:
		return SrtpMandatory
	}
	return SrtpDisabled
}

// IDStr is the stable, untranslated id (element ids, tests): "off", "optional", "mandatory".
func (s StoredSrtp) IDStr() string {
	switch s {
	case StoredSrtpOptional:
		return "optional"
	case StoredSrtpMandatory:
		return "mandatory"
	}
	return "off"
}

// Label is the label translated by loc (Rust uses the process language; see the i18n package documentation).
func (s StoredSrtp) Label(loc i18n.Localizer) string {
	switch s {
	case StoredSrtpOptional:
		return loc.T(i18n.SrtpOptional)
	case StoredSrtpMandatory:
		return loc.T(i18n.SrtpMandatory)
	}
	return loc.T(i18n.SrtpOff)
}

// StoredAccount holds the non-secret settings of one account. There is deliberately NO password field anywhere.
type StoredAccount struct {
	// ID is the stable identity; also the secret-store key.
	ID            UUID
	DisplayName   Option[string]
	Username      string
	Domain        string
	AuthUsername  Option[string]
	OutboundProxy Option[string]
	Transport     StoredTransport
	Srtp          StoredSrtp
	// RegistrationExpirySeconds: 0 = core default.
	RegistrationExpirySeconds  uint32
	SrtpAllowInsecureSignaling bool
	// Enabled = registered with the server; disabled = kept but unregistered.
	Enabled bool
	// HasPassword: a password was saved to the secret store. Not stored by the core (no such field): at launch it is
	// derived from the secret store (an item exists for ID).
	HasPassword bool
	// SortOrder is the list order in the core database (ascending). Assigned by the store; the form never touches it.
	SortOrder int32
}

// NewStoredAccount is the default stored account (enabled, UDP, SRTP off, no password).
func NewStoredAccount(id UUID, username, domain string) StoredAccount {
	return StoredAccount{ID: id, Username: username, Domain: domain, Enabled: true}
}

// Title is the display name when set (and not empty), else "user@domain".
func (a StoredAccount) Title() string {
	if n, ok := a.DisplayName.Get(); ok && n != "" {
		return n
	}
	return a.Username + "@" + a.Domain
}

// Configuration is the engine configuration (without password: that is passed to AddAccount separately).
func (a StoredAccount) Configuration() AccountConfiguration {
	return AccountConfiguration{
		DisplayName:                a.DisplayName,
		Username:                   a.Username,
		Domain:                     a.Domain,
		AuthUsername:               a.AuthUsername,
		OutboundProxy:              a.OutboundProxy,
		Transport:                  a.Transport.Transport(),
		Srtp:                       a.Srtp.Mode(),
		RegistrationExpirySeconds:  a.RegistrationExpirySeconds,
		RegisterOnAdd:              a.Enabled,
		SrtpAllowInsecureSignaling: a.SrtpAllowInsecureSignaling,
		UUID:                       Some(a.ID),
	}
}

// Saved is the settings as the core stores them (no secret).
func (a StoredAccount) Saved() SavedAccount {
	return SavedAccount{
		UUID:                       Some(a.ID),
		DisplayName:                a.DisplayName,
		Username:                   a.Username,
		Domain:                     a.Domain,
		AuthUsername:               a.AuthUsername,
		OutboundProxy:              a.OutboundProxy,
		Transport:                  a.Transport.Transport(),
		Srtp:                       a.Srtp.Mode(),
		SrtpAllowInsecureSignaling: a.SrtpAllowInsecureSignaling,
		RegistrationExpiry:         a.RegistrationExpirySeconds,
		Enabled:                    a.Enabled,
		SortOrder:                  a.SortOrder,
	}
}

// StoredAccountFromSaved converts a core row. Absent for a row without a valid uuid. A transport this app does not
// know falls back to UDP; an unknown SRTP mode falls back to the STRICTEST one (mandatory), never to "off".
func StoredAccountFromSaved(s SavedAccount, hasPassword bool) Option[StoredAccount] {
	id, ok := s.UUID.Get()
	if !ok {
		return None[StoredAccount]()
	}
	transport := StoredUDP
	switch s.Transport {
	case TransportTCP:
		transport = StoredTCP
	case TransportTLS:
		transport = StoredTLS
	}
	var srtp StoredSrtp
	switch s.Srtp {
	case SrtpDisabled:
		srtp = StoredSrtpDisabled
	case SrtpOptional:
		srtp = StoredSrtpOptional
	default:
		srtp = StoredSrtpMandatory
	}
	return Some(StoredAccount{
		ID:                         id,
		DisplayName:                s.DisplayName,
		Username:                   s.Username,
		Domain:                     s.Domain,
		AuthUsername:               s.AuthUsername,
		OutboundProxy:              s.OutboundProxy,
		Transport:                  transport,
		Srtp:                       srtp,
		RegistrationExpirySeconds:  s.RegistrationExpiry,
		SrtpAllowInsecureSignaling: s.SrtpAllowInsecureSignaling,
		Enabled:                    s.Enabled,
		HasPassword:                hasPassword,
		SortOrder:                  s.SortOrder,
	})
}
