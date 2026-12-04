// Package resources embeds the binary assets of the app that live next to the module's packaging files.
package resources

import "embed"

// RingtoneWAV is the bundled incoming-call ringtone (see sounds/README.md for provenance and licence).
//
//go:embed sounds/ringtone.wav
var RingtoneWAV []byte

// AppIconPNG is the application icon (1024 px, RGBA); the tray shows it downscaled on Windows and Linux.
//
//go:embed icon.png
var AppIconPNG []byte

//go:embed sounds/keytones/dtmf-*.mp3
var keyTones embed.FS

// KeyTones are the bundled dial-key tones by key (0-9, "*", "#"), as encoded MP3 files (see sounds/README.md for
// provenance and licence). A new map each call; the byte slices are the embedded data and must not be written.
func KeyTones() map[rune][]byte {
	names := map[rune]string{'*': "star", '#': "hash"}
	for r := '0'; r <= '9'; r++ {
		names[r] = string(r)
	}
	out := make(map[rune][]byte, len(names))
	for r, n := range names {
		if b, err := keyTones.ReadFile("sounds/keytones/dtmf-" + n + ".mp3"); err == nil {
			out[r] = b
		}
	}
	return out
}
