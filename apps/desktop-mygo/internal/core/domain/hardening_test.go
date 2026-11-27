package domain

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"testing"

	"dringgphone/desktop/internal/core/i18n"
)

const secretText = "S3cr3t-Pa55w0rd!"

type secretHolder struct {
	Exported      Secret
	unexported    Secret
	PtrExported   *Secret
	ptrUnexported *Secret
	Slice         []Secret
	slice         []Secret
	Map           map[string]Secret
	mapp          map[string]Secret
	Opt           Option[Secret]
	opt           Option[Secret]
	Nested        struct{ In Secret }
	nested        struct{ in Secret }
}

func newSecretHolder() secretHolder {
	s := NewSecret(secretText)
	return secretHolder{
		Exported: s, unexported: s, PtrExported: &s, ptrUnexported: &s,
		Slice: []Secret{s}, slice: []Secret{s},
		Map: map[string]Secret{"k": s}, mapp: map[string]Secret{"k": s},
		Opt: Some(s), opt: Some(s),
		Nested: struct{ In Secret }{s}, nested: struct{ in Secret }{s},
	}
}

// assertNoSecret fails when text contains the secret in clear, hex, quoted or decimal-byte form.
func assertNoSecret(t *testing.T, what, text, secret string) {
	t.Helper()
	forms := []string{secret, hex.EncodeToString([]byte(secret)), strconv.Quote(secret), fmt.Sprint([]byte(secret)), fmt.Sprintf("%d", []byte(secret)), secret[:6]}
	for _, f := range forms {
		if strings.Contains(text, f) || strings.Contains(strings.ToUpper(text), strings.ToUpper(f)) {
			t.Errorf("%s leaks %q: %s", what, f, text)
		}
	}
}

func TestSecretBasics(t *testing.T) {
	s := NewSecret(secretText)
	if s.Reveal() != secretText || s.IsEmpty() {
		t.Error("reveal")
	}
	var z Secret
	if z.Reveal() != "" || !z.IsEmpty() || !NewSecret("").IsEmpty() {
		t.Error("zero")
	}
	if !s.Equal(NewSecret(secretText)) || s.Equal(z) || !z.Equal(NewSecret("")) {
		t.Error("equal")
	}
	if s.String() != RedactedText || s.GoString() != RedactedText {
		t.Error("string")
	}
	b, err := s.MarshalJSON()
	if err != nil || string(b) != `"<redacted>"` {
		t.Error(string(b), err)
	}
	if b, _ := s.MarshalText(); string(b) != RedactedText {
		t.Error("text")
	}
}

// Every textual rendering of a Secret, alone or inside any container, by value or pointer, in exported or unexported
// fields, hides the text.
func TestSecretNeverRendersTheText(t *testing.T) {
	h := newSecretHolder()
	verbs := []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%x", "%X", "%T", "%p", "%10.3v", "%-20s"}
	values := map[string]any{
		"secret":       NewSecret(secretText),
		"secret ptr":   func() *Secret { s := NewSecret(secretText); return &s }(),
		"holder":       h,
		"holder ptr":   &h,
		"holders":      []secretHolder{h},
		"holder map":   map[string]secretHolder{"a": h},
		"ptr slice":    []*secretHolder{&h},
		"any slice":    []any{h, &h},
		"holder in an": struct{ inner secretHolder }{h},
		"holder in ptr": &struct {
			inner  secretHolder
			Public *secretHolder
		}{h, &h},
	}
	for name, v := range values {
		for _, verb := range verbs {
			assertNoSecret(t, name+" "+verb, fmt.Sprintf(verb, v), secretText)
		}
		assertNoSecret(t, name+" Sprint", fmt.Sprint(v), secretText)
		assertNoSecret(t, name+" Sprintln", fmt.Sprintln(v), secretText)
		assertNoSecret(t, name+" Errorf", fmt.Errorf("%w %v", errors.New("x"), v).Error(), secretText)
	}
	if got := fmt.Sprintf("%v|%+v|%#v|%s|%q|%d|%x", NewSecret(secretText), NewSecret(secretText), NewSecret(secretText), NewSecret(secretText), NewSecret(secretText), NewSecret(secretText), NewSecret(secretText)); got != strings.Repeat("<redacted>|", 6)+"<redacted>" {
		t.Error(got)
	}
}

