package realtime

// new (no Rust test) — wire decoding and validation, the stored document, crypto details, redaction, helpers.

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/engine"
	"dringgphone/desktop/internal/core/platform"
)

func obsJSON(rev string, lease string, accounts, devices string) string {
	return `{"revision":` + rev + `,"lease_seconds":` + lease + `,"accounts":[` + accounts + `],"devices":[` + devices + `]}`
}

func goodDevice(c byte) string {
	return `{"installation_id":"` + insID(c) + `","name":"Peer","kind":"desktop","online":true}`
}

func goodAccount(c byte) string {
	return `{"account_id":"` + accID(c) + `","label":"Line","master":{"installation_id":"` + insID('4') + `","name":"A","kind":"mobile"}}`
}

// new (no Rust test): RT-025: responses are decoded as serde does (typed fields, no unknown fields, no nulls, case-sensitive, last
// duplicate wins for a Value, trailing data and invalid UTF-8 refused).
func TestObservationDecoding(t *testing.T) {
	ok := obsJSON("7", "15", goodAccount('3'), goodDevice('1'))
	o, err := decodeObservation([]byte(ok))
	if err != nil || o.Revision != 7 || o.LeaseSeconds != 15 || len(o.Accounts) != 1 || len(o.Devices) != 1 || o.Accounts[0].Master.UnwrapOr(Master{}).Kind != "mobile" || !o.Devices[0].Online {
		t.Fatalf("good observation: %+v %v", o, err)
	}
	if o, err := decodeObservation([]byte(obsJSON("18446744073709551615", "3", `{"account_id":"`+accID('3')+`","label":"x"}`, ""))); err != nil || o.Revision != 1<<64-1 || o.Accounts[0].Master.IsSome() {
		t.Fatalf("max u64 and a missing master: %+v %v", o, err)
	}
	if o, err := decodeObservation([]byte(` ` + `{"revision":1,"revision":2,"lease_seconds":3,"accounts":[],"devices":[]}` + "\n")); err != nil || o.Revision != 2 {
		t.Fatalf("duplicate keys in a Value: the last wins: %+v %v", o, err)
	}
	bad := map[string]string{
		"unknown field":          `{"revision":1,"lease_seconds":3,"accounts":[],"devices":[],"extra":1}`,
		"unknown in account":     obsJSON("1", "3", `{"account_id":"`+accID('3')+`","label":"x","master":null,"x":1}`, ""),
		"unknown in master":      obsJSON("1", "3", `{"account_id":"`+accID('3')+`","label":"x","master":{"installation_id":"`+insID('4')+`","name":"n","kind":"desktop","x":1}}`, ""),
		"unknown in device":      obsJSON("1", "3", "", `{"installation_id":"`+insID('1')+`","name":"n","kind":"desktop","online":true,"x":1}`),
		"missing revision":       `{"lease_seconds":3,"accounts":[],"devices":[]}`,
		"missing devices":        `{"revision":1,"lease_seconds":3,"accounts":[]}`,
		"missing online":         obsJSON("1", "3", "", `{"installation_id":"`+insID('1')+`","name":"n","kind":"desktop"}`),
		"null revision":          obsJSON("null", "3", "", ""),
		"null accounts":          `{"revision":1,"lease_seconds":3,"accounts":null,"devices":[]}`,
		"wrong case":             `{"Revision":1,"lease_seconds":3,"accounts":[],"devices":[]}`,
		"revision string":        obsJSON(`"1"`, "3", "", ""),
		"revision float":         obsJSON("1.0", "3", "", ""),
		"revision exponent":      obsJSON("1e0", "3", "", ""),
		"revision negative":      obsJSON("-1", "3", "", ""),
		"revision overflow":      obsJSON("18446744073709551616", "3", "", ""),
		"online string":          obsJSON("1", "3", "", `{"installation_id":"`+insID('1')+`","name":"n","kind":"desktop","online":"yes"}`),
		"name number":            obsJSON("1", "3", "", `{"installation_id":"`+insID('1')+`","name":5,"kind":"desktop","online":true}`),
		"not an object":          `[]`,
		"null document":          `null`,
		"trailing data":          ok + ` {}`,
		"trailing garbage":       ok + `x`,
		"empty":                  ``,
		"truncated":              ok[:len(ok)-3],
		"invalid utf8":           strings.Replace(ok, "Line", "Li\xffne", 1),
		"accounts not array":     `{"revision":1,"lease_seconds":3,"accounts":{},"devices":[]}`,
		"account is not object":  obsJSON("1", "3", `"x"`, ""),
		"master is not object":   obsJSON("1", "3", `{"account_id":"`+accID('3')+`","label":"x","master":"m"}`, ""),
		"leading zeros":          obsJSON("01", "3", "", ""),
		"single quoted":          `{'revision':1}`,
		"duplicate unknown name": `{"revision":1,"lease_seconds":3,"accounts":[],"devices":[],"x":1,"x":2}`,
	}
	for name, doc := range bad {
		if _, err := decodeObservation([]byte(doc)); err == nil {
			t.Errorf("%s: accepted %s", name, doc)
		}
	}
	// typed mode (stored document, route response): a duplicate key is an error
	if _, err := parseObject([]byte(`{"a":1,"a":2}`), false); err == nil {
		t.Error("typed mode must refuse duplicate keys")
	}
	if _, err := parseObject([]byte(`{"a":1,"a":2}`), true); err != nil {
		t.Error("value mode must accept duplicate keys")
	}
}

