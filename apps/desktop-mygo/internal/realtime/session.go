package realtime

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/platform"
	"dringgphone/desktop/internal/core/state"
)

// This file is the session half of lib.rs: the stored session document, its creation, the device name, the claims
// derived from the saved accounts, and the enrolment protocol (lib.rs:160-200, 254-300, 474-585).

// SessionKey returns the secret-store key of the session document (lib.rs SESSION_KEY, UUID
// d1607cf9-231c-4ed3-91b7-3f9de292ce11).
func SessionKey() domain.UUID {
	return domain.UUID{0xd1, 0x60, 0x7c, 0xf9, 0x23, 0x1c, 0x4e, 0xd3, 0x91, 0xb7, 0x3f, 0x9d, 0xe2, 0x92, 0xce, 0x11}
}

// b64 is base64::URL_SAFE_NO_PAD: URL alphabet, no padding, canonical trailing bits (Strict).
var b64 = base64.RawURLEncoding.Strict()

// b64Decode also refuses CR and LF, which Go's decoder silently skips and the Rust decoder rejects.
func b64Decode(s string) ([]byte, error) {
	if strings.ContainsAny(s, "\r\n") {
		return nil, errors.New("base64")
	}
	return b64.DecodeString(s)
}

// proofChallenge is the pending enrolment challenge: its id, our signature over it, and its expiry (unix seconds).
type proofChallenge struct {
	ID        string
	Signature domain.Secret
	Expires   uint64
}

// session is the secret document stored under SessionKey. It holds the enrolment private key, the bearer and the
// gateway passwords of the routes; those are domain.Secret and never leave the package except through
// encodeSessionDocument and the request writers. Formatting it prints a placeholder.
type session struct {
	key            domain.Secret // PKCS#8 DER of the P-256 key, base64url
	bearer         domain.Secret // "dpi_" + base64url(32 random bytes)
	clientNonce    string        // base64url(32 random bytes); sent to the service
	name           string
	installationID domain.Option[string]
	tenantID       domain.Option[string]
	challenge      domain.Option[proofChallenge]
	routes         []Route
}

// Format redacts the whole session (%v %+v %#v %s).
func (session) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "session{<redacted>}") }

// MarshalJSON redacts. The stored document is written by encodeSessionDocument only.
func (session) MarshalJSON() ([]byte, error) { return []byte(`"` + domain.RedactedText + `"`), nil }

// MarshalText redacts.
func (session) MarshalText() ([]byte, error) { return []byte(domain.RedactedText), nil }

func (s *session) clone() *session {
	c := *s
	c.routes = append([]Route(nil), s.routes...)
	return &c
}

// encodeSessionDocument is the ONE place where the secrets are written out: the JSON the secret store keeps. Field
// names and order are those of the Rust struct (serde derive): key, bearer, client_nonce, name, installation_id,
// tenant_id, challenge {id, signature, expires}, routes [{local_id, remote_id, proof, username, password}].
func encodeSessionDocument(s *session) []byte {
	w := newWriter().str("key", s.key.Reveal()).str("bearer", s.bearer.Reveal()).str("client_nonce", s.clientNonce).str("name", s.name)
	w.optStr("installation_id", s.installationID).optStr("tenant_id", s.tenantID)
	if c, ok := s.challenge.Get(); ok {
		w.raw("challenge", newWriter().str("id", c.ID).str("signature", c.Signature.Reveal()).u64("expires", c.Expires).bytes())
	} else {
		w.null("challenge")
	}
	routes := []byte{'['}
	for i, r := range s.routes {
		if i > 0 {
			routes = append(routes, ',')
		}
		routes = append(routes, newWriter().str("local_id", r.LocalID).str("remote_id", r.RemoteID).str("proof", r.Proof.Reveal()).
			str("username", r.Username).str("password", r.Password.Reveal()).bytes()...)
	}
	w.raw("routes", append(routes, ']'))
	return w.bytes()
}

