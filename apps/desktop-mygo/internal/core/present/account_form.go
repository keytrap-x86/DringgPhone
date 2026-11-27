package present

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
)

// Editable state and validation rules of the add/edit account form. Pure value type. Ported from `AccountForm.swift`
// and the signalling-security text of `StoredAccount.swift` through Rust `presentation/account_form.rs`. The core
// remains the authority on field syntax; only rules the UI must enforce truthfully live here, plus the core's field
// limits (fixed-size C buffers).

// AccountField names a field of the account form (Rust `account_form::Field`).
type AccountField int

// AccountField values.
const (
	FieldDisplayName AccountField = iota
	FieldUsername
	FieldDomain
	FieldAuthUsername
	FieldOutboundProxy
	FieldTransport
	FieldSrtp
	FieldExpiry
)

// FormProblem is one validation problem of the form (Rust `account_form::Problem`).
type FormProblem struct {
	Field   AccountField
	Message string
}

// Core limits (`dg_saved_account` buffers hold at most capacity - 1 bytes) and the registration expiry maximum
// (Rust `account_form::limits`).
const (
	FormDisplayNameBytes   = 127
	FormUsernameBytes      = 127
	FormAuthUsernameBytes  = 127
	FormDomainBytes        = 255
	FormOutboundProxyBytes = 255
	FormMaxExpirySeconds   = 86_400
)

// AccountForm is the editable state of the add/edit account form. A plain value: copy it freely. Because Password is
// a [domain.Secret] (it holds a pointer), == on two forms compares the password by identity and is NOT content
// equality: use [AccountForm.Equal] ("is the form changed" is a content comparison, as in Rust). It still compiles
// with ==, so mind it: two forms with the same typed text are != unless they share the Secret.
//
// Password is the typed password (form input only, never in AppState). Empty on edit means "keep the saved one".
// Never pre-filled. The UI sets domain.NewSecret(text) on each edit. It lives here, as in Rust, and nowhere else:
// [AccountForm.Settings] only derives HasPassword from it. The Secret prints, encodes and logs as a placeholder
// whatever the verb or the nesting, and the type has a redacted summary through [AccountForm.Format].
type AccountForm struct {
	DisplayName       string
	Username          string
	Domain            string
	AuthUsername      string
	OutboundProxy     string
	Transport         domain.StoredTransport
	Srtp              domain.StoredSrtp
	Expiry            string
	AllowInsecureSRTP bool
	Enabled           bool
	Password          domain.Secret
	EditingID         domain.Option[domain.UUID]
	HadPassword       bool
	TLSAvailable      bool
	// TLSUnavailableReason is why TLS cannot be selected (the engine's reason), when TLSAvailable is false.
	TLSUnavailableReason domain.Option[string]
}

// Equal compares two forms by content: every field, the password by its text. Use it instead of == (see AccountForm).
func (f AccountForm) Equal(o AccountForm) bool {
	return f.DisplayName == o.DisplayName && f.Username == o.Username && f.Domain == o.Domain &&
		f.AuthUsername == o.AuthUsername && f.OutboundProxy == o.OutboundProxy && f.Transport == o.Transport &&
		f.Srtp == o.Srtp && f.Expiry == o.Expiry && f.AllowInsecureSRTP == o.AllowInsecureSRTP && f.Enabled == o.Enabled &&
		f.Password.Equal(o.Password) && f.EditingID == o.EditingID && f.HadPassword == o.HadPassword &&
		f.TLSAvailable == o.TLSAvailable && f.TLSUnavailableReason == o.TLSUnavailableReason
}

// Format implements fmt.Formatter for every verb: a short Rust-style summary (after Rust's `Debug`; the transport and
// SRTP are printed with their labels, not Rust's variant names), in which the password never appears (only "<empty>"
// or "<redacted>"). Defined on the value, so values and pointers both print redacted.
func (f AccountForm) Format(s fmt.State, verb rune) {
	pw := "<redacted>"
	if f.Password.IsEmpty() {
		pw = "<empty>"
	}
	_, _ = io.WriteString(s, "AccountForm { username: "+strconv.Quote(f.Username)+", domain: "+strconv.Quote(f.Domain)+
		", transport: "+f.Transport.Label()+", srtp: "+f.Srtp.IDStr()+", password: \""+pw+"\", .. }")
}

// String is the same redacted text (so a %s of an embedded value that is not reached by Format stays safe).
func (f AccountForm) String() string { return fmt.Sprint(f) }

// GoString is the same redacted text.
func (f AccountForm) GoString() string { return fmt.Sprint(f) }

// InsecureSRTPWarning is the warning shown next to the opt-in.
func InsecureSRTPWarning(loc i18n.Localizer) string { return loc.T(i18n.InsecureSrtpWarning) }

