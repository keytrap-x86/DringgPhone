package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"

	"dringgphone/desktop/internal/core/present"
)

// Tray status glyphs drawn in code, as Rust `tray/icons.rs` did (no image assets: the old app had none, so nothing was
// copied into resources/tray): a disc or ring in the state colour with a shape that differs per state so colour is
// never the only carrier. With template=true the glyph is black on transparent (macOS tints it); the white detail of
// the failed/in-call glyphs becomes a cut-out.

func glyph(state present.TrayState, x, y float64) (inside, detail bool) {
	r := math.Sqrt(x*x + y*y)
	disc := r <= 0.82
	ring := func(in, out float64) bool { return r <= out && r >= in }
	switch state {
	case present.TrayAllRegistered:
		return disc, false
	case present.TrayConnecting:
		return ring(0.52, 0.82), false
	case present.TrayNoAccounts:
		return ring(0.66, 0.82), false
	case present.TraySomeFailed:
		return disc, disc && math.Abs(x) <= 0.48 && math.Abs(y) <= 0.13
	case present.TrayInCall:
		return disc, r <= 0.28
	}
	return r <= 0.6 || ring(0.78, 0.98), false // incoming
}

func stateColor(state present.TrayState) [3]uint8 {
	var tok present.ColorToken
	switch state {
	case present.TrayAllRegistered:
		tok = present.StateColor(present.StateOK)
	case present.TrayConnecting:
		tok = present.StateColor(present.StateWarn)
	case present.TraySomeFailed:
		tok = present.StateColor(present.StateError)
	case present.TrayNoAccounts:
		tok = present.StateColor(present.StateEnded)
	default:
		tok = present.StateColor(present.StateIncoming)
	}
	v := tok.Light
	return [3]uint8{uint8(v >> 16), uint8(v >> 8), uint8(v)}
}

func sampleCounts(state present.TrayState, size, px, py int) (cover, white int) {
	const ss = 4
	for sy := 0; sy < ss; sy++ {
		for sx := 0; sx < ss; sx++ {
			x := (float64(px*ss+sx)+0.5)/float64(size*ss)*2 - 1
			y := (float64(py*ss+sy)+0.5)/float64(size*ss)*2 - 1
			if in, det := glyph(state, x, y); in {
				cover++
				if det {
					white++
				}
			}
		}
	}
	return cover, white
}

// RGBA is the straight (not premultiplied) RGBA glyph, size*size*4 bytes, row-major (4x4 supersampling), as Rust
// `icons::rgba`.
func RGBA(state present.TrayState, size int) []byte {
	c := stateColor(state)
	out := make([]byte, 0, size*size*4)
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			cover, white := sampleCounts(state, size, px, py)
			w := 0.0
			if cover > 0 {
				w = float64(white) / float64(cover)
			}
			mix := func(ch uint8) uint8 { return uint8(math.Round(float64(ch)*(1-w) + 255*w)) }
			out = append(out, mix(c[0]), mix(c[1]), mix(c[2]), uint8(cover*255/16))
		}
	}
	return out
}

// Icon is the PNG of a state's glyph for MyGo (TrayOptions.Icon / Tray.SetIcon). With template=true it is black on
// transparent (macOS tints it) and the white detail is cut out.
func Icon(state present.TrayState, size int, template bool) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	if template {
		for py := 0; py < size; py++ {
			for px := 0; px < size; px++ {
				cover, white := sampleCounts(state, size, px, py)
				img.SetNRGBA(px, py, color.NRGBA{A: uint8((cover - white) * 255 / 16)})
			}
		}
	} else {
		px := RGBA(state, size)
		for i := 0; i < size*size; i++ {
			img.SetNRGBA(i%size, i/size, color.NRGBA{R: px[i*4], G: px[i*4+1], B: px[i*4+2], A: px[i*4+3]})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// ARGBBE is the glyph as ARGB32 in network byte order (StatusNotifierItem IconPixmap; Rust `argb_be`). MyGo takes a
// PNG, so the app does not use it; kept for the ported test and a possible native SNI layer.
func ARGBBE(state present.TrayState, size int) []byte {
	p := RGBA(state, size)
	out := make([]byte, 0, len(p))
	for i := 0; i < len(p); i += 4 {
		out = append(out, p[i+3], p[i], p[i+1], p[i+2])
	}
	return out
}
