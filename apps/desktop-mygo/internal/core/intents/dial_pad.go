package intents

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/contacts"
	"dringgphone/desktop/internal/core/domain"
	"dringgphone/desktop/internal/core/i18n"
	"dringgphone/desktop/internal/core/state"
)

// PadMode is what the pad keys do while a call is on the speaker: send tones to it, or build the number of a second
// call.
type PadMode int

// PadMode values.
const (
	PadTones PadMode = iota
	PadDial
)

// DialPadModel is the state and actions of the Dial screen. All rules are in the Rules seam; this wires them to the
// store. Not safe for concurrent use: the caller serialises (like Rust's `&mut self`). Methods that take the store
// may block on the engine (Press while a call is on the speaker, Call).
type DialPadModel struct {
	// Text is the dial field.
	Text string
	// SelectedProfile is the chosen account (profile id); falls back to the first registered one.
	SelectedProfile domain.Option[domain.UUID]
	PadMode         PadMode
	rules           Rules
	loc             i18n.Localizer
	err             domain.Option[domain.PresentableError]
	placing         bool
	// sentTones are the DTMF digits sent during the current call (display only).
	sentTones        string
	suppressNextZero bool
}

// NewDialPadModel builds the model; the rules and the language are the store's.
func NewDialPadModel(store *Store) *DialPadModel {
	return &DialPadModel{rules: store.cfg.Rules, loc: store.cfg.Loc}
}

// Error is the inline error of the last Call.
func (m *DialPadModel) Error() domain.Option[domain.PresentableError] { return m.err }

// SentTones are the DTMF digits sent during the current call (display only).
func (m *DialPadModel) SentTones() string { return m.sentTones }

// Placing is true while a call is being placed.
func (m *DialPadModel) Placing() bool { return m.placing }

// Dialable are the registered profiles.
func (m *DialPadModel) Dialable(s *state.AppState) []state.AccountProfile {
	return s.DialableProfiles()
}

// EffectiveProfile is the account a call would use now: the selected one when dialable, else the first dialable.
func (m *DialPadModel) EffectiveProfile(s *state.AppState) domain.Option[state.AccountProfile] {
	d := s.DialableProfiles()
	for _, p := range d {
		if m.SelectedProfile == domain.Some(p.ID()) {
			return domain.Some(p)
		}
	}
	if len(d) > 0 {
		return domain.Some(d[0])
	}
	return domain.None[state.AccountProfile]()
}

// ShowsAccountSelector is true with several registered accounts.
func (m *DialPadModel) ShowsAccountSelector(s *state.AppState) bool {
	return len(s.DialableProfiles()) > 1
}

// PadSendsTones: pad keys send tones now (a call is on the speaker and the user did not choose to dial a new number).
func (m *DialPadModel) PadSendsTones(s *state.AppState) bool {
	return m.rules.DTMFTarget(s.AudioFocusCall()).IsSome() && m.PadMode == PadTones
}

// DisabledReason is why the Call button is disabled, absent when a call can be placed.
func (m *DialPadModel) DisabledReason(s *state.AppState) domain.Option[string] {
	return m.rules.CallDisabledReason(m.loc, s.Engine, len(s.Profiles) > 0, len(s.DialableProfiles()) > 0, m.Text, m.placing, len(s.LiveCalls()))
}

// TextChanged: the field changed (typed or pasted). A paste is sanitised; the error is cleared.
func (m *DialPadModel) TextChanged(old, new string) {
	m.Text = m.rules.SanitiseChange(old, new)
	m.err = domain.None[domain.PresentableError]()
}

// Press is a pad key press: DTMF to the focused call while one is connected (the failure is shown by the global
// banner), otherwise appended to the field. Blocks on the engine when it sends a tone.
func (m *DialPadModel) Press(store *Store, key rune) {
	if key == '0' && m.suppressNextZero {
		m.suppressNextZero = false
		return
	}
	s := store.State()
	if m.PadSendsTones(s) {
		if !m.rules.IsDTMFCharacter(key) {
			return
		}
		m.sentTones += string(key)
		_ = store.SendDTMF(string(key)) // a failure is shown by the global banner
		return
	}
	m.sentTones = ""
	m.Text += string(key)
	m.err = domain.None[domain.PresentableError]()
}