// decodeSessionDocument reads the stored document (serde_json::from_str::<Session>: typed mode, duplicate keys are an
// error, unknown fields are ignored, `routes` may be missing but not null).
func decodeSessionDocument(raw string) (*session, error) {
	o, err := parseObject([]byte(raw), false)
	if err != nil {
		return nil, err
	}
	s := &session{
		key:         domain.NewSecret(o.str("key")),
		bearer:      domain.NewSecret(o.str("bearer")),
		clientNonce: o.str("client_nonce"),
		name:        o.str("name"),
	}
	s.installationID = o.optStr("installation_id")
	s.tenantID = o.optStr("tenant_id")
	if c, ok := o.optObject("challenge", false); ok {
		s.challenge = domain.Some(proofChallenge{ID: c.str("id"), Signature: domain.NewSecret(c.str("signature")), Expires: c.u64("expires")})
		if c.err() != nil {
			o.fail()
		}
	}
	if items, ok := o.optArray("routes"); ok {
		for _, it := range items {
			r, err := decodeRouteDocument(it)
			if err != nil {
				return nil, err
			}
			s.routes = append(s.routes, r)
		}
	}
	return s, o.err()
}

func decodeRouteDocument(raw []byte) (Route, error) {
	o, err := parseObject(raw, false)
	if err != nil {
		return Route{}, err
	}
	r := Route{LocalID: o.str("local_id"), RemoteID: o.str("remote_id"), Proof: domain.NewSecret(o.str("proof")), Username: o.str("username"), Password: domain.NewSecret(o.str("password"))}
	return r, o.err()
}

func routesEqual(a, b []Route) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].Equal(b[i]) {
			return false
		}
	}
	return true
}

// save writes the session document to the secret store. Any failure is the STORAGE message.
func save(secrets platform.SecretStore, s *session) error {
	doc := encodeSessionDocument(s)
	if err := secrets.SetPassword(domain.NewSecret(string(doc)), SessionKey()); err != nil {
		return ErrStorage
	}
	return nil
}

// loadOrCreate reads the stored session, or creates and stores a new one. A stored but unparsable document is an
// error (STORAGE): it is never overwritten.
func loadOrCreate(d *deps, secrets platform.SecretStore) (*session, error) {
	stored, err := secrets.Password(SessionKey())
	if err != nil {
		return nil, ErrStorage
	}
	if raw, ok := stored.Get(); ok {
		s, err := decodeSessionDocument(raw.Reveal())
		if err != nil {
			return nil, ErrStorage
		}
		return s, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, ErrStorage
	}
	random := make([]byte, 64)
	if _, err := io.ReadFull(d.random, random); err != nil {
		return nil, ErrStorage
	}
	s := &session{
		key:         domain.NewSecret(b64.EncodeToString(encodePKCS8(key))),
		bearer:      domain.NewSecret("dpi_" + b64.EncodeToString(random[:32])),
		clientNonce: b64.EncodeToString(random[32:]),
		name:        deviceName(d.lookupEnv, d.hostname, runtime.GOOS),
	}
	clear(random)
	if err := save(secrets, s); err != nil {
		return nil, err
	}
	return s, nil
}

// pkcs8Prefix is ring's PKCS#8 v1 template for an ECDSA P-256 key (ecPublicKey_p256_pkcs8_v1_template.der): the
// AlgorithmIdentifier id-ecPublicKey / prime256v1 and the ECPrivateKey header up to the 32-byte private scalar.
func pkcs8Prefix() []byte {
	return []byte{
		0x30, 0x81, 0x87, 0x02, 0x01, 0x00, 0x30, 0x13, 0x06, 0x07, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x02, 0x01,
		0x06, 0x08, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07, 0x04, 0x6d, 0x30, 0x6b, 0x02, 0x01, 0x01, 0x04, 0x20,
	}
}

// encodePKCS8 writes the key in exactly the 138-byte form ring generates and accepts (no curve parameters inside the
// ECPrivateKey, public key embedded), so an old Rust build can still read a session created here.
func encodePKCS8(k *ecdsa.PrivateKey) []byte {
	out := append([]byte(nil), pkcs8Prefix()...)
	out = append(out, k.D.FillBytes(make([]byte, 32))...)
	out = append(out, 0xa1, 0x44, 0x03, 0x42, 0x00)
	return append(out, publicPoint(k)...)
}

func publicPoint(k *ecdsa.PrivateKey) []byte {
	p := make([]byte, 65)
	p[0] = 4
	k.X.FillBytes(p[1:33])
	k.Y.FillBytes(p[33:])
	return p
}

// parsePKCS8 reads the stored key (ring's format, or any standard PKCS#8 P-256 key).
func parsePKCS8(der []byte) (*ecdsa.PrivateKey, error) {
	k, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	ek, ok := k.(*ecdsa.PrivateKey)
	if !ok || ek.Curve != elliptic.P256() {
		return nil, errors.New("not a P-256 key")
	}
	return ek, nil
}