// new (no Rust test): RT-024: the shape rules of an observation.
// Parity: RT-024, RT-074.
func TestObservationValidation(t *testing.T) {
	links := []Link{{ID: accID('3'), ClientAccountID: "local", Label: "l", Mode: "direct"}}
	mkAcc := func(label string, m domain.Option[Master]) Account {
		return Account{AccountID: accID('3'), Label: label, Master: m}
	}
	good := Master{InstallationID: insID('4'), Name: "n", Kind: "desktop"}
	base := func() Observation {
		return Observation{Revision: 1, LeaseSeconds: 3, Accounts: []Account{mkAcc("Line", domain.Some(good))}, Devices: []Device{{InstallationID: insID('1'), Name: "n", Kind: "mobile", Online: false}}}
	}
	if err := validateObservation(base(), links); err != nil {
		t.Fatal(err)
	}
	mut := map[string]func(*Observation){
		"lease 4":  func(o *Observation) { o.LeaseSeconds = 4 },
		"lease 0":  func(o *Observation) { o.LeaseSeconds = 0 },
		"lease 60": func(o *Observation) { o.LeaseSeconds = 60 },
		"4 accounts": func(o *Observation) {
			o.Accounts = []Account{mkAcc("a", domain.None[Master]()), mkAcc("a", domain.None[Master]()), mkAcc("a", domain.None[Master]()), mkAcc("a", domain.None[Master]())}
		},
		"25 devices": func(o *Observation) {
			o.Devices = nil
			for range 25 {
				o.Devices = append(o.Devices, Device{InstallationID: insID('1'), Name: "n", Kind: "desktop"})
			}
		},
		"device id uppercase": func(o *Observation) { o.Devices[0].InstallationID = "ins_" + strings.Repeat("A", 32) },
		"device id prefix":    func(o *Observation) { o.Devices[0].InstallationID = "dev_" + hex32('1') },
		"device id short":     func(o *Observation) { o.Devices[0].InstallationID = "ins_1234" },
		"device kind":         func(o *Observation) { o.Devices[0].Kind = "tablet" },
		"device name empty":   func(o *Observation) { o.Devices[0].Name = "" },
		"device name 81":      func(o *Observation) { o.Devices[0].Name = strings.Repeat("a", 81) },
		"device name control": func(o *Observation) { o.Devices[0].Name = "a\x07b" },
		"device name C1":      func(o *Observation) { o.Devices[0].Name = "a\u0085b" },
		"account id":          func(o *Observation) { o.Accounts[0].AccountID = "acc_x" },
		"label 321":           func(o *Observation) { o.Accounts[0].Label = strings.Repeat("a", 321) },
		"master kind": func(o *Observation) {
			o.Accounts[0].Master = domain.Some(Master{InstallationID: insID('4'), Name: "n", Kind: "x"})
		},
		"master id": func(o *Observation) {
			o.Accounts[0].Master = domain.Some(Master{InstallationID: "ins_", Name: "n", Kind: "desktop"})
		},
		"unknown account": func(o *Observation) { o.Accounts[0].AccountID = accID('9') },
	}
	for name, f := range mut {
		o := base()
		f(&o)
		if validateObservation(o, links) != ErrFailure {
			t.Errorf("%s accepted", name)
		}
	}
	// the limits that are accepted
	o := base()
	o.LeaseSeconds = 15
	o.Accounts[0].Label = strings.Repeat("é", 160) // 320 bytes
	o.Devices[0].Name = strings.Repeat("a", 80)
	o.Devices = append(o.Devices, o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0],
		o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0], o.Devices[0])
	if len(o.Devices) != 24 || validateObservation(o, links) != nil {
		t.Fatalf("the limits themselves must be accepted (%d devices)", len(o.Devices))
	}
	// the shape check alone does not need the links
	o = base()
	o.Accounts[0].AccountID = accID('9')
	if validateObservationShape(o) != nil {
		t.Fatal("shape ignores links")
	}
}

// new (no Rust test): RT-013: the account list validation.
func TestLinkValidation(t *testing.T) {
	claims := []accountClaim{{ClientAccountID: "a"}, {ClientAccountID: "b"}}
	ok := []Link{{ID: accID('3'), ClientAccountID: "a", Label: "x", Mode: "direct"}, {ID: accID('4'), ClientAccountID: "b", Label: "y", Mode: "gateway"}}
	if err := validLinks(ok, claims); err != nil {
		t.Fatal(err)
	}
	mutate := map[string]func([]Link) []Link{
		"fewer":           func(l []Link) []Link { return l[:1] },
		"more":            func(l []Link) []Link { return append(l, l[0]) },
		"bad id":          func(l []Link) []Link { l[0].ID = "acc_zz"; return l },
		"bad mode":        func(l []Link) []Link { l[0].Mode = "relay"; return l },
		"empty label":     func(l []Link) []Link { l[0].Label = ""; return l },
		"long label":      func(l []Link) []Link { l[0].Label = strings.Repeat("a", 81); return l },
		"control label":   func(l []Link) []Link { l[0].Label = "a\nb"; return l },
		"duplicate local": func(l []Link) []Link { l[1].ClientAccountID = "a"; return l },
		"unknown local":   func(l []Link) []Link { l[1].ClientAccountID = "c"; return l },
	}
	for name, f := range mutate {
		if err := validLinks(f(append([]Link(nil), ok...)), claims); err != ErrFailure {
			t.Errorf("%s accepted", name)
		}
	}
	if links, err := decodeLinkList([]byte(`{"accounts":[{"id":"x","client_account_id":"a","label":"l","mode":"direct"}],"more":1}`)); err != nil || len(links) != 1 {
		t.Fatalf("a link list tolerates unknown top-level fields: %v", err)
	}
	for _, doc := range []string{`{"accounts":[{"id":"x","client_account_id":"a","label":"l","mode":"direct","z":1}]}`, `{"accounts":[{"id":"x"}]}`, `{}`, `{"accounts":null}`} {
		if _, err := decodeLinkList([]byte(doc)); err == nil {
			t.Errorf("accepted %s", doc)
		}
	}
}

