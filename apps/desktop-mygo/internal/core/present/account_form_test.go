package present

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/domain"
)

var formID = domain.UUIDFromUint64(0x77)

func noReason() domain.Option[string] { return domain.None[string]() }

func validForm(tls bool) AccountForm {
	f := NewAccountForm(tls, noReason())
	f.Username = "1003"
	f.Domain = "pbx"
	return f
}

func problemText(f AccountForm, field AccountField) string { return f.Problem(en, field).UnwrapOr("") }

// Rust: account_form.rs::required_fields
// CORE-148 CORE-155 CORE-158
func TestFormRequiredFields(t *testing.T) {
	f := NewAccountForm(false, noReason())
	isTrue(t, !f.CanSave())
	isTrue(t, f.Problem(en, FieldUsername).IsSome() && f.Problem(en, FieldDomain).IsSome())
	f.Username = " 1003 "
	f.Domain = "pbx"
	isTrue(t, f.CanSave())
	eq(t, f.Settings(formID).Username, "1003", "trimmed")
}

// Rust: account_form.rs::tls_unavailable_is_not_selectable_and_blocks_save
// CORE-145
func TestFormTLSUnavailableIsNotSelectableAndBlocksSave(t *testing.T) {
	f := validForm(false)
	isTrue(t, !f.IsTransportSelectable(domain.StoredTLS))
	isTrue(t, f.IsTransportSelectable(domain.StoredUDP) && f.IsTransportSelectable(domain.StoredTCP))
	f.Transport = domain.StoredTLS
	isTrue(t, !f.CanSave())
	eq(t, f.Problem(en, FieldTransport), domain.Some(f.TLSUnavailableExplanation(en)))
	isTrue(t, validForm(true).IsTransportSelectable(domain.StoredTLS))
	r := NewAccountForm(false, domain.Some("no system anchors could be loaded"))
	r.Transport = domain.StoredTLS
	isTrue(t, strings.Contains(r.TLSUnavailableExplanation(en), "no system anchors could be loaded"))
	isTrue(t, strings.Contains(r.TLSUnavailableExplanation(en), "never switched off"))
	// The reason is the core's text: sanitised.
	hostile := NewAccountForm(false, domain.Some("bad\u202E\nreason"))
	isTrue(t, strings.Contains(hostile.TLSUnavailableExplanation(en), "bad reason"))
}

// Rust: account_form.rs::tls_account_saves_without_insecure_opt_in_even_with_srtp
// CORE-160 CORE-162
func TestFormTLSAccountSavesWithoutInsecureOptInEvenWithSRTP(t *testing.T) {
	f := validForm(true)
	f.Transport = domain.StoredTLS
	f.Srtp = domain.StoredSrtpMandatory
	f.AllowInsecureSRTP = true
	isTrue(t, !f.SRTPNeedsInsecureOptIn(), "the toggle is shown only for non-TLS + SRTP")
	isTrue(t, f.CanSave())
	s := f.Settings(formID)
	eq(t, s.Transport, domain.StoredTLS)
	eq(t, s.Srtp, domain.StoredSrtpMandatory)
	isTrue(t, !s.SrtpAllowInsecureSignaling, "a stale opt-in is dropped when TLS is chosen")
	isTrue(t, !s.Configuration().SrtpAllowInsecureSignaling)
}

// Rust: account_form.rs::signalling_security_is_about_signalling_only
// CORE-165 CORE-166
func TestSignallingSecurityIsAboutSignallingOnly(t *testing.T) {
	tls := MakeSignallingSecurity(en, domain.StoredTLS)
	isTrue(t, tls.IsEncrypted)
	eq(t, tls.Text, "Signalling: TLS")
	for _, tr := range []domain.StoredTransport{domain.StoredUDP, domain.StoredTCP} {
		s := MakeSignallingSecurity(en, tr)
		isTrue(t, !s.IsEncrypted)
		eq(t, s.Text, "Signalling: unencrypted")
	}
	for _, tr := range domain.AllStoredTransports() {
		d := MakeSignallingSecurity(en, tr).Detail
		isTrue(t, strings.Contains(d, "audio") && strings.Contains(d, "SRTP"), "never implies media security")
	}
}

