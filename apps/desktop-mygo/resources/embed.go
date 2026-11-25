// Package resources embeds the binary assets of the app that live next to the module's packaging files.
package resources

import _ "embed"

// RingtoneWAV is the bundled incoming-call ringtone (see sounds/README.md for provenance and licence).
//
//go:embed sounds/ringtone.wav
var RingtoneWAV []byte