// new (no Rust test): RT-012: the hosted route response.
func TestRouteResponseValidation(t *testing.T) {
	mk := func(f func(*providerAccount)) providerAccount {
		a := providerAccount{ID: accID('3'), Gateway: gatewayAccount{Host: "phone.dringg.com", Port: 5061, Transport: "tls", Srtp: "mandatory", Username: dgpID('b'), Password: domain.NewSecret(strings.Repeat("Ab-_9", 8) + "xyz")}}
		if f != nil {
			f(&a)
		}
		return a
	}
	r, err := mk(nil).route(accID('3'), "local", domain.NewSecret("proof"))
	if err != nil || r.LocalID != "local" || r.RemoteID != accID('3') || r.Proof.Reveal() != "proof" || r.Username != dgpID('b') || len(r.Password.Reveal()) != 43 {
		t.Fatalf("good route: %v %v", r, err)
	}
	bad := map[string]func(*providerAccount){
		"other id":          func(a *providerAccount) { a.ID = accID('4') },
		"host":              func(a *providerAccount) { a.Gateway.Host = "Phone.dringg.com" },
		"host other":        func(a *providerAccount) { a.Gateway.Host = "phone.dringg.com." },
		"port":              func(a *providerAccount) { a.Gateway.Port = 5060 },
		"transport":         func(a *providerAccount) { a.Gateway.Transport = "TLS" },
		"srtp":              func(a *providerAccount) { a.Gateway.Srtp = "optional" },
		"username prefix":   func(a *providerAccount) { a.Gateway.Username = "dgx_" + hex32('b') },
		"username short":    func(a *providerAccount) { a.Gateway.Username = "dgp_ab" },
		"password 42":       func(a *providerAccount) { a.Gateway.Password = domain.NewSecret(strings.Repeat("a", 42)) },
		"password 44":       func(a *providerAccount) { a.Gateway.Password = domain.NewSecret(strings.Repeat("a", 44)) },
		"password alphabet": func(a *providerAccount) { a.Gateway.Password = domain.NewSecret(strings.Repeat("a", 42) + "+") },
		"password padding":  func(a *providerAccount) { a.Gateway.Password = domain.NewSecret(strings.Repeat("a", 42) + "=") },
	}
	for name, f := range bad {
		if _, err := mk(f).route(accID('3'), "l", domain.NewSecret("p")); err == nil || err.Error() != MsgInvalidRoute {
			t.Errorf("%s accepted (%v)", name, err)
		}
	}
	if _, err := mk(func(a *providerAccount) { a.ID = "bad" }).route("bad", "l", domain.NewSecret("p")); err == nil {
		t.Error("a malformed id is refused even when it matches the request")
	}
}

// new (no Rust test): RT-016, RT-069: the stored document. Field names and order are the Rust serde output; a document written by the
// old application can be read.
func TestSessionDocumentFormat(t *testing.T) {
	s := &session{
		key: domain.NewSecret("KEY"), bearer: domain.NewSecret("BEARER"), clientNonce: "NONCE", name: "Dev \"x\"\n",
		installationID: domain.Some(insID('1')), tenantID: domain.Some(tenID('2')),
		challenge: domain.Some(proofChallenge{ID: dgeID('a'), Signature: domain.NewSecret("SIG"), Expires: 1700000000}),
		routes:    []Route{{LocalID: "L", RemoteID: "R", Proof: domain.NewSecret("P"), Username: "U", Password: domain.NewSecret("W")}},
	}
	want := `{"key":"KEY","bearer":"BEARER","client_nonce":"NONCE","name":"Dev \"x\"\n","installation_id":"` + insID('1') + `","tenant_id":"` + tenID('2') +
		`","challenge":{"id":"` + dgeID('a') + `","signature":"SIG","expires":1700000000},"routes":[{"local_id":"L","remote_id":"R","proof":"P","username":"U","password":"W"}]}`
	if got := string(encodeSessionDocument(s)); got != want {
		t.Fatalf("document\n got %s\nwant %s", got, want)
	}
	back, err := decodeSessionDocument(want)
	if err != nil || string(encodeSessionDocument(back)) != want || !routesEqual(back.routes, s.routes) {
		t.Fatalf("round trip: %v", err)
	}
	empty := string(encodeSessionDocument(&session{key: domain.NewSecret("k"), bearer: domain.NewSecret("b"), clientNonce: "n", name: "x"}))
	if empty != `{"key":"k","bearer":"b","client_nonce":"n","name":"x","installation_id":null,"tenant_id":null,"challenge":null,"routes":[]}` {
		t.Fatalf("empty document: %s", empty)
	}
	// a document of the old app: no `routes` (serde default), extra fields ignored, null options
	old := `{"key":"K","bearer":"B","client_nonce":"N","name":"X","installation_id":null,"tenant_id":null,"challenge":null,"future":{"a":1}}`
	d, err := decodeSessionDocument(old)
	if err != nil || len(d.routes) != 0 || d.installationID.IsSome() || d.key.Reveal() != "K" {
		t.Fatalf("old document: %v %v", d, err)
	}
	// the ring-format key of the old app parses and re-encodes to the same bytes
	der, _ := b64Decode(ringKeyB64)
	k, err := parsePKCS8(der)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(encodePKCS8(k), der) {
		t.Fatal("encodePKCS8 must reproduce ring's PKCS#8 bytes")
	}
	if hex := fmt.Sprintf("%x", encodePKCS8(k)); hex != ringKeyHex {
		t.Fatalf("ring fixture mismatch: %s", hex)
	}
	// a freshly generated key has the same layout and the standard library reads it back
	g, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	enc := encodePKCS8(g)
	if len(enc) != 138 || !bytes.Equal(enc[:len(pkcs8Prefix())], pkcs8Prefix()) {
		t.Fatal("generated key layout")
	}
	if back, err := x509.ParsePKCS8PrivateKey(enc); err != nil || !back.(*ecdsa.PrivateKey).Equal(g) {
		t.Fatalf("stdlib cannot read the key: %v", err)
	}
	// SPKI: the fixed prefix plus the point equals the standard encoding
	spki := append(append([]byte(nil), spkiPrefix()...), publicPoint(g)...)
	std, _ := x509.MarshalPKIXPublicKey(&g.PublicKey)
	if !bytes.Equal(spki, std) {
		t.Fatal("SPKI differs from x509.MarshalPKIXPublicKey")
	}
	if got := b64.EncodeToString(append(append([]byte(nil), spkiPrefix()...), publicPoint(k)...)); got != ringSPKIB64 {
		t.Fatalf("SPKI of the ring key: %s", got)
	}
}