func TestSecretNeverEncodesTheText(t *testing.T) {
	h := newSecretHolder()
	for name, v := range map[string]any{"secret": NewSecret(secretText), "holder": h, "holder ptr": &h, "slice": []secretHolder{h}, "opt": Some(NewSecret(secretText))} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		assertNoSecret(t, name+" json", string(b), secretText)
		b, err = json.MarshalIndent(v, "", " ")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		assertNoSecret(t, name+" json indent", string(b), secretText)
	}
	// The exported secret is redacted, not dropped.
	b, _ := json.Marshal(h)
	var decoded map[string]any
	if err := json.Unmarshal(b, &decoded); err != nil || decoded["Exported"] != RedactedText {
		t.Error(string(b), err)
	}
	if b, _ := json.Marshal(map[Secret]int{}); string(b) != "{}" {
		t.Error(string(b))
	}
}

func TestSecretNeverLogsTheText(t *testing.T) {
	h := newSecretHolder()
	s := NewSecret(secretText)
	for _, mk := range []struct {
		name string
		mk   func(*bytes.Buffer) *slog.Logger
	}{
		{"json", func(b *bytes.Buffer) *slog.Logger { return slog.New(slog.NewJSONHandler(b, nil)) }},
		{"text", func(b *bytes.Buffer) *slog.Logger { return slog.New(slog.NewTextHandler(b, nil)) }},
	} {
		var buf bytes.Buffer
		l := mk.mk(&buf)
		l.Info("m", "secret", s, "ptr", &s, "holder", h, "holderptr", &h, "any", slog.AnyValue(h), "group", slog.Group("g", "s", s), "list", []Secret{s})
		l.With("s", s).Info("with")
		assertNoSecret(t, "slog "+mk.name, buf.String(), secretText)
		if !strings.Contains(buf.String(), "redacted") {
			t.Errorf("%s: %s", mk.name, buf.String())
		}
	}
}

func TestStoredEnumsOutOfRangeFailClosed(t *testing.T) {
	bad := StoredSrtp(7)
	if bad.IsValid() || bad.Mode() != SrtpMandatory || bad.IDStr() != "invalid" || StoredSrtp(-1).Mode() != SrtpMandatory {
		t.Errorf("%v %v %v", bad.IsValid(), bad.Mode(), bad.IDStr())
	}
	loc := i18n.Localizer{}
	if bad.Label(loc) != StoredSrtpMandatory.Label(loc) || bad.Label(loc) == StoredSrtpDisabled.Label(loc) {
		t.Error("label")
	}
	for _, s := range AllStoredSrtp() {
		if !s.IsValid() {
			t.Error(s)
		}
	}
	if StoredSrtpDisabled.Mode() != SrtpDisabled || StoredSrtpOptional.Mode() != SrtpOptional || StoredSrtpMandatory.Mode() != SrtpMandatory ||
		StoredSrtpDisabled.IDStr() != "off" {
		t.Error("known values changed")
	}
	for _, tr := range []StoredTransport{9, -1} {
		if tr.IsValid() || tr.Transport() != TransportTLS || tr.Label() != "TLS" {
			t.Errorf("%d -> %v %q", tr, tr.Transport(), tr.Label())
		}
	}
	for _, tr := range AllStoredTransports() {
		if !tr.IsValid() {
			t.Error(tr)
		}
	}
	if StoredUDP.Transport() != TransportUDP || StoredTCP.Transport() != TransportTCP || StoredTLS.Transport() != TransportTLS ||
		StoredUDP.Label() != "UDP" || StoredTCP.Label() != "TCP" {
		t.Error("known transports changed")
	}
	// An out-of-range stored choice never yields a weaker configuration than the strictest.
	a := NewStoredAccount(UUID{}, "u", "d")
	a.Srtp, a.Transport = StoredSrtp(7), StoredTransport(7)
	if c := a.Configuration(); c.Srtp != SrtpMandatory || c.Transport != TransportTLS {
		t.Errorf("%+v", c)
	}
	if s := a.Saved(); s.Srtp != SrtpMandatory || s.Transport != TransportTLS {
		t.Errorf("%+v", s)
	}
}

func TestEngineErrorValueAndPointerForms(t *testing.T) {
	want := EngineErrorFromStatus(2, "boom")
	var ptr error = &want
	forms := map[string]error{
		"value":       want,
		"pointer":     ptr,
		"wrapped val": fmt.Errorf("ctx: %w", want),
		"wrapped ptr": fmt.Errorf("ctx: %w", ptr),
		"joined":      errors.Join(errors.New("a"), ptr),
		"double wrap": fmt.Errorf("a: %w", fmt.Errorf("b: %w", ptr)),
	}
	for name, err := range forms {
		var v EngineError
		if !errors.As(err, &v) || v != want {
			t.Errorf("%s: value target %v", name, v)
		}
		var p *EngineError
		if !errors.As(err, &p) || p == nil || *p != want {
			t.Errorf("%s: pointer target", name)
		}
		if got, ok := AsEngineError(err); !ok || got != want {
			t.Errorf("%s: helper", name)
		}
	}
	if _, ok := AsEngineError(errors.New("x")); ok {
		t.Error("foreign")
	}
	if _, ok := AsEngineError(nil); ok {
		t.Error("nil")
	}
}