// Rust: account_form.rs::srtp_without_tls_needs_explicit_opt_in
// CORE-146 CORE-157 CORE-160
func TestFormSRTPWithoutTLSNeedsExplicitOptIn(t *testing.T) {
	f := validForm(false)
	isTrue(t, !f.SRTPNeedsInsecureOptIn(), "SRTP off: no opt-in")
	f.Srtp = domain.StoredSrtpOptional
	isTrue(t, f.SRTPNeedsInsecureOptIn() && !f.CanSave() && f.Problem(en, FieldSrtp).IsSome())
	isTrue(t, !f.AllowInsecureSRTP, "default off")
	f.AllowInsecureSRTP = true
	isTrue(t, f.CanSave())
	isTrue(t, f.Settings(formID).SrtpAllowInsecureSignaling)
	f.Srtp = domain.StoredSrtpMandatory
	isTrue(t, f.Settings(formID).SrtpAllowInsecureSignaling)
	f.Srtp = domain.StoredSrtpDisabled
	isTrue(t, !f.Settings(formID).SrtpAllowInsecureSignaling, "flag only stored when it applies")
	tl := validForm(true)
	tl.Transport = domain.StoredTLS
	tl.Srtp = domain.StoredSrtpMandatory
	isTrue(t, !tl.SRTPNeedsInsecureOptIn() && tl.CanSave())
	isTrue(t, !tl.Settings(formID).SrtpAllowInsecureSignaling)
}

// Rust: account_form.rs::expiry_parsing
// CORE-147 CORE-157
func TestFormExpiryParsing(t *testing.T) {
	f := validForm(false)
	eq(t, f.Settings(formID).RegistrationExpirySeconds, 0)
	f.Expiry = "300"
	eq(t, f.Settings(formID).RegistrationExpirySeconds, 300)
	for _, bad := range []string{"abc", "-5", "1.5", "86401", "99999999999"} {
		f.Expiry = bad
		isTrue(t, !f.CanSave() && f.Problem(en, FieldExpiry).IsSome(), bad)
	}
	f.Expiry = "86400"
	isTrue(t, f.CanSave(), "the core's maximum is allowed")
}

// Rust: account_form.rs::edit_does_not_prefill_password_and_keeps_identity
// CORE-161
func TestFormEditDoesNotPrefillPasswordAndKeepsIdentity(t *testing.T) {
	a := domain.NewStoredAccount(domain.UUIDFromUint64(5), "u", "d")
	a.DisplayName = domain.Some("W")
	a.HasPassword = true
	f := EditingAccountForm(a, false, noReason())
	isTrue(t, f.Password.IsEmpty())
	isTrue(t, strings.Contains(f.PasswordPlaceholder(en), "keep"))
	eq(t, f.Settings(domain.UUIDFromUint64(999)).ID, a.ID, "an edit keeps its id; the generated one is ignored")
	isTrue(t, f.Settings(formID).HasPassword)
	eq(t, f.DisplayName, "W")
	fresh := validForm(false)
	eq(t, fresh.Settings(domain.UUIDFromUint64(999)).ID, domain.UUIDFromUint64(999))
	isTrue(t, !fresh.Settings(formID).HasPassword)
	typed := validForm(false)
	typed.Password = domain.NewSecret("x")
	isTrue(t, typed.Settings(formID).HasPassword)
}

// Rust: account_form.rs::optional_fields_become_none_when_blank
// CORE-158
func TestFormOptionalFieldsBecomeNoneWhenBlank(t *testing.T) {
	f := validForm(false)
	f.DisplayName = "  "
	f.AuthUsername = ""
	f.OutboundProxy = " sip:p "
	s := f.Settings(formID)
	eq(t, optStr(s.DisplayName), "None")
	eq(t, optStr(s.AuthUsername), "None")
	eq(t, optStr(s.OutboundProxy), "Some(sip:p)")
}

// Rust: account_form.rs::stored_tls_account_is_flagged_when_tls_unavailable
// CORE-163
func TestFormStoredTLSAccountIsFlaggedWhenTLSUnavailable(t *testing.T) {
	a := domain.NewStoredAccount(domain.UUIDFromUint64(1), "u", "d")
	a.Transport = domain.StoredTLS
	isTrue(t, !EditingAccountForm(a, false, noReason()).CanSave())
	isTrue(t, EditingAccountForm(a, true, noReason()).CanSave())
}