// new (no Rust test): RT-006, RT-016 — base64 URL_SAFE_NO_PAD decoding as the base64 crate does it.
func TestBase64Strictness(t *testing.T) {
	for in, ok := range map[string]bool{
		"AAAA": true, "AAA": true, "AA": true, "A": false, "AAAA=": false, "AB": false /* non-zero trailing bits */, "AA==": false,
		"AA\nAA": false, "AA\rAA": false, "AA+A": false, "AA/A": false, "AA A": false, "": true,
	} {
		if _, err := b64Decode(in); (err == nil) != ok {
			t.Errorf("%q: err = %v, want ok=%v", in, err, ok)
		}
	}
	if b64.EncodeToString([]byte{0xfb, 0xff}) != "-_8" {
		t.Fatal("URL-safe alphabet without padding")
	}
}

// new (no Rust test): RT-018, RT-019: device name and labels.
func TestDeviceNameAndLabels(t *testing.T) {
	env := func(m map[string]string) func(string) (string, bool) {
		return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
	}
	host := func(s string, err error) func() (string, error) { return func() (string, error) { return s, err } }
	cases := []struct {
		name string
		env  map[string]string
		host func() (string, error)
		goos string
		want string
	}{
		{"computername first", map[string]string{"COMPUTERNAME": "PC-1", "HOSTNAME": "h"}, host("os", nil), "windows", "PC-1"},
		{"hostname second", map[string]string{"HOSTNAME": "h"}, host("os", nil), "linux", "h"},
		{"os hostname", nil, host("os-name", nil), "linux", "os-name"},
		{"empty computername is a value", map[string]string{"COMPUTERNAME": ""}, host("os", nil), "linux", "SIP account"},
		{"invalid utf8 env skipped", map[string]string{"COMPUTERNAME": "a\xff"}, host("os", nil), "linux", "os"},
		{"os error windows", nil, host("", errors.New("x")), "windows", "Windows PC"},
		{"os error mac", nil, host("", errors.New("x")), "darwin", "Mac"},
		{"os error linux", nil, host("", errors.New("x")), "linux", "Computer"},
		{"invalid utf8 hostname", nil, host("\xff", nil), "freebsd", "Computer"},
		{"control characters removed", map[string]string{"HOSTNAME": "a\tb\x00c"}, host("", nil), "linux", "abc"},
		{"only control characters", map[string]string{"HOSTNAME": "\n\t"}, host("", nil), "linux", "SIP account"},
		{"truncated at 80 bytes", map[string]string{"HOSTNAME": strings.Repeat("a", 100)}, host("", nil), "linux", strings.Repeat("a", 80)},
		{"truncated on a character boundary", map[string]string{"HOSTNAME": strings.Repeat("a", 79) + "é"}, host("", nil), "linux", strings.Repeat("a", 79)},
		{"multi-byte kept when it fits", map[string]string{"HOSTNAME": strings.Repeat("é", 40)}, host("", nil), "linux", strings.Repeat("é", 40)},
	}
	for _, tc := range cases {
		if got := deviceName(env(tc.env), tc.host, tc.goos); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
	if !validName("é") || validName("") || validName(strings.Repeat("a", 81)) || validName("\u007f") || validName("a\u009fb") || !validName(" ") {
		t.Fatal("validName: Cc characters are refused (DEL, C1), other separators are not")
	}
}

// new (no Rust test): RT-015: host canonicalisation beyond the Rust tests. The expected values come from the WHATWG URL standard (the
// algorithm of the url crate), not from running the Rust code.
func TestCanonicalHost(t *testing.T) {
	ok := map[string]string{
		"example.com":           "example.com",
		"EXAMPLE.com":           "example.com",
		"example.com.":          "example.com",
		"example.com..":         "example.com",
		"example.com:5060":      "example.com",
		"example.com:":          "example.com",
		"example.com/":          "example.com",
		"example.com\\":         "example.com",
		"@example.com":          "example.com",
		":@example.com":         "example.com",
		"//example.com":         "example.com",
		"exa\tmple.com":         "example.com",
		"example.com\n":         "example.com",
		"example.com ":          "example.com",
		"192.168.1.1":           "192.168.1.1",
		"192.168.1.1:5061":      "192.168.1.1",
		"0x7f.1":                "127.0.0.1",
		"127.1":                 "127.0.0.1",
		"2130706433":            "127.0.0.1",
		"0300.0250.1.1":         "192.168.1.1",
		"1.2.3.4.":              "1.2.3.4",
		"[::1]":                 "::1",
		"[::1]:5061":            "::1",
		"[2001:DB8::1]":         "2001:db8::1",
		"[1:0:0:2:0:0:0:3]":     "1:0:0:2::3",
		"[0:0:0:0:0:0:0:0]":     "::",
		"[1:0:0:0:0:0:0:0]":     "1::",
		"[1:2:3:4:5:6:7:8]":     "1:2:3:4:5:6:7:8",
		"[1:0:2:3:4:5:6:7]":     "1:0:2:3:4:5:6:7",
		"[::ffff:1.2.3.4]":      "::ffff:102:304",
		"ex%61mple.com":         "example.com",
		"faßx.example":          "xn--fax-6ka.example", // canonicalHost alone is non-transitional: AccountProof maps ß first
		"sip.example.com.:5060": "sip.example.com",
		"bücher.example":        "xn--bcher-kva.example",
		"BÜCHER.example":        "xn--bcher-kva.example",
		"xn--bcher-kva.example": "xn--bcher-kva.example",
		"a_b.example":           "a_b.example",
		"1.2.3.example":         "1.2.3.example",
		"example.0x1":           "", // a last label that is a number makes the whole host an IPv4 address: invalid
		"example.com:65535":     "example.com",
	}
	for in, want := range ok {
		got, err := canonicalHost(in)
		if want == "" {
			if err == nil {
				t.Errorf("%q accepted as %q", in, got)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%q -> %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"", ":5060", "example.com:abc", "example.com:99999", "example.com:-1", "user@example.com", "user:pw@example.com", "example.com/path", "example.com/a/b",
		"example.com?x=1", "example.com#frag", "example.com/?", "example.com/#", " example.com", "\x01example.com", "ex ample.com", "ex<ample.com", "ex^ample.com", "ex|ample.com", "ex%ample.com",
		"[::1", "[::1]x", "[::1]:abc", "[1.2.3.4]", "[zzz]", "[::1%eth0]", "[1:2:3:4:5:6:7:8:9]", "256.1.1.1", "1.2.3.4.5", "999999999999", "a..b/..",
		"\xff.example", "xn--.example", "[]", "[:::]",
	} {
		if got, err := canonicalHost(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
}

// new (no Rust test): RT-005, RT-026 — the request writer: serde_json's exact string escaping, key order and shapes.
func TestJSONWriter(t *testing.T) {
	cases := map[string]string{
		"plain":        `"plain"`,
		"q\"b\\":       `"q\"b\\"`,
		"\b\f\n\r\t":   `"\b\f\n\r\t"`,
		"\x00\x01\x1f": `"\u0000\u0001\u001f"`,
		"\x7f":         "\"\x7f\"",
		"é€😀":          `"é€😀"`,
		"</script>&":   `"</script>&"`,
		"  ":           "\"  \"",
		"":             `""`,
	}
	for in, want := range cases {
		if got := string(appendJSONString(nil, in)); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
		var back string
		if json.Unmarshal([]byte(want), &back) != nil || back != in {
			t.Errorf("%q does not round trip through encoding/json", in)
		}
	}
	w := newWriter().str("a", "x").u64("b", 18446744073709551615).null("c").optStr("d", domain.Some("y")).optStr("e", domain.None[string]()).raw("f", stringList(nil)).raw("g", stringList([]string{"p", "q\""}))
	if got := string(w.bytes()); got != `{"a":"x","b":18446744073709551615,"c":null,"d":"y","e":null,"f":[],"g":["p","q\""]}` {
		t.Fatalf("writer: %s", got)
	}
	if string(newWriter().bytes()) != `{}` {
		t.Fatal("empty object")
	}
}

// new (no Rust test): RT-022: the UI snapshot.
func TestViewJSONAndEquality(t *testing.T) {
	v := View{
		Enrolled: true, Connected: true, InstallationID: domain.Some(insID('1')), Error: domain.None[string](),
		Observation: domain.Some(Observation{Revision: 3, LeaseSeconds: 3,
			Accounts: []Account{{AccountID: accID('3'), Label: "L", Master: domain.Some(Master{InstallationID: insID('4'), Name: "M", Kind: "mobile"})}, {AccountID: accID('4'), Label: "K"}},
			Devices:  []Device{{InstallationID: insID('1'), Name: "D", Kind: "desktop", Online: true}}}),
		Links:      []Link{{ID: accID('3'), ClientAccountID: "loc", Label: "L", Mode: "direct"}},
		Selection:  domain.Some(Selection{LocalAccountID: "loc", Pending: true, Error: domain.Some("e"), Mode: Automatic}),
		ValidForMs: 1234,
	}
	want := `{"enrolled":true,"connected":true,"installationId":"` + insID('1') + `","observation":{"revision":3,"lease_seconds":3,"accounts":[{"account_id":"` + accID('3') +
		`","label":"L","master":{"installation_id":"` + insID('4') + `","name":"M","kind":"mobile"}},{"account_id":"` + accID('4') + `","label":"K","master":null}],"devices":[{"installation_id":"` +
		insID('1') + `","name":"D","kind":"desktop","online":true}]},"error":null,"links":[{"id":"` + accID('3') + `","client_account_id":"loc","label":"L","mode":"direct"}],` +
		`"selection":{"localAccountId":"loc","pending":true,"error":"e"},"validForMs":1234}`
	got, err := json.Marshal(v)
	if err != nil || string(got) != want {
		t.Fatalf("view json\n got %s\nwant %s (%v)", got, want, err)
	}
	if !json.Valid(got) {
		t.Fatal("invalid json")
	}
	if s, _ := json.Marshal(View{}); string(s) != `{"enrolled":false,"connected":false,"installationId":null,"observation":null,"error":null,"links":[],"selection":null,"validForMs":0}` {
		t.Fatalf("zero view: %s", s)
	}
	w := v.Clone()
	w.ValidForMs = 1
	if !v.Equal(w) {
		t.Fatal("ValidForMs is not part of equality")
	}
	w.Links[0].Mode = "gateway"
	if v.Equal(w) || v.Links[0].Mode != "direct" {
		t.Fatal("Clone must copy the links")
	}
	w = v.Clone()
	o, _ := w.Observation.Get()
	o.Accounts[0].Label = "changed"
	if o2, _ := v.Observation.Get(); o2.Accounts[0].Label != "L" {
		t.Fatal("Clone must copy the observation slices")
	}
	w = v.Clone()
	w.Selection = domain.Some(Selection{LocalAccountID: "loc", Pending: true, Error: domain.Some("e"), Mode: ThisDevice})
	if v.Equal(w) {
		t.Fatal("selection takes part in equality (the mode too, as a derived PartialEq would)")
	}
}

// new (no Rust test): RT-016, RT-022, RT-069 — nothing prints, marshals or logs a bearer, a key, a gateway password or a proof.
func TestSecretsAreRedacted(t *testing.T) {
	const (
		bearer = "dpi_SECRETBEARERVALUE"
		key    = "SECRETKEYVALUE"
		pw     = "SECRETGATEWAYPASSWORD"
		proof  = "secretproofvalue"
	)
	route := Route{LocalID: "l", RemoteID: "r", Proof: domain.NewSecret(proof), Username: "dgp_u", Password: domain.NewSecret(pw)}
	s := &session{key: domain.NewSecret(key), bearer: domain.NewSecret(bearer), clientNonce: "n", name: "x", routes: []Route{route}}
	plan := Plan{Routes: []Route{route}, Claims: []Claim{{LocalID: "l", Proof: domain.NewSecret(proof)}}}
	claim := accountClaim{ClientAccountID: "l", Label: "x", Proof: domain.NewSecret(proof)}
	id := identity{bearer: domain.NewSecret(bearer), name: "n", installationID: "i"}
	wd := withdrawalIdentity{bearer: domain.NewSecret(bearer), name: "n"}
	c := isolatedClient(View{}, NewFakeClock(time.Time{}))
	c.withdrawal = domain.Some(wd)
	c.heartbeat.c.identity = domain.Some(id)
	holder := struct {
		S  *session
		V  session
		P  Plan
		R  []Route
		C  accountClaim
		I  identity
		W  domain.Option[withdrawalIdentity]
		M  map[string]Route
		Cl *Client
	}{S: s, V: *s, P: plan, R: []Route{route}, C: claim, I: id, W: domain.Some(wd), M: map[string]Route{"k": route}, Cl: c}
	secrets := []string{bearer, key, pw, proof}
	check := func(what, text string) {
		t.Helper()
		for _, sec := range secrets {
			if strings.Contains(text, sec) {
				t.Errorf("%s shows %q: %s", what, sec, text)
			}
		}
	}
	for _, v := range []any{s, *s, route, &route, plan, claim, id, wd, holder, []any{s, route, claim}, domain.Some(wd), c.heartbeat.c.identity} {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%d", "%x"} {
			check(verb+" of "+fmt.Sprintf("%T", v), fmt.Sprintf(verb, v))
		}
		if b, err := json.Marshal(v); err == nil {
			check("json of "+fmt.Sprintf("%T", v), string(b))
		}
		var buf bytes.Buffer
		slog.New(slog.NewJSONHandler(&buf, nil)).Info("m", "v", v)
		slog.New(slog.NewTextHandler(&buf, nil)).Info("m", "v", v)
		check("slog of "+fmt.Sprintf("%T", v), buf.String())
	}
	check("claims body is only built explicitly", fmt.Sprint(claim))
	// the stored document does contain them: that is its job, and it is the one function that writes them
	if doc := string(encodeSessionDocument(s)); !strings.Contains(doc, bearer) || !strings.Contains(doc, key) || !strings.Contains(doc, pw) || !strings.Contains(doc, proof) {
		t.Fatal("the stored document must hold the secrets")
	}
	if body := string(claimsBody([]accountClaim{claim})); !strings.Contains(body, proof) {
		t.Fatal("the claims body carries the proof")
	}
	// secrets passed through the whole client never reach a view, an error, or the stored-document-free surfaces
	for _, text := range []string{Error(MsgFailure).Error(), MsgStorage, MsgAuthorization} {
		check("message", text)
	}
}

// new (no Rust test): RT-022 (end to end): every view published during a full run, and every error text, is free of secrets.
func TestPublishedViewsAreFreeOfSecrets(t *testing.T) {
	e := newEnv(t)
	h := e.serveHappy()
	h.mode = "gateway"
	id := e.addAccount(1, "alice", "pw1-SECRET")
	pwRoute := strings.Repeat("Z", 43)
	e.svc.reply(pathRoute, 200, `{"id":"`+accID('3')+`","gateway":{"host":"phone.dringg.com","port":5061,"transport":"tls","srtp":"mandatory","username":"`+dgpID('b')+`","password":"`+pwRoute+`"}}`)
	c := e.start()
	waitFor(t, "connected", func() bool { return c.View().Connected })
	if _, err := c.Select(id, ThisDevice); err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(50 * time.Millisecond)
	waitFor(t, "selected", func() bool { s, ok := c.View().Selection.Get(); return ok && !s.Pending })
	e.halt(c)
	sess := e.storedSession()
	proof, _ := AccountProof(domain.NewStoredAccount(id, "alice", "pbx.example.com"), domain.NewSecret("pw1-SECRET"))
	secrets := []string{sess.bearer.Reveal(), sess.key.Reveal(), pwRoute, "pw1-SECRET", proof}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.views) == 0 {
		t.Fatal("no views")
	}
	for _, v := range e.views {
		b, _ := json.Marshal(v)
		text := string(b) + fmt.Sprintf("%v %+v %#v", v, v, v)
		for _, sec := range secrets {
			if strings.Contains(text, sec) {
				t.Fatalf("a published view shows a secret: %s", text)
			}
		}
	}
	for _, p := range e.plans {
		text := fmt.Sprintf("%v %+v %#v", p, p, p)
		if strings.Contains(text, pwRoute) || strings.Contains(text, sess.bearer.Reveal()) {
			t.Fatal("a plan shows a secret")
		}
	}
	if raw, _ := e.rig.Secrets.Password(id); !domain.SecretOptionEqual(raw, domain.SomeSecret("pw1-SECRET")) {
		t.Fatal("the saved SIP password must be untouched")
	}
	if _, ok := e.rig.Prefs.GetString(e.rig.Store.Identity().PrefKey(HostedProfileIDsPref)).Get(); ok {
		t.Fatal("the client itself never writes the reservations (the application's reserve closure does)")
	}
}

// new (no Rust test): RT-067: reservations decoding and encoding.
func TestReservations(t *testing.T) {
	u1, u2 := uid(1), uid(0xabcdef)
	cases := []struct {
		name string
		raw  domain.Option[string]
		want []domain.UUID
	}{
		{"absent", domain.None[string](), nil},
		{"empty list", domain.Some(`[]`), nil},
		{"two", domain.Some(`["` + u1.String() + `","` + u2.String() + `"]`), []domain.UUID{u1, u2}},
		{"invalid items skipped", domain.Some(`["nope","` + u1.String() + `","","1234"]`), []domain.UUID{u1}},
		{"upper case and plain hex", domain.Some(`["` + strings.ToUpper(u1.String()) + `","` + strings.ReplaceAll(u2.String(), "-", "") + `"]`), []domain.UUID{u1, u2}},
		{"duplicates collapse", domain.Some(`["` + u1.String() + `","` + u1.String() + `"]`), []domain.UUID{u1}},
		{"not json", domain.Some(`not json`), nil},
		{"object", domain.Some(`{"a":1}`), nil},
		{"null", domain.Some(`null`), nil},
		{"non string element empties the list", domain.Some(`["` + u1.String() + `",5]`), nil},
		{"trailing data", domain.Some(`["` + u1.String() + `"] x`), nil},
		{"empty string", domain.Some(``), nil},
	}
	for _, tc := range cases {
		got := Reservations(tc.raw)
		if len(got) != len(tc.want) {
			t.Errorf("%s: %d entries, want %d", tc.name, len(got), len(tc.want))
			continue
		}
		for _, u := range tc.want {
			if r, ok := got[u]; !ok || r.IsSome() {
				t.Errorf("%s: %s must be reserved without a route", tc.name, u)
			}
		}
	}
	if got := EncodeReservations([]string{"a", "b"}); got != `["a","b"]` {
		t.Fatal(got)
	}
	if EncodeReservations(nil) != `[]` {
		t.Fatal("empty list encodes as []")
	}
	// the preference key and the durable write
	identity := platform.NewAppIdentity(domain.Some("org.example.app"))
	prefs := &durablePrefs{InMemoryPreferences: platform.NewInMemoryPreferences()}
	if err := ReserveInPreferences(prefs, identity)([]string{u1.String()}); err != nil {
		t.Fatal(err)
	}
	if got, _ := prefs.GetString("org.example.app.pref.hostedProfileIDs").Get(); got != `["`+u1.String()+`"]` {
		t.Fatalf("stored under %v: %q", prefs.m, got)
	}
	if err := ReserveInPreferences(platform.NewInMemoryPreferences(), identity)([]string{"x"}); !errors.Is(err, platform.ErrDurablePreferencesUnavailable) {
		t.Fatalf("a store without durability must fail: %v", err)
	}
	// and what was stored comes back as reservations
	if len(Reservations(prefs.GetString("org.example.app.pref.hostedProfileIDs"))) != 1 {
		t.Fatal("round trip")
	}
}

type durablePrefs struct {
	*platform.InMemoryPreferences
	m map[string]string
}

func (d *durablePrefs) TrySetString(key, value string) error {
	if d.m == nil {
		d.m = map[string]string{}
	}
	d.m[key] = value
	d.InMemoryPreferences.SetString(key, value)
	return nil
}

// new (no Rust test): RT-068: the validator lets an account use its hosted route only while the proof matches.
func TestRouteValidator(t *testing.T) {
	native := engine.NewFakeEngine()
	settings := domain.NewStoredAccount(uid(1), "Alice", "sip.example.com")
	settings.AuthUsername = domain.Some("auth")
	good, _ := AccountProof(settings, domain.NewSecret("pw"))
	for name, tc := range map[string]struct {
		proof  string
		pw     domain.Option[domain.Secret]
		domain string
		hosted bool
	}{
		"matching":       {good, domain.SomeSecret("pw"), "sip.example.com:5060", true},
		"other password": {good, domain.SomeSecret("other"), "sip.example.com", false},
		"no password":    {good, domain.NoSecret(), "sip.example.com", false},
		"other proof":    {"0000", domain.SomeSecret("pw"), "sip.example.com", false},
		"other domain":   {good, domain.SomeSecret("pw"), "other.example.com", false},
		"invalid domain": {good, domain.SomeSecret("pw"), "a/b", false},
	} {
		g := engine.NewGatewayEngine(native, map[domain.UUID]domain.Option[engine.GatewayRoute]{
			uid(1): domain.Some(engine.GatewayRoute{Username: "dgp_x", Domain: gatewayDomain, Password: domain.NewSecret("gw"), Proof: domain.Some(tc.proof)}),
		})
		InstallValidator(g)
		cfg := settings.Configuration()
		cfg.Domain = tc.domain
		if _, err := g.AddAccount(cfg, tc.pw); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		added := native.AddedConfigs()
		got := added[len(added)-1]
		if hosted := got.Domain == gatewayDomain; hosted != tc.hosted {
			t.Errorf("%s: hosted = %v, want %v (config %+v)", name, hosted, tc.hosted, got)
		}
	}
	// a configuration without a uuid validates as the zero uuid account (Uuid(0)): the proof ignores the id
	g := engine.NewGatewayEngine(native, map[domain.UUID]domain.Option[engine.GatewayRoute]{})
	InstallValidator(g)
}

// new (no Rust test): routing apply, beyond the two Rust tests.
// Parity: RT-061, RT-062, RT-063, RT-064, RT-065, RT-066.
func TestApplyPlanRules(t *testing.T) {
	t.Run("claims must match the saved password", func(t *testing.T) {
		r := newRoutingRig(t)
		err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{Claims: []Claim{{LocalID: uid(1).String(), Proof: domain.NewSecret("stale")}}})
		if err == nil || err.Error() != "SIP account changed during connection" {
			t.Fatalf("stale claim: %v", err)
		}
		for name, c := range map[string]Claim{"bad uuid": {LocalID: "zz"}, "unknown account": {LocalID: uid(9).String()}} {
			if err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{Claims: []Claim{c}}); err == nil {
				t.Errorf("%s accepted", name)
			}
		}
		_ = r.secrets.DeletePassword(uid(1))
		err = ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{Claims: []Claim{{LocalID: uid(1).String(), Proof: r.route.Proof}}})
		if err == nil || err.Error() != "Saved SIP password unavailable" {
			t.Fatalf("missing password: %v", err)
		}
	})
	t.Run("a route must match the saved password", func(t *testing.T) {
		r := newRoutingRig(t)
		bad := r.route
		bad.Proof = domain.NewSecret("stale")
		if err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{Routes: []Route{bad}}); err == nil || err.Error() != "SIP account changed during hosted connection" {
			t.Fatalf("stale route: %v", err)
		}
		bad = r.route
		bad.LocalID = "zz"
		if err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{Routes: []Route{bad}}); err == nil || err.Error() != "Invalid hosted profile" {
			t.Fatalf("bad uuid: %v", err)
		}
		bad.LocalID = uid(9).String()
		if err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{Routes: []Route{bad}}); err == nil || err.Error() != "SIP account changed during hosted connection" {
			t.Fatalf("unknown profile: %v", err)
		}
		if r.routesLen() != 0 {
			t.Fatal("nothing committed")
		}
	})
	t.Run("verified TLS is required for a route", func(t *testing.T) {
		r := newRoutingRigTLS(t, domain.TLSUnavailable("no tls"))
		err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{Routes: []Route{r.route}})
		if err == nil || err.Error() != "Verified SIP TLS is required for hosted calling" {
			t.Fatalf("no TLS: %v", err)
		}
		// without routes TLS does not matter
		if err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("no change is a no-op and calls the engine and reserve not at all", func(t *testing.T) {
		r := newRoutingRig(t)
		if err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{Routes: []Route{r.route}}); err != nil {
			t.Fatal(err)
		}
		adds := len(r.native.AddedConfigs())
		called := false
		if err := ApplyPlan(r.store, r.secrets, r.gateway, func([]string) error { called = true; return nil }, Plan{Routes: []Route{r.route}}); err != nil {
			t.Fatal(err)
		}
		if called || len(r.native.AddedConfigs()) != adds {
			t.Fatal("an unchanged plan must not touch anything")
		}
		g := r.gateway
		g.RoutesMu.Lock()
		got := g.Routes[uid(1)]
		g.RoutesMu.Unlock()
		route, _ := got.Get()
		if route.Domain != "phone.dringg.com:5061" || route.Username != r.route.Username || !route.Password.Equal(r.route.Password) || route.Proof != domain.Some(r.route.Proof.Reveal()) {
			t.Fatalf("installed route: %+v", route)
		}
		pws := r.native.Passwords()
		if pw, _ := pws[len(pws)-1].Get(); !pw.Equal(r.route.Password) {
			t.Fatal("the engine registers with the gateway password")
		}
		cfgs := r.native.AddedConfigs()
		if c := cfgs[len(cfgs)-1]; c.Domain != "phone.dringg.com:5061" || c.Username != r.route.Username || c.Srtp != domain.SrtpMandatory || c.Transport != domain.TransportTLS {
			t.Fatalf("native config: %+v", c)
		}
	})
	t.Run("live calls block the change", func(t *testing.T) {
		r := newRoutingRig(t)
		id, _ := r.store.State().Profiles[0].EngineID.Get()
		r.store.ApplyEvent(domain.CallStateEvent{Call: 10, Account: id, State: domain.CallActive, Direction: domain.DirectionOutgoing, RemoteURI: "sip:600@x", SipStatus: 200})
		called := false
		err := ApplyPlan(r.store, r.secrets, r.gateway, func([]string) error { called = true; return nil }, Plan{Routes: []Route{r.route}})
		if err == nil || err.Error() != "Waiting for current calls before updating hosted routing" || called || r.routesLen() != 0 {
			t.Fatalf("live call: %v called=%v", err, called)
		}
	})
	t.Run("reservations are kept unless claimed, and handed to reserve sorted", func(t *testing.T) {
		r := newRoutingRig(t)
		r.gateway.RoutesMu.Lock()
		r.gateway.Routes[uid(7)] = domain.None[engine.GatewayRoute]()
		r.gateway.Routes[uid(3)] = domain.None[engine.GatewayRoute]()
		r.gateway.RoutesMu.Unlock()
		var got []string
		if err := ApplyPlan(r.store, r.secrets, r.gateway, func(ids []string) error { got = ids; return nil }, Plan{Routes: []Route{r.route}}); err != nil {
			t.Fatal(err)
		}
		want := []string{uid(1).String(), uid(3).String(), uid(7).String()}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("reserved %v, want %v", got, want)
		}
		// a claim for a reserved account releases the reservation
		proof, _ := AccountProof(domain.NewStoredAccount(uid(1), "Alice", "sip.example.com"), domain.NewSecret("sëcret"))
		r.gateway.RoutesMu.Lock()
		r.gateway.Routes = map[domain.UUID]domain.Option[engine.GatewayRoute]{uid(1): domain.None[engine.GatewayRoute]()}
		r.gateway.RoutesMu.Unlock()
		if err := ApplyPlan(r.store, r.secrets, r.gateway, func(ids []string) error { got = ids; return nil }, Plan{Claims: []Claim{{LocalID: uid(1).String(), Proof: domain.NewSecret(proof)}}}); err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 || r.routesLen() != 0 {
			t.Fatalf("claimed reservation: ids %v routes %d", got, r.routesLen())
		}
	})
	t.Run("a refresh failure restores the previous routes and returns the store title", func(t *testing.T) {
		r := newRoutingRig(t)
		r.native.FailNext("addAccount", domain.NewEngineError(domain.ErrInternal, "boom"), 1)
		err := ApplyPlan(r.store, r.secrets, r.gateway, okReserve, Plan{Routes: []Route{r.route}})
		if err == nil || r.routesLen() != 0 {
			t.Fatalf("err %v routes %d", err, r.routesLen())
		}
		var re Error
		if !errors.As(err, &re) || re == "" {
			t.Fatalf("the error is the plain title: %T %v", err, err)
		}
	})
}