// NewAccountForm is the empty form: UDP, SRTP off, enabled, nothing typed.
func NewAccountForm(tlsAvailable bool, tlsUnavailableReason domain.Option[string]) AccountForm {
	return AccountForm{
		Transport:            domain.StoredUDP,
		Srtp:                 domain.StoredSrtpDisabled,
		Enabled:              true,
		TLSAvailable:         tlsAvailable,
		TLSUnavailableReason: tlsUnavailableReason,
	}
}

// EditingAccountForm is the form of an existing account (Rust `AccountForm::editing`). The password is never
// pre-filled; HadPassword remembers that one is saved.
func EditingAccountForm(a domain.StoredAccount, tlsAvailable bool, tlsUnavailableReason domain.Option[string]) AccountForm {
	f := NewAccountForm(tlsAvailable, tlsUnavailableReason)
	f.DisplayName = a.DisplayName.UnwrapOr("")
	f.Username = a.Username
	f.Domain = a.Domain
	f.AuthUsername = a.AuthUsername.UnwrapOr("")
	f.OutboundProxy = a.OutboundProxy.UnwrapOr("")
	f.Transport = a.Transport
	f.Srtp = a.Srtp
	if a.RegistrationExpirySeconds != 0 {
		f.Expiry = strconv.FormatUint(uint64(a.RegistrationExpirySeconds), 10)
	}
	f.AllowInsecureSRTP = a.SrtpAllowInsecureSignaling
	f.Enabled = a.Enabled
	f.EditingID = domain.Some(a.ID)
	f.HadPassword = a.HasPassword
	return f
}

// TLSUnavailableExplanation is shown when TLS cannot be selected. Verification is never switched off as a workaround.
// The reason is the core's text: trimmed and sanitised to 200 characters.
func (f AccountForm) TLSUnavailableExplanation(loc i18n.Localizer) string {
	why := ""
	if r, ok := f.TLSUnavailableReason.Get(); ok {
		if r = strings.TrimSpace(r); r != "" {
			why = Sanitize(r, 200)
		}
	}
	if why == "" {
		why = loc.T(i18n.TlsEngineCouldNotEnable)
	}
	return loc.Tr(i18n.TlsUnavailable, i18n.A("why", why))
}

// IsTransportSelectable: TLS only when the engine can do it.
func (f AccountForm) IsTransportSelectable(t domain.StoredTransport) bool {
	return t != domain.StoredTLS || f.TLSAvailable
}

// SRTPNeedsInsecureOptIn: SRTP optional/mandatory without TLS needs the explicit opt-in (the core refuses it
// otherwise). On a TLS account the SDES keys travel inside the encrypted signalling, so no opt-in exists or is shown.
func (f AccountForm) SRTPNeedsInsecureOptIn() bool {
	return f.Srtp != domain.StoredSrtpDisabled && f.Transport != domain.StoredTLS
}

// PasswordPlaceholder is the hint of the password field.
func (f AccountForm) PasswordPlaceholder(loc i18n.Localizer) string {
	if f.HadPassword {
		return loc.T(i18n.PasswordKeepPlaceholder)
	}
	return loc.T(i18n.PasswordOptionalPlaceholder)
}

// parsedExpiry: absent = invalid. Blank = 0 (core default). Like Rust `str::parse::<u32>`, one leading '+' is
// accepted; a '-' or any non-digit is not.
func (f AccountForm) parsedExpiry() domain.Option[uint32] {
	t := strings.TrimSpace(f.Expiry)
	if t == "" {
		return domain.Some(uint32(0))
	}
	t = strings.TrimPrefix(t, "+")
	if t == "" || t[0] < '0' || t[0] > '9' {
		return domain.None[uint32]()
	}
	v, err := strconv.ParseUint(t, 10, 32)
	if err != nil || v > FormMaxExpirySeconds {
		return domain.None[uint32]()
	}
	return domain.Some(uint32(v))
}