// Rust: account_form.rs::field_limits_are_enforced_in_bytes
// CORE-148 CORE-152
func TestFormFieldLimitsAreEnforcedInBytes(t *testing.T) {
	f := validForm(false)
	f.Username = strings.Repeat("a", 127)
	isTrue(t, f.CanSave())
	f.Username = strings.Repeat("a", 128)
	isTrue(t, strings.Contains(problemText(f, FieldUsername), "too long"))
	f.Username = strings.Repeat("é", 64) // 128 bytes
	isTrue(t, !f.CanSave(), "limits count bytes, not characters")
	f.Username = "1003"
	f.Domain = strings.Repeat("d", 256)
	isTrue(t, f.Problem(en, FieldDomain).IsSome())
	f.Domain = "pbx"
	f.DisplayName = strings.Repeat("x", 128)
	isTrue(t, f.Problem(en, FieldDisplayName).IsSome())
	f.DisplayName = "bad\x00"
	isTrue(t, strings.Contains(problemText(f, FieldDisplayName), "unsupported characters"))
}

// Rust: account_form.rs::debug_output_never_contains_the_password
// CORE-143
func TestFormDebugOutputNeverContainsThePassword(t *testing.T) {
	f := validForm(false)
	f.Password = domain.NewSecret("hunter2")
	for _, v := range []any{f, &f, domain.Some(f), struct{ F AccountForm }{f}, []AccountForm{f}} {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
			isTrue(t, !strings.Contains(fmt.Sprintf(verb, v), "hunter2"), verb, fmt.Sprintf("%T", v))
		}
	}
	isTrue(t, !strings.Contains(fmt.Sprint(f), "hunter2"))
	isTrue(t, strings.Contains(fmt.Sprintf("%v", f), "<redacted>"))
	isTrue(t, strings.Contains(fmt.Sprintf("%v", f), "1003"), "username and domain are shown, as in Rust")
	empty := validForm(false)
	isTrue(t, strings.Contains(fmt.Sprintf("%+v", &empty), "<empty>"))
}

// new (no Rust test): CORE-140 defaults of a new form.
func TestFormNewDefaults(t *testing.T) {
	f := NewAccountForm(true, domain.Some("r"))
	eq(t, f.DisplayName+f.Username+f.Domain+f.AuthUsername+f.OutboundProxy+f.Expiry+f.Password.Reveal(), "")
	eq(t, f.Transport, domain.StoredUDP)
	eq(t, f.Srtp, domain.StoredSrtpDisabled)
	isTrue(t, f.Enabled && !f.AllowInsecureSRTP && !f.HadPassword && f.EditingID.IsNone() && f.TLSAvailable)
	eq(t, optStr(f.TLSUnavailableReason), "Some(r)")
}

// new (no Rust test): CORE-141 editing copies every field; zero expiry becomes "".
func TestFormEditingCopiesFields(t *testing.T) {
	a := domain.NewStoredAccount(domain.UUIDFromUint64(9), "bob", "pbx:5061")
	a.DisplayName = domain.Some("Bob")
	a.AuthUsername = domain.Some("auth")
	a.OutboundProxy = domain.Some("sip:p")
	a.Transport = domain.StoredTCP
	a.Srtp = domain.StoredSrtpOptional
	a.RegistrationExpirySeconds = 120
	a.SrtpAllowInsecureSignaling = true
	a.Enabled = false
	f := EditingAccountForm(a, true, noReason())
	eq(t, f.DisplayName, "Bob")
	eq(t, f.AuthUsername, "auth")
	eq(t, f.OutboundProxy, "sip:p")
	eq(t, f.Expiry, "120")
	eq(t, f.Transport, domain.StoredTCP)
	eq(t, f.Srtp, domain.StoredSrtpOptional)
	isTrue(t, f.AllowInsecureSRTP && !f.Enabled && f.EditingID == domain.Some(a.ID) && !f.HadPassword)
	a.RegistrationExpirySeconds = 0
	eq(t, EditingAccountForm(a, true, noReason()).Expiry, "")
}

