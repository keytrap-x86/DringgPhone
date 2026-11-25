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

// IsValid reports whether t is one of the three choices. Rust's closed enum cannot hold anything else; in Go an
// out-of-range integer can come from a corrupt file or an uninitialised conversion.
func (t StoredTransport) IsValid() bool { return t >= StoredUDP && t <= StoredTLS }

// Transport is the core transport of this choice. An out-of-range value FAILS CLOSED to the strictest transport
// (TLS), never to unencrypted UDP.
func (t StoredTransport) Transport() Transport {
	switch t {
	case StoredUDP:
		return TransportUDP
	case StoredTCP:
		return TransportTCP
	}
	return TransportTLS
}

// Label is "UDP", "TCP" or "TLS". An out-of-range value shows what Transport uses: "TLS".
func (t StoredTransport) Label() string {
	switch t {
	case StoredUDP:
		return "UDP"
	case StoredTCP:
		return "TCP"
	}
	return "TLS"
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

// IsValid reports whether s is one of the three choices (see StoredTransport.IsValid).
func (s StoredSrtp) IsValid() bool { return s >= StoredSrtpDisabled && s <= StoredSrtpMandatory }

// Mode is the core SRTP mode of this choice. An out-of-range value FAILS CLOSED to Mandatory (as
// StoredAccountFromSaved does for an unknown core mode), never to Disabled.
func (s StoredSrtp) Mode() SrtpMode {
	switch s {
	case StoredSrtpDisabled:
		return SrtpDisabled
	case StoredSrtpOptional:
		return SrtpOptional
	}
	return SrtpMandatory
}

// IDStr is the stable, untranslated id (element ids, tests): "off", "optional", "mandatory"; "invalid" for an
// out-of-range value (never "off").
func (s StoredSrtp) IDStr() string {
	switch s {
	case StoredSrtpDisabled:
		return "off"
	case StoredSrtpOptional:
		return "optional"
	case StoredSrtpMandatory:
		return "mandatory"
	}
	return "invalid"
}

// Label is the label translated by loc (Rust uses the process language; see the i18n package documentation). An
// out-of-range value shows the label of the mode it enforces (Mandatory), never "off".
func (s StoredSrtp) Label(loc i18n.Localizer) string {
	switch s {
	case StoredSrtpDisabled:
		return loc.T(i18n.SrtpOff)
	case StoredSrtpOptional:
		return loc.T(i18n.SrtpOptional)
	}
	return loc.T(i18n.SrtpMandatory)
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