// spkiPrefix is the fixed 26-byte DER header of a P-256 SubjectPublicKeyInfo; the 65-byte uncompressed point follows.
func spkiPrefix() []byte {
	return []byte{
		0x30, 0x59, 0x30, 0x13, 0x06, 0x07, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x02, 0x01, 0x06,
		0x08, 0x2a, 0x86, 0x48, 0xce, 0x3d, 0x03, 0x01, 0x07, 0x03, 0x42, 0x00,
	}
}

// deviceName is device_name(): COMPUTERNAME, else HOSTNAME, else the OS host name; when none yields a value, a
// generic name per OS. A variable that is set but empty counts as a value (the result is then "SIP account"). A value
// that is not valid UTF-8 counts as absent (std::env::var fails on it).
func deviceName(lookup func(string) (string, bool), hostname func() (string, error), goos string) string {
	host, ok := "", false
	for _, name := range []string{"COMPUTERNAME", "HOSTNAME"} {
		if v, found := lookup(name); found && utf8.ValidString(v) {
			host, ok = v, true
			break
		}
	}
	if !ok {
		if h, err := hostname(); err == nil && utf8.ValidString(h) {
			host, ok = h, true
		}
	}
	if !ok {
		switch goos {
		case "windows":
			host = "Windows PC"
		case "darwin":
			host = "Mac"
		default:
			host = "Computer"
		}
	}
	return boundedLabel(host)
}

// accountClaim is a local account's claim sent to the service: its id, its label and the proof of its credentials.
type accountClaim struct {
	ClientAccountID string
	Label           string
	Proof           domain.Secret
}

// Format redacts (the proof is derived from the password).
func (accountClaim) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "claim{<redacted>}") }

// MarshalJSON redacts; the request body is written by claimsBody.
func (accountClaim) MarshalJSON() ([]byte, error) {
	return []byte(`"` + domain.RedactedText + `"`), nil
}

// Equal compares every field, the proof by content (== would compare the hidden pointer).
func (c accountClaim) Equal(o accountClaim) bool {
	return c.ClientAccountID == o.ClientAccountID && c.Label == o.Label && c.Proof.Equal(o.Proof)
}

func claimsEqual(a, b []accountClaim) bool {
	return slices.EqualFunc(a, b, accountClaim.Equal)
}

func claimsBody(claims []accountClaim) []byte {
	items := []byte{'['}
	for i, c := range claims {
		if i > 0 {
			items = append(items, ',')
		}
		items = append(items, newWriter().str("client_account_id", c.ClientAccountID).str("label", c.Label).str("proof", c.Proof.Reveal()).bytes()...)
	}
	return newWriter().raw("accounts", append(items, ']')).bytes()
}

// claims is claims(): one claim per saved account that has a non-empty saved password; more than three accounts is an
// error; a secret-store failure is the STORAGE message.
func claims(st *state.AppState, secrets platform.SecretStore) ([]accountClaim, error) {
	if len(st.Profiles) > 3 {
		return nil, Error(MsgThreeAccounts)
	}
	result := []accountClaim{}
	for _, profile := range st.Profiles {
		pw, err := secrets.Password(profile.ID())
		if err != nil {
			return nil, ErrStorage
		}
		password, ok := pw.Get()
		if !ok || password.IsEmpty() {
			continue
		}
		proof, err := AccountProof(profile.Settings, password)
		if err != nil {
			return nil, err
		}
		result = append(result, accountClaim{ClientAccountID: profile.ID().String(), Label: boundedLabel(profile.Settings.Title()), Proof: domain.NewSecret(proof)})
	}
	return result, nil
}