// new (no Rust test): CORE-142 and CORE-164 texts, in both languages.
func TestFormPlaceholdersAndWarning(t *testing.T) {
	f := validForm(false)
	eq(t, f.PasswordPlaceholder(en), "Password (optional)")
	f.HadPassword = true
	eq(t, f.PasswordPlaceholder(en), "Leave blank to keep the saved password")
	isTrue(t, f.PasswordPlaceholder(fr) != f.PasswordPlaceholder(en))
	isTrue(t, strings.Contains(InsecureSRTPWarning(en), "in clear"))
	isTrue(t, InsecureSRTPWarning(fr) != InsecureSRTPWarning(en))
}

// new (no Rust test): CORE-156 save_blocked_reason, CORE-148 problem order, CORE-154 control characters (tab allowed),
// CORE-144 empty reason.
func TestFormSaveBlockedReasonAndProblemOrder(t *testing.T) {
	f := NewAccountForm(false, noReason())
	eq(t, optStr(f.SaveBlockedReason(en)), "Some(Enter the user name.)")
	f.Username = "u"
	eq(t, optStr(f.SaveBlockedReason(en)), "Some(Enter the server (domain).)")
	f.Domain = "d"
	eq(t, optStr(f.SaveBlockedReason(en)), "None")

	g := NewAccountForm(false, noReason())
	g.Username = "\n" // blank after trim, but a control character on the untrimmed value
	g.Transport = domain.StoredTLS
	g.Srtp = domain.StoredSrtpOptional // no opt-in problem on TLS
	g.Expiry = "x"
	var fields []AccountField
	for _, p := range g.Problems(en) {
		fields = append(fields, p.Field)
	}
	eqSlice(t, fields, []AccountField{FieldUsername, FieldDomain, FieldUsername, FieldTransport, FieldExpiry})
	g.Transport = domain.StoredUDP
	fields = nil
	for _, p := range g.Problems(en) {
		fields = append(fields, p.Field)
	}
	eqSlice(t, fields, []AccountField{FieldUsername, FieldDomain, FieldUsername, FieldSrtp, FieldExpiry})

	h := validForm(false)
	h.DisplayName = "a\tb"
	isTrue(t, h.CanSave(), "tab is allowed")
	h.OutboundProxy = "a\u0085b" // C1 control
	isTrue(t, strings.Contains(problemText(h, FieldOutboundProxy), "unsupported characters"))
	empty := NewAccountForm(false, domain.Some("  "))
	isTrue(t, strings.Contains(empty.TLSUnavailableExplanation(en), "the phone engine could not enable it."))
}

// new (no Rust test): CORE-147 Rust u32 parsing accepts one leading '+' and leading zeros; whitespace is trimmed.
// CORE-159
func TestFormExpiryAcceptsPlusSign(t *testing.T) {
	f := validForm(false)
	for in, want := range map[string]uint32{"+300": 300, "007": 7, " 12 ": 12, "+0": 0, "0": 0} {
		f.Expiry = in
		isTrue(t, f.CanSave(), in)
		eq(t, f.Settings(formID).RegistrationExpirySeconds, want, in)
	}
	for _, bad := range []string{"+", "++1", "+-1", "1_0", "1 0", "١", "4294967296"} {
		f.Expiry = bad
		isTrue(t, !f.CanSave(), bad)
		eq(t, f.Settings(formID).RegistrationExpirySeconds, 0, "an invalid expiry saves as 0")
	}
}

// new (no Rust test): CORE-158/CORE-161 Settings of an enabled/disabled form; sort order stays 0.
func TestFormSettingsEnabledAndSortOrder(t *testing.T) {
	f := validForm(false)
	f.Enabled = false
	s := f.Settings(formID)
	isTrue(t, !s.Enabled)
	eq(t, s.SortOrder, 0)
	eq(t, s.ID, formID)
}

type formHolder struct {
	Exported   AccountForm
	unexported AccountForm
	Ptr        *AccountForm
	Slice      []AccountForm
	slice      []AccountForm
	Map        map[string]AccountForm
	mapp       map[string]AccountForm
	Any        any
	any        any
	Opt        domain.Option[AccountForm]
	nested     struct{ in AccountForm }
}

func newFormHolder(f AccountForm) formHolder {
	h := formHolder{Exported: f, unexported: f, Ptr: &f, Slice: []AccountForm{f}, slice: []AccountForm{f},
		Map: map[string]AccountForm{"k": f}, mapp: map[string]AccountForm{"k": f}, Any: f, any: f, Opt: domain.Some(f)}
	h.nested.in = f
	return h
}