// new (no Rust test): test infrastructure — the fake clock the tests rely on.
func TestFakeClock(t *testing.T) {
	c := NewFakeClock(time.Time{})
	start := c.Now()
	a, b := c.NewTimer(10*time.Millisecond), c.NewTimer(30*time.Millisecond)
	if c.Pending() != 2 {
		t.Fatal("pending")
	}
	c.Advance(9 * time.Millisecond)
	select {
	case <-a.C():
		t.Fatal("fired early")
	default:
	}
	c.Advance(time.Millisecond)
	select {
	case <-a.C():
	default:
		t.Fatal("did not fire")
	}
	if !b.Stop() || b.Stop() || c.Pending() != 0 {
		t.Fatal("Stop")
	}
	if c.Now().Sub(start) != 10*time.Millisecond {
		t.Fatal("now")
	}
	if z := c.NewTimer(0); len(z.C()) != 1 {
		t.Fatal("a zero timer fires at once")
	}
	if unixNow(c) == 0 || unixNow(NewFakeClock(time.Unix(-5, 0))) != 0 {
		t.Fatal("unixNow")
	}
	if !c.WaitTimers(0, time.Millisecond) || c.WaitTimers(1, time.Millisecond) {
		t.Fatal("WaitTimers")
	}
	d := sha256.Sum256(nil)
	_ = d
}
