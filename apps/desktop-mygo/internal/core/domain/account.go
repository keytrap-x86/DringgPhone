package domain

// AccountConfiguration is the account configuration handed to the engine. The password is NOT part of it: it is
// passed separately and transiently to EngineClient.AddAccount and exists nowhere in state.
type AccountConfiguration struct {
	DisplayName Option[string]
	Username    string
	// Domain is "host[:port]".
	Domain        string
	AuthUsername  Option[string]
	OutboundProxy Option[string]
	Transport     Transport
	Srtp          SrtpMode
	// RegistrationExpirySeconds: 0 = the core default.
	RegistrationExpirySeconds uint32
	RegisterOnAdd             bool
	// SrtpAllowInsecureSignaling: SDES keys travel in clear over non-TLS signalling when true. Leave false.
	SrtpAllowInsecureSignaling bool
	// UUID links the live account to its saved settings (labels call history rows).
	UUID Option[UUID]
}

// NewAccountConfiguration is the default configuration for a user and domain (UDP, SRTP off, register on add).
func NewAccountConfiguration(username, domain string) AccountConfiguration {
	return AccountConfiguration{
		Username:      username,
		Domain:        domain,
		Transport:     TransportUDP,
		Srtp:          SrtpDisabled,
		RegisterOnAdd: true,
	}
}

// SavedAccount holds the stored, non-secret settings of an account as the core's database keeps them
// (`dg_saved_account`).
type SavedAccount struct {
	// UUID is absent when saving a new account (the core generates one); always set on values read back.
	UUID                       Option[UUID]
	DisplayName                Option[string]
	Username                   string
	Domain                     string
	AuthUsername               Option[string]
	OutboundProxy              Option[string]
	Transport                  Transport
	Srtp                       SrtpMode
	SrtpAllowInsecureSignaling bool
	RegistrationExpiry         uint32
	Enabled                    bool
	SortOrder                  int32
	CreatedAt                  Option[Timestamp]
	UpdatedAt                  Option[Timestamp]
}

// NewSavedAccount is the default saved account for a user and domain (enabled, UDP, SRTP off).
func NewSavedAccount(username, domain string) SavedAccount {
	return SavedAccount{
		Username:  username,
		Domain:    domain,
		Transport: TransportUDP,
		Srtp:      SrtpDisabled,
		Enabled:   true,
	}
}

type persistenceKind int

const (
	persistenceUnknown persistenceKind = iota
	persistenceDisabled
	persistenceEnabled
	persistenceUnavailable
)

// PersistenceStatus tells whether the core database (saved accounts, call history) is in use. Build it with
// PersistenceUnknown, PersistenceDisabled, PersistenceEnabled or PersistenceUnavailable; the zero value is Unknown.
// Comparable.
type PersistenceStatus struct {
	kind   persistenceKind
	path   string
	reason string
}

// PersistenceUnknown: the engine has not been created yet.
func PersistenceUnknown() PersistenceStatus { return PersistenceStatus{} }

// PersistenceDisabled: no database path was configured: nothing is stored or recorded.
func PersistenceDisabled() PersistenceStatus { return PersistenceStatus{kind: persistenceDisabled} }

// PersistenceEnabled: the database at path is in use.
func PersistenceEnabled(path string) PersistenceStatus {
	return PersistenceStatus{kind: persistenceEnabled, path: path}
}

// PersistenceUnavailable: the database could not be opened; the engine runs WITHOUT persistence and the file is
// untouched.
func PersistenceUnavailable(path, reason string) PersistenceStatus {
	return PersistenceStatus{kind: persistenceUnavailable, path: path, reason: reason}
}

// IsUnknown reports the Unknown kind.
func (p PersistenceStatus) IsUnknown() bool { return p.kind == persistenceUnknown }

// IsDisabled reports the Disabled kind.
func (p PersistenceStatus) IsDisabled() bool { return p.kind == persistenceDisabled }

// IsEnabled reports the Enabled kind.
func (p PersistenceStatus) IsEnabled() bool { return p.kind == persistenceEnabled }

// IsUnavailable reports the Unavailable kind.
func (p PersistenceStatus) IsUnavailable() bool { return p.kind == persistenceUnavailable }

// Path is the database path of the Enabled and Unavailable kinds ("" otherwise).
func (p PersistenceStatus) Path() string { return p.path }

// Reason is why the database could not be opened (Unavailable kind; "" otherwise).
func (p PersistenceStatus) Reason() string { return p.reason }

type tlsKind int

const (
	tlsUnknown tlsKind = iota
	tlsAvailable
	tlsUnavailable
)

// TlsStatus is the signalling-security capability of the running engine. TLS is only ever available with
// verification on. The zero value is Unknown. Comparable.
type TlsStatus struct {
	kind   tlsKind
	reason string
}

// TLSUnknown: not known yet.
func TLSUnknown() TlsStatus { return TlsStatus{} }

// TLSAvailable: TLS can be used.
func TLSAvailable() TlsStatus { return TlsStatus{kind: tlsAvailable} }

// TLSUnavailable: the engine runs without TLS; reason is the core's message, never a verification bypass.
func TLSUnavailable(reason string) TlsStatus { return TlsStatus{kind: tlsUnavailable, reason: reason} }

// IsUnknown reports the Unknown kind.
func (t TlsStatus) IsUnknown() bool { return t.kind == tlsUnknown }

// IsAvailable reports the Available kind.
func (t TlsStatus) IsAvailable() bool { return t.kind == tlsAvailable }

// IsUnavailable reports the Unavailable kind.
func (t TlsStatus) IsUnavailable() bool { return t.kind == tlsUnavailable }

// Reason is the core's message of the Unavailable kind ("" otherwise).
func (t TlsStatus) Reason() string { return t.reason }
