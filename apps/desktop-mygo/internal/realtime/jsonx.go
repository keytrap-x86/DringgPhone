package realtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"unicode/utf8"

	"dringgphone/desktop/internal/core/domain"
)

// This file holds the two JSON helpers the package needs to be wire-faithful to serde_json:
//
//   - object: a strict decoder. encoding/json is too lenient for the Rust types (case-insensitive keys, silent
//     unknown fields, missing fields, null for non-Option fields, duplicate keys, invalid UTF-8 replaced).
//   - writer: an ordered encoder with serde_json's exact string escaping (no HTML escaping, no   escaping).

var errJSON = errors.New("invalid json")

// object is one decoded JSON object. Field accessors record the first error; the caller checks err() once.
type object struct {
	fields map[string]json.RawMessage
	used   map[string]bool
	failed error
}

// parseObject decodes data as exactly one JSON object. Rust distinguishes two ways of reading the same bytes:
//
//	typed (serde_json::from_slice / from_str into a struct): a duplicate key is an error.
//	value (from_slice::<Value> then from_value): the last duplicate wins.
//
// lastWins selects the second. Invalid UTF-8 and trailing data are errors in both.
func parseObject(data []byte, lastWins bool) (*object, error) {
	if !utf8.Valid(data) {
		return nil, errJSON
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, errJSON
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, errJSON
	}
	o := &object{fields: map[string]json.RawMessage{}, used: map[string]bool{}}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, errJSON
		}
		key, ok := kt.(string)
		if !ok {
			return nil, errJSON
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, errJSON
		}
		if _, dup := o.fields[key]; dup && !lastWins {
			return nil, errJSON
		}
		o.fields[key] = bytes.TrimSpace(raw)
	}
	if _, err := dec.Token(); err != nil { // the closing brace
		return nil, errJSON
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errJSON
	}
	return o, nil
}

func (o *object) fail() { o.failed = errJSON }

func (o *object) err() error { return o.failed }

// raw returns the field and whether it is present and not null.
func (o *object) raw(key string) (json.RawMessage, bool) {
	o.used[key] = true
	r, ok := o.fields[key]
	if !ok || bytes.Equal(r, []byte("null")) {
		return nil, false
	}
	return r, true
}

// required string.
func (o *object) str(key string) string {
	r, ok := o.raw(key)
	if !ok {
		o.fail()
		return ""
	}
	s, ok := decodeString(r)
	if !ok {
		o.fail()
	}
	return s
}

// optional string: a missing key or null is absent (serde Option<String>); any other type is an error.
func (o *object) optStr(key string) domain.Option[string] {
	r, ok := o.raw(key)
	if !ok {
		return domain.None[string]()
	}
	s, ok := decodeString(r)
	if !ok {
		o.fail()
		return domain.None[string]()
	}
	return domain.Some(s)
}

func decodeString(r json.RawMessage) (string, bool) {
	if len(r) == 0 || r[0] != '"' {
		return "", false
	}
	var s string
	if json.Unmarshal(r, &s) != nil {
		return "", false
	}
	return s, true
}

// required u64: a JSON integer literal only (serde_json rejects floats, exponents, signs and strings for u64).
func (o *object) u64(key string) uint64 {
	r, ok := o.raw(key)
	if !ok {
		o.fail()
		return 0
	}
	v, ok := decodeU64(r)
	if !ok {
		o.fail()
	}
	return v
}