// advertised is advertised(): the hosted account ids that are ready (engine running, network online, profile
// registered) and enabled (profile enabled), each once, in link order.
func advertised(links []Link, st *state.AppState) (ready, enabled []string) {
	ready, enabled = []string{}, []string{}
	for _, link := range links {
		var profile *state.AccountProfile
		for i := range st.Profiles {
			if p := st.Profiles[i]; p.ID().String() == link.ClientAccountID && p.Settings.Enabled {
				profile = &st.Profiles[i]
				break
			}
		}
		if profile == nil {
			continue
		}
		if !contains(enabled, link.ID) {
			enabled = append(enabled, link.ID)
		}
		if reg, ok := st.RegistrationOf(*profile).Get(); ok && st.Engine.Kind == state.EngineRunning &&
			st.Network == platform.NetworkOnline && reg.Registration == domain.RegistrationRegistered && !contains(ready, link.ID) {
			ready = append(ready, link.ID)
		}
	}
	return ready, enabled
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// enroll is enroll(): no-op when the session already holds valid installation and tenant ids; otherwise (re)uses an
// unexpired challenge or begins a new one (signing it), then completes it. Stores the session after each step.
//
// Wire: POST /v1/enrollment/begin {public_key, client_nonce, bearer_hash, installation_name} ->
// {challenge_id "dge_<32 hex>", nonce (base64url of 32 bytes), expires_at (now < t <= now+180)};
// the signed text is
//
//	"DRINGGPHONE-DEVICE-ENROLLMENT-V1\n" Origin "\n" challenge_id "\n" nonce "\n" sha256hex(SPKI) "\n" client_nonce "\n" sha256hex(bearer) "\n"
//
// signed with ECDSA P-256 / SHA-256, ASN.1 (DER) signature, base64url. POST /v1/enrollment/complete
// {challenge_id, signature} -> {installation_id "ins_<32 hex>", tenant_id "ten_<32 hex>"}.
func enroll(d *deps, h *httpClient, secrets platform.SecretStore, s *session) error {
	if id, ok := s.installationID.Get(); ok && opaque(id, "ins_") {
		if t, ok := s.tenantID.Get(); ok && opaque(t, "ten_") {
			return nil
		}
	}
	if c, ok := s.challenge.Get(); !ok || c.Expires <= unixNow(d.clock) {
		keyBytes, err := b64Decode(s.key.Reveal())
		if err != nil {
			return ErrStorage
		}
		key, err := parsePKCS8(keyBytes)
		if err != nil {
			return ErrStorage
		}
		spki := append(append([]byte(nil), spkiPrefix()...), publicPoint(key)...)
		bearerHash := sha256Hex([]byte(s.bearer.Reveal()))
		body := newWriter().str("public_key", b64.EncodeToString(spki)).str("client_nonce", s.clientNonce).
			str("bearer_hash", bearerHash).str("installation_name", s.name).bytes()
		raw, err := h.post(pathEnrollBegin, domain.None[domain.Secret](), body)
		if err != nil {
			return err
		}
		o, perr := parseObject(raw, true)
		if perr != nil {
			return ErrFailure
		}
		challengeID, nonce, expires := o.str("challenge_id"), o.str("nonce"), o.u64("expires_at")
		if o.err() != nil {
			return ErrFailure
		}
		nb, nerr := b64Decode(nonce)
		if !opaque(challengeID, "dge_") || nerr != nil || len(nb) != 32 || expires <= unixNow(d.clock) || expires > unixNow(d.clock)+180 {
			return ErrFailure
		}
		payload := "DRINGGPHONE-DEVICE-ENROLLMENT-V1\n" + Origin + "\n" + challengeID + "\n" + nonce + "\n" +
			sha256Hex(spki) + "\n" + s.clientNonce + "\n" + bearerHash + "\n"
		digest := sha256.Sum256([]byte(payload))
		sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
		if err != nil {
			return ErrStorage
		}
		s.challenge = domain.Some(proofChallenge{ID: challengeID, Signature: domain.NewSecret(b64.EncodeToString(sig)), Expires: expires})
		if err := save(secrets, s); err != nil {
			return err
		}
	}
	c, ok := s.challenge.Get()
	if !ok {
		return ErrStorage
	}
	body := newWriter().str("challenge_id", c.ID).str("signature", c.Signature.Reveal()).bytes()
	raw, err := h.post(pathEnrollComplete, domain.None[domain.Secret](), body)
	if err != nil {
		return err
	}
	o, perr := parseObject(raw, true)
	if perr != nil {
		return ErrFailure
	}
	installation, tenant := o.str("installation_id"), o.str("tenant_id")
	if o.err() != nil || !opaque(installation, "ins_") || !opaque(tenant, "ten_") {
		return ErrFailure
	}
	s.installationID = domain.Some(installation)
	s.tenantID = domain.Some(tenant)
	s.challenge = domain.None[proofChallenge]()
	return save(secrets, s)
}