// Problems lists the validation problems in the order the form shows them: required fields, then per-field limits
// (bytes, then control characters), TLS, SRTP opt-in, expiry.
func (f AccountForm) Problems(loc i18n.Localizer) []FormProblem {
	p := []FormProblem{}
	if strings.TrimSpace(f.Username) == "" {
		p = append(p, FormProblem{FieldUsername, loc.T(i18n.EnterUserName)})
	}
	if strings.TrimSpace(f.Domain) == "" {
		p = append(p, FormProblem{FieldDomain, loc.T(i18n.EnterServerDomain)})
	}
	tooLong := func(s string, max int) bool { return len(strings.TrimSpace(s)) > max }
	badChars := func(s string) bool {
		return strings.IndexFunc(s, func(c rune) bool { return unicode.IsControl(c) && c != '\t' }) >= 0
	}
	for _, r := range [...]struct {
		field      AccountField
		s          string
		max        int
		tooLongMsg i18n.Msg
		controlMsg i18n.Msg
	}{
		{FieldDisplayName, f.DisplayName, FormDisplayNameBytes, i18n.NameTooLong, i18n.NameControlChars},
		{FieldUsername, f.Username, FormUsernameBytes, i18n.UserNameTooLong, i18n.UserNameControlChars},
		{FieldAuthUsername, f.AuthUsername, FormAuthUsernameBytes, i18n.AuthNameTooLong, i18n.AuthNameControlChars},
		{FieldDomain, f.Domain, FormDomainBytes, i18n.ServerTooLong, i18n.ServerControlChars},
		{FieldOutboundProxy, f.OutboundProxy, FormOutboundProxyBytes, i18n.ProxyTooLong, i18n.ProxyControlChars},
	} {
		if tooLong(r.s, r.max) {
			p = append(p, FormProblem{r.field, loc.Tr(r.tooLongMsg, i18n.A("max", r.max))})
		} else if badChars(r.s) {
			p = append(p, FormProblem{r.field, loc.T(r.controlMsg)})
		}
	}
	if f.Transport == domain.StoredTLS && !f.TLSAvailable {
		p = append(p, FormProblem{FieldTransport, f.TLSUnavailableExplanation(loc)})
	}
	if f.SRTPNeedsInsecureOptIn() && !f.AllowInsecureSRTP {
		p = append(p, FormProblem{FieldSrtp, loc.Tr(i18n.SrtpNeedsOptIn,
			i18n.A("option", loc.T(i18n.AllowInsecureSrtp)), i18n.A("off", loc.T(i18n.SrtpOff)))})
	}
	if f.parsedExpiry().IsNone() {
		p = append(p, FormProblem{FieldExpiry, loc.Tr(i18n.EnterExpirySeconds, i18n.A("max", uint32(FormMaxExpirySeconds)))})
	}
	return p
}

// Problem is the first problem message of a field.
func (f AccountForm) Problem(loc i18n.Localizer, field AccountField) domain.Option[string] {
	for _, p := range f.Problems(loc) {
		if p.Field == field {
			return domain.Some(p.Message)
		}
	}
	return domain.None[string]()
}

// CanSave: no problems. (Whether there are problems does not depend on the language.)
func (f AccountForm) CanSave() bool { return len(f.Problems(i18n.Localizer{})) == 0 }

// SaveBlockedReason is the first reason Save is disabled, for a hint next to the button.
func (f AccountForm) SaveBlockedReason(loc i18n.Localizer) domain.Option[string] {
	if p := f.Problems(loc); len(p) > 0 {
		return domain.Some(p[0].Message)
	}
	return domain.None[string]()
}

// Settings are the settings to persist/hand to the core. Strings are trimmed; the core validates the rest. newID is
// used when this form does not edit an existing account (see platform.IDGenerator). The password is not part of
// them: HasPassword says whether one is (or stays) saved.
func (f AccountForm) Settings(newID domain.UUID) domain.StoredAccount {
	nz := func(s string) domain.Option[string] {
		t := strings.TrimSpace(s)
		if t == "" {
			return domain.None[string]()
		}
		return domain.Some(t)
	}
	return domain.StoredAccount{
		ID:                        f.EditingID.UnwrapOr(newID),
		DisplayName:               nz(f.DisplayName),
		Username:                  strings.TrimSpace(f.Username),
		Domain:                    strings.TrimSpace(f.Domain),
		AuthUsername:              nz(f.AuthUsername),
		OutboundProxy:             nz(f.OutboundProxy),
		Transport:                 f.Transport,
		Srtp:                      f.Srtp,
		RegistrationExpirySeconds: f.parsedExpiry().UnwrapOr(0),
		// Only meaningful (and only stored) when SRTP is on without TLS.
		SrtpAllowInsecureSignaling: f.SRTPNeedsInsecureOptIn() && f.AllowInsecureSRTP,
		Enabled:                    f.Enabled,
		HasPassword:                f.HadPassword || !f.Password.IsEmpty(),
		SortOrder:                  0,
	}
}

// SignallingSecurity is how the SIP signalling of an account is protected. Says nothing about the media (see the
// SRTP lock on a call).
type SignallingSecurity struct {
	IsEncrypted bool
	Text        string
	Detail      string
}

// MakeSignallingSecurity is the signalling security text of a transport.
func MakeSignallingSecurity(loc i18n.Localizer, transport domain.StoredTransport) SignallingSecurity {
	if transport == domain.StoredTLS {
		return SignallingSecurity{true, loc.T(i18n.SignallingTls), loc.T(i18n.SignallingTlsDetail)}
	}
	return SignallingSecurity{false, loc.T(i18n.SignallingUnencrypted), loc.T(i18n.SignallingUnencryptedDetail)}
}