func TestEventConstructorsAndZeroDirection(t *testing.T) {
	c := NewCallStateEvent(1, 2, CallIncoming, DirectionIncoming, "sip:a@b", 180, "r")
	if c != (CallStateEvent{Call: 1, Account: 2, State: CallIncoming, Direction: DirectionIncoming, RemoteURI: "sip:a@b", SipStatus: 180, Reason: "r"}) {
		t.Error(c)
	}
	if NewCallStateEvent(1, 2, CallRinging, DirectionUnset, "", 0, "").Direction != DirectionUnset {
		t.Error("unset kept")
	}
	evs := []Event{
		NewPresenceEvent(1, 2, PresenceBusy, "u", 200, "r"), NewRegistrationEvent(2, RegistrationRegistered, 200, "ok"), c,
		NewCallMediaEvent(1, MediaActive, true, "opus"), NewDtmfEvent(1, '5'), NewAudioDevicesChangedEvent(),
		NewCallTransferEvent(2, 1, TransferRequested, 0, ""), NewHistoryChangedEvent(), NewAudioStateEvent(AudioOpen, ""), NewUnknownEvent(77),
	}
	if len(evs) != 10 {
		t.Fatal("ten variants")
	}
	if m := NewCallMediaEvent(3, MediaLocalHold, true, "pcmu"); m.Call != 3 || m.State != MediaLocalHold || !m.SrtpActive || m.Codec != "pcmu" {
		t.Error(m)
	}
	if p := NewPresenceEvent(9, 8, PresenceAway, "x", 1, "y"); p.Subscription != 9 || p.Account != 8 || p.State != PresenceAway || p.RemoteURI != "x" || p.SipStatus != 1 || p.Reason != "y" {
		t.Error(p)
	}
	if r := NewRegistrationEvent(3, RegistrationFailed, 403, "no"); r.Account != 3 || r.State != RegistrationFailed || r.SipStatus != 403 || r.Reason != "no" {
		t.Error(r)
	}
	if x := NewCallTransferEvent(4, 5, TransferFailed, 500, "e"); x.Account != 4 || x.Call != 5 || x.State != TransferFailed || x.SipStatus != 500 || x.Reason != "e" {
		t.Error(x)
	}
	if d := NewDtmfEvent(6, '#'); d.Call != 6 || d.Digit != '#' {
		t.Error(d)
	}
	if a := NewAudioStateEvent(AudioFailed, "mic"); a.State != AudioFailed || a.Reason != "mic" {
		t.Error(a)
	}
	if NewUnknownEvent(5).TypeID != 5 {
		t.Error("unknown")
	}
}

func TestSecretOptionHelpers(t *testing.T) {
	if !NoSecret().IsNone() || !SomeSecret("x").IsSome() {
		t.Fatal("presence")
	}
	if s := SomeSecret("").Unwrap(); !s.IsEmpty() {
		t.Fatal("SomeSecret(\"\") must be present but empty")
	}
	cases := []struct {
		a, b Option[Secret]
		want bool
	}{
		{NoSecret(), NoSecret(), true},
		{NoSecret(), SomeSecret(""), false},
		{SomeSecret("a"), SomeSecret("a"), true},
		{SomeSecret("a"), SomeSecret("b"), false},
		{SomeSecret("a"), NoSecret(), false},
		{SomeSecret(""), SomeSecret(""), true},
	}
	for i, c := range cases {
		if got := SecretOptionEqual(c.a, c.b); got != c.want {
			t.Errorf("case %d: got %v want %v", i, got, c.want)
		}
	}
	if RevealOr(SomeSecret("pw"), "d") != "pw" || RevealOr(NoSecret(), "d") != "d" {
		t.Fatal("RevealOr")
	}
	if got := fmt.Sprintf("%v %+v %#v", SomeSecret(secretText), SomeSecret(secretText), SomeSecret(secretText)); strings.Contains(got, secretText) {
		t.Fatalf("option leaks: %s", got)
	}
}