// LongPressZero: long-press on 0 yields "+" (field only; "+" is not a DTMF character). The release of the key that
// follows must not type "0": the GUI calls ClearZeroSuppression about a second later in case the release never
// arrives.
func (m *DialPadModel) LongPressZero(store *Store) {
	m.suppressNextZero = true
	if m.PadSendsTones(store.State()) {
		return
	}
	m.Text += "+"
}

// ClearZeroSuppression: the key release never arrived.
func (m *DialPadModel) ClearZeroSuppression() { m.suppressNextZero = false }

// Backspace removes the last character (one Unicode scalar).
func (m *DialPadModel) Backspace() {
	if m.Text == "" {
		return
	}
	_, n := utf8.DecodeLastRuneInString(m.Text)
	m.Text = m.Text[:len(m.Text)-n]
}

// Clear empties the text and the error (it does not reset the selected account).
func (m *DialPadModel) Clear() {
	m.Text = ""
	m.err = domain.None[domain.PresentableError]()
}

// Call places the call. The core validates the destination; its error is shown inline (Error), not as a banner.
// Returns the new call id on success (the field is cleared; the GUI switches to the Calls view). Blocks on the
// engine.
func (m *DialPadModel) Call(store *Store) domain.Option[domain.CallID] {
	s := store.State()
	if m.DisabledReason(s).IsSome() {
		return domain.None[domain.CallID]()
	}
	prof, ok := m.EffectiveProfile(s).Get()
	if !ok {
		return domain.None[domain.CallID]()
	}
	account, ok := prof.EngineID.Get()
	if !ok {
		return domain.None[domain.CallID]()
	}
	dest := m.rules.Destination(m.Text)
	m.placing = true
	m.err = domain.None[domain.PresentableError]()
	id, err := store.PlaceCallOn(account, dest)
	m.placing = false
	if err != nil {
		p, _ := Presentable(err)
		m.err = domain.Some(p)
		return domain.None[domain.CallID]()
	}
	m.Text = ""
	m.sentTones = ""
	return domain.Some(id)
}

// TransferContact is one person in the transfer sheet's contact picker. The address book stores one number per entry,
// so entries that share a name (ignoring case and surrounding spaces) are shown as one person with several numbers to
// choose from. Same rule as `TransferContact` in the Apple apps.
type TransferContact struct {
	// ID is the first entry's id: stable while the book is unchanged.
	ID   contacts.Uuid
	Name string
	// Numbers are the person's entries, in address-book order. Never empty.
	Numbers []contacts.Contact
}

// Equal is structural equality (Rust derived PartialEq).
func (p TransferContact) Equal(o TransferContact) bool {
	if p.ID != o.ID || p.Name != o.Name || len(p.Numbers) != len(o.Numbers) {
		return false
	}
	for i := range p.Numbers {
		if p.Numbers[i] != o.Numbers[i] {
			return false
		}
	}
	return true
}

// NeedsNumberChoice is true when the person has several numbers.
func (p TransferContact) NeedsNumberChoice() bool { return len(p.Numbers) > 1 }

func transferKey(name string) string { return rustToLower(strings.TrimSpace(name)) }

// GroupTransferContacts groups matches (a search result) by name, keeping at most limit people. A person appears when
// any of their entries matches, with every number book holds for them, so the choice is never silently narrowed by the
// search text. One pass over each list: the book may hold 10,000 entries and this runs on the intent queue. Pass
// math.MaxInt for "no limit".
func GroupTransferContacts(matches, book []contacts.Contact, limit int) []TransferContact {
	var order []string
	seen := map[string]struct{}{}
	for _, c := range matches {
		if len(order) == limit {
			break
		}
		key := transferKey(c.Name)
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			order = append(order, key)
		}
	}
	numbers := map[string][]contacts.Contact{}
	for _, c := range book {
		key := transferKey(c.Name)
		if _, ok := seen[key]; ok {
			numbers[key] = append(numbers[key], c)
		}
	}
	var out []TransferContact
	for _, key := range order {
		ns, ok := numbers[key]
		delete(numbers, key)
		if !ok || len(ns) == 0 {
			continue
		}
		out = append(out, TransferContact{ID: ns[0].ID, Name: ns[0].Name, Numbers: ns})
	}
	return out
}