// new: the typed password never shows in any textual form, JSON or log, also deep inside other values.
func TestFormPasswordIsAbsentFromEveryOutput(t *testing.T) {
	const secret = "hunter2-Zq9"
	f := validForm(false)
	f.Password = domain.NewSecret(secret)
	h := newFormHolder(f)
	values := []any{f, &f, h, &h, []any{f, h}, map[string]any{"f": f, "h": h}, struct{ f AccountForm }{f}}
	for _, v := range values {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%p", "%T", "%10.3v", "%-8s"} {
			out := fmt.Sprintf(verb, v)
			for _, form := range []string{secret, strconv.Quote(secret), hex.EncodeToString([]byte(secret)), strings.ToUpper(hex.EncodeToString([]byte(secret)))} {
				isTrue(t, !strings.Contains(out, form), verb, fmt.Sprintf("%T", v), out)
			}
		}
	}
	for _, v := range []any{f, &f, h.Exported, h.Slice, h.Map, h.Any, h.Opt, []any{f}} {
		raw, err := json.Marshal(v)
		isTrue(t, err == nil, err)
		isTrue(t, !strings.Contains(string(raw), secret), string(raw))
	}
	isTrue(t, strings.Contains(string(mustJSON(t, f)), `"Password":"\u003credacted\u003e"`))
	var text, js bytes.Buffer
	tl := slog.New(slog.NewTextHandler(&text, nil))
	jl := slog.New(slog.NewJSONHandler(&js, nil))
	for _, l := range []*slog.Logger{tl, jl} {
		l.Info("form", "f", f, "p", &f, "h", h.Exported, "s", h.Slice, "m", h.Map, "a", h.Any, "g", slog.GroupValue(slog.Any("in", f)))
	}
	isTrue(t, !strings.Contains(text.String(), secret), text.String())
	isTrue(t, !strings.Contains(js.String(), secret), js.String())
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// new: == compares the Secret by identity; Equal compares the content, field by field.
func TestFormEqualComparesByContent(t *testing.T) {
	a, b := validForm(false), validForm(false)
	a.Password, b.Password = domain.NewSecret("same"), domain.NewSecret("same")
	isTrue(t, a != b, "== is identity on the password pointer")
	isTrue(t, a.Equal(b) && b.Equal(a))
	b.Password = domain.NewSecret("other")
	isTrue(t, !a.Equal(b))
	b = a
	isTrue(t, a == b && a.Equal(b))
	for name, mut := range map[string]func(*AccountForm){
		"DisplayName": func(f *AccountForm) { f.DisplayName += "x" }, "Username": func(f *AccountForm) { f.Username += "x" },
		"Domain": func(f *AccountForm) { f.Domain += "x" }, "AuthUsername": func(f *AccountForm) { f.AuthUsername += "x" },
		"OutboundProxy": func(f *AccountForm) { f.OutboundProxy += "x" }, "Transport": func(f *AccountForm) { f.Transport = domain.StoredTLS },
		"Srtp": func(f *AccountForm) { f.Srtp = domain.StoredSrtpMandatory }, "Expiry": func(f *AccountForm) { f.Expiry += "1" },
		"AllowInsecureSRTP": func(f *AccountForm) { f.AllowInsecureSRTP = !f.AllowInsecureSRTP },
		"Enabled":           func(f *AccountForm) { f.Enabled = !f.Enabled }, "HadPassword": func(f *AccountForm) { f.HadPassword = !f.HadPassword },
		"TLSAvailable": func(f *AccountForm) { f.TLSAvailable = !f.TLSAvailable },
		"EditingID":    func(f *AccountForm) { f.EditingID = domain.Some(domain.UUIDFromUint64(77)) },
		"Reason":       func(f *AccountForm) { f.TLSUnavailableReason = domain.Some("why") },
	} {
		c := a
		mut(&c)
		isTrue(t, !a.Equal(c), name)
	}
	empty, none := validForm(false), validForm(false)
	none.Password = domain.Secret{}
	isTrue(t, empty.Equal(none) && empty.Password.IsEmpty())
}