func decodeU64(r json.RawMessage) (uint64, bool) {
	if len(r) == 0 || r[0] < '0' || r[0] > '9' {
		return 0, false
	}
	v, err := strconv.ParseUint(string(r), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// required bool.
func (o *object) boolean(key string) bool {
	r, ok := o.raw(key)
	if !ok {
		o.fail()
		return false
	}
	switch string(r) {
	case "true":
		return true
	case "false":
		return false
	}
	o.fail()
	return false
}

// array returns the elements of a required array (null and a missing key are errors).
func (o *object) array(key string) []json.RawMessage {
	r, ok := o.raw(key)
	if !ok {
		o.fail()
		return nil
	}
	return decodeArray(r, o)
}

// optArray: a missing key gives (nil, false) with no error (serde default); null and a non-array are errors.
func (o *object) optArray(key string) ([]json.RawMessage, bool) {
	o.used[key] = true
	r, ok := o.fields[key]
	if !ok {
		return nil, false
	}
	if bytes.Equal(r, []byte("null")) {
		o.fail()
		return nil, false
	}
	return decodeArray(r, o), true
}

func decodeArray(r json.RawMessage, o *object) []json.RawMessage {
	if len(r) == 0 || r[0] != '[' {
		o.fail()
		return nil
	}
	var items []json.RawMessage
	if json.Unmarshal(r, &items) != nil {
		o.fail()
		return nil
	}
	return items
}

// optObject: a missing key or null is absent; a non-object is an error.
func (o *object) optObject(key string, lastWins bool) (*object, bool) {
	r, ok := o.raw(key)
	if !ok {
		return nil, false
	}
	sub, err := parseObject(r, lastWins)
	if err != nil {
		o.fail()
		return nil, false
	}
	return sub, true
}

// denyUnknown fails when the object has a key no accessor asked for (#[serde(deny_unknown_fields)]).
func (o *object) denyUnknown() {
	for k := range o.fields {
		if !o.used[k] {
			o.fail()
			return
		}
	}
}

// ---- ordered writer (serde_json compact output) ----

// writer builds one JSON object with keys in call order.
type writer struct {
	b []byte
	n int
}

func newWriter() *writer { return &writer{b: []byte{'{'}} }

func (w *writer) key(k string) {
	if w.n > 0 {
		w.b = append(w.b, ',')
	}
	w.n++
	w.b = appendJSONString(w.b, k)
	w.b = append(w.b, ':')
}

func (w *writer) str(k, v string) *writer {
	w.key(k)
	w.b = appendJSONString(w.b, v)
	return w
}

func (w *writer) raw(k string, v []byte) *writer {
	w.key(k)
	w.b = append(w.b, v...)
	return w
}

func (w *writer) u64(k string, v uint64) *writer {
	w.key(k)
	w.b = strconv.AppendUint(w.b, v, 10)
	return w
}

func (w *writer) null(k string) *writer {
	w.key(k)
	w.b = append(w.b, "null"...)
	return w
}

func (w *writer) optStr(k string, v domain.Option[string]) *writer {
	if s, ok := v.Get(); ok {
		return w.str(k, s)
	}
	return w.null(k)
}

func (w *writer) bytes() []byte { return append(w.b, '}') }

// stringList is a JSON array of strings; a nil slice is still "[]" (Rust Vec).
func stringList(items []string) []byte {
	b := []byte{'['}
	for i, s := range items {
		if i > 0 {
			b = append(b, ',')
		}
		b = appendJSONString(b, s)
	}
	return append(b, ']')
}

const hexDigits = "0123456789abcdef"

// appendJSONString writes s as serde_json does: quotes, backslash and control characters below 0x20 are escaped
// (\b \f \n \r \t, otherwise \u00xx in lower case); everything else, DEL, U+2028 and non-ASCII included, is written
// as is. s must be valid UTF-8 (Rust strings always are).
func appendJSONString(b []byte, s string) []byte {
	b = append(b, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"':
			b = append(b, '\\', '"')
		case c == '\\':
			b = append(b, '\\', '\\')
		case c == '\b':
			b = append(b, '\\', 'b')
		case c == '\f':
			b = append(b, '\\', 'f')
		case c == '\n':
			b = append(b, '\\', 'n')
		case c == '\r':
			b = append(b, '\\', 'r')
		case c == '\t':
			b = append(b, '\\', 't')
		case c < 0x20:
			b = append(b, '\\', 'u', '0', '0', hexDigits[c>>4], hexDigits[c&0xf])
		default:
			b = append(b, c)
		}
	}
	return append(b, '"')
}