// firstLine is Rust `str::lines().next().unwrap_or("")`.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSuffix(s, "\r")
}

// TransferNumberLabel is "602" or "602 · Mobile": the first line of the entry's notes tells two numbers of one person
// apart.
func TransferNumberLabel(rules Rules, entry contacts.Contact) string {
	note := rules.Sanitize(firstLine(entry.Notes), 40)
	address := rules.Sanitize(entry.Address, 160)
	if note == "" {
		return address
	}
	return address + " · " + note
}

// Label is the picker row: "Bob · 602", or "Alice · 2 numbers" when a number must be chosen.
func (p TransferContact) Label(loc i18n.Localizer, rules Rules) string {
	name := rules.Sanitize(p.Name, 120)
	if p.NeedsNumberChoice() {
		return loc.Tn(i18n.TransferContactNumbers, uint64(len(p.Numbers)), i18n.A("name", name))
	}
	return name + " · " + TransferNumberLabel(rules, p.Numbers[0])
}

// TransferSheetModel is the state of the transfer sheet: a typed destination or a picked contact (the blind or
// supervised choice is the view's, which routes the destination to Store.Transfer or the supervisor). The destination
// follows the dial field's input rules; the core validates it and its error is shown inline in the sheet. Not safe for
// concurrent use; Submit blocks on the engine.
type TransferSheetModel struct {
	Call       domain.CallID
	RemoteName string
	// Destination is the destination field.
	Destination string
	// SelectedContact is the picked person, nil while the destination is typed by hand.
	SelectedContact *TransferContact
	// SelectedNumber is the entry of SelectedContact whose number is the destination. Absent until chosen when there
	// are several.
	SelectedNumber domain.Option[contacts.Uuid]
	rules          Rules
	loc            i18n.Localizer
	err            domain.Option[domain.PresentableError]
	submitting     bool
}

// NewTransferSheetModel builds the sheet for call; remoteName is sanitised (default limit).
func NewTransferSheetModel(store *Store, call domain.CallID, remoteName string) *TransferSheetModel {
	return &TransferSheetModel{
		Call:       call,
		RemoteName: store.cfg.Rules.SanitizeDefault(remoteName),
		rules:      store.cfg.Rules,
		loc:        store.cfg.Loc,
	}
}

// Error is the inline error of the last Submit.
func (m *TransferSheetModel) Error() domain.Option[domain.PresentableError] { return m.err }

// SelectContact picks a person. One number becomes the destination at once; with several the destination stays empty
// until SelectNumber.
func (m *TransferSheetModel) SelectContact(person TransferContact) {
	if len(person.Numbers) == 0 || (m.SelectedContact != nil && m.SelectedContact.Equal(person)) {
		return
	}
	m.err = domain.None[domain.PresentableError]()
	if person.NeedsNumberChoice() {
		m.SelectedNumber = domain.None[contacts.Uuid]()
		m.Destination = ""
	} else {
		m.SelectedNumber = domain.Some(person.Numbers[0].ID)
		m.Destination = person.Numbers[0].Address
	}
	m.SelectedContact = &person
}

// SelectNumber chooses which number of the picked person to transfer to. An id of another person is ignored.
func (m *TransferSheetModel) SelectNumber(id contacts.Uuid) {
	if m.SelectedContact == nil {
		return
	}
	for _, c := range m.SelectedContact.Numbers {
		if c.ID == id {
			m.Destination = c.Address
			m.SelectedNumber = domain.Some(id)
			m.err = domain.None[domain.PresentableError]()
			return
		}
	}
}

// ClearContact goes back to a typed destination.
func (m *TransferSheetModel) ClearContact() {
	if m.SelectedContact != nil {
		m.SelectedContact = nil
		m.SelectedNumber = domain.None[contacts.Uuid]()
		m.Destination = ""
		m.err = domain.None[domain.PresentableError]()
	}
}

func (m *TransferSheetModel) selectedAddress() domain.Option[string] {
	if m.SelectedContact == nil {
		return domain.None[string]()
	}
	for _, c := range m.SelectedContact.Numbers {
		if m.SelectedNumber == domain.Some(c.ID) {
			return domain.Some(c.Address)
		}
	}
	return domain.None[string]()
}

// DisabledReason is why Transfer is disabled, absent when it can be submitted.
func (m *TransferSheetModel) DisabledReason(s *state.AppState) domain.Option[string] {
	call, ok := s.Calls[m.Call]
	if !ok || call.State != domain.CallActive {
		return domain.Some(m.loc.T(i18n.CallNoLongerActive))
	}
	if !m.rules.CanStartTransfer(call.Transfer) {
		return domain.Some(m.loc.T(i18n.TransferAlreadyInProgress))
	}
	if m.rules.Destination(m.Destination) == "" {
		awaiting := m.SelectedContact != nil && m.SelectedContact.NeedsNumberChoice() && m.SelectedNumber.IsNone()
		if awaiting {
			return domain.Some(m.loc.T(i18n.ChooseTransferNumber))
		}
		return domain.Some(m.loc.T(i18n.EnterNumberOrAddress))
	}
	if m.submitting {
		return domain.Some(m.loc.T(i18n.Transferring))
	}
	return domain.None[string]()
}

// DestinationChanged: the destination field changed. A picked contact's address is kept exactly as saved; anything
// else is the user typing or pasting, which ends the contact selection.
func (m *TransferSheetModel) DestinationChanged(old, new string) {
	if m.SelectedContact != nil {
		if new == m.selectedAddress().UnwrapOr("") {
			m.err = domain.None[domain.PresentableError]()
			return
		}
		m.SelectedContact = nil
		m.SelectedNumber = domain.None[contacts.Uuid]()
	}
	m.Destination = m.rules.SanitiseChange(old, new)
	m.err = domain.None[domain.PresentableError]()
}

// Submit asks the core to transfer. True when it accepted the request (the sheet closes; progress shows on the call).
// The core's error (bad destination, wrong state) stays in Error. Blocks on the engine.
func (m *TransferSheetModel) Submit(store *Store) bool {
	if m.DisabledReason(store.State()).IsSome() {
		return false
	}
	m.submitting = true
	m.err = domain.None[domain.PresentableError]()
	err := store.Transfer(m.Call, m.rules.Destination(m.Destination))
	m.submitting = false
	if err != nil {
		p, _ := Presentable(err)
		m.err = domain.Some(p)
		return false
	}
	return true
}

// ---- Rust str::to_lowercase (the contacts package keeps its copy private) ----

func isCased(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r) ||
		unicode.Is(unicode.Other_Lowercase, r) || unicode.Is(unicode.Other_Uppercase, r)
}

func isCaseIgnorable(r rune) bool {
	if unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk) {
		return true
	}
	switch r {
	case '\'', '.', ':', 0xB7, 0x387, 0x55F, 0x5F4, 0x2018, 0x2019, 0x2024, 0x2027, 0xFE13, 0xFE52, 0xFE55, 0xFF07, 0xFF0E, 0xFF1A:
		return true
	}
	return false
}

// rustToLower is Rust's str::to_lowercase: per-character lowercase plus U+0130 and the final sigma rule. It is a copy
// of the private helper of package contacts (same behaviour); to be replaced by an exported one.
func rustToLower(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i, r := range s {
		switch r {
		case 0x130:
			b.WriteString("i̇")
		case 0x3A3:
			if isFinalSigma(s, i) {
				b.WriteRune(0x3C2)
			} else {
				b.WriteRune(0x3C3)
			}
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func isFinalSigma(s string, at int) bool {
	before := false
	for i := at; i > 0; {
		r, n := utf8.DecodeLastRuneInString(s[:i])
		i -= n
		if isCaseIgnorable(r) {
			continue
		}
		before = isCased(r)
		break
	}
	if !before {
		return false
	}
	for i := at + 2; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		i += n
		if isCaseIgnorable(r) {
			continue
		}
		return !isCased(r)
	}
	return true
}
