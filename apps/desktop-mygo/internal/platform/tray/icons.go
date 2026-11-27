package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"sync"

	"dringgphone/desktop/internal/core/present"
	"dringgphone/desktop/resources"
)

// Tray icons. The tray shows the app, not an abstract glyph:
//
//   - template (macOS menu bar): the handset silhouette of the brand mark as black on transparent (macOS tints it for
//     light and dark menu bars). The state is a small modifier of the handset, never a colour.
//   - not template (Windows, Linux): the app icon itself, downscaled; in the normal registered state it is
//     unmodified, any other state adds a small coloured badge at the bottom-right with a light border (Rust colours of
//     the old round glyphs, see stateColor).
//
// State table (the Rust glyph each replaces; the tooltip carries the state text as before):
//
//	state            Rust glyph               template (macOS)                  Windows / Linux
//	AllRegistered    green disc               plain handset                     app icon, no badge
//	Connecting       amber ring               handset + hollow ring top-right   amber ring badge
//	NoAccounts       thin grey ring           handset at reduced alpha          grey thin-ring badge
//	SomeFailed       red disc, white bar      handset struck by a slash         red disc, white bar badge
//	InCall           blue disc, white dot     handset + filled dot top-right    blue disc, white dot badge
//	Incoming         blue disc in blue ring   handset + dot inside a ring       blue dot inside a ring badge
//
// Images are rendered once per (state, size, template) and cached; callers get a copy.

// iconKey identifies a rendered icon.
type iconKey struct {
	state    present.TrayState
	size     int
	template bool
}

var iconCache sync.Map // iconKey -> []byte (PNG)

// Icon is the PNG of a state's icon for MyGo (TrayOptions.Icon / Tray.SetIcon), size x size pixels.
func Icon(state present.TrayState, size int, template bool) []byte {
	if size < 8 {
		size = 8
	}
	k := iconKey{state, size, template}
	if v, ok := iconCache.Load(k); ok {
		return append([]byte(nil), v.([]byte)...)
	}
	img := Render(state, size, template)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	v, _ := iconCache.LoadOrStore(k, buf.Bytes())
	return append([]byte(nil), v.([]byte)...)
}

// Render draws the icon of a state (see the package table). The result is straight (non-premultiplied) NRGBA.
func Render(state present.TrayState, size int, template bool) *image.NRGBA {
	if !slices.Contains(present.AllTrayStates(), state) {
		state = present.TrayNoAccounts // out of range: the neutral idle icon, as IconName does
	}
	if template {
		return renderTemplate(state, size)
	}
	return renderApp(state, size)
}

// ---- macOS template ----

// Template layout, in units of size/36 (the 36 px image is 18 pt at 2x): the handset fills the square minus a 2 unit
// padding on each side; badges sit in the empty top-right quarter of the handset.
const (
	tplPad     = 2.0
	tplDotC    = 27.5 // centre of the badge (x = tplDotC, y = 36 - tplDotC)
	tplSlash   = 1.55 // slash half width
	tplSlashGp = 1.7  // transparent gap on each side of the slash
)

func renderTemplate(state present.TrayState, size int) *image.NRGBA {
	u := float64(size) / 36
	h := handset()
	scale := (float64(size) - 2*tplPad*u) / (h.maxX - h.minX)
	off := pt{float64(size)/2 - scale*(h.minX+h.maxX)/2, float64(size)/2 - scale*(h.minY+h.maxY)/2}
	m := newMask(size)
	m.fillPoly(h.pts, scale, off)
	c := pt{tplDotC * u, (36 - tplDotC) * u}
	switch state {
	case present.TrayAllRegistered:
	case present.TrayConnecting:
		m.ring(c, 2.0*u, 4.3*u)
	case present.TraySomeFailed:
		a, b := pt{6 * u, 30 * u}, pt{30 * u, 6 * u}
		m.cut(a, b, (tplSlash+tplSlashGp)*u)
		m.addCapsule(a, b, tplSlash*u)
	case present.TrayInCall:
		m.addDisc(c, 4.3*u)
	case present.TrayIncoming:
		m.ring(c, 4.6*u, 6.3*u)
		m.addDisc(c, 2.8*u)
	default: // TrayNoAccounts and anything out of range: the idle, faded handset
		m.scaleAlpha(0.4)
	}
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for i, a := range m.a {
		img.SetNRGBA(i%size, i/size, color.NRGBA{A: uint8(math.Round(a * 255))})
	}
	return img
}

// ---- Windows / Linux: the app icon ----

var (
	appOnce sync.Once
	appImg  image.Image
)

func appIcon() image.Image {
	appOnce.Do(func() {
		img, err := png.Decode(bytes.NewReader(resources.AppIconPNG))
		if err != nil {
			panic(err) // a broken embedded asset; the tests catch it
		}
		appImg = img
	})
	return appImg
}

// AppIcon is the app icon downscaled to size x size (area averaging in premultiplied alpha: every source pixel
// counts, no ringing). Exported for the tests; the tray uses it through Render.
func AppIcon(size int) *image.NRGBA { return downscale(appIcon(), size) }

func downscale(src image.Image, size int) *image.NRGBA {
	b := src.Bounds()
	sw, sh := float64(b.Dx()), float64(b.Dy())
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	for dy := 0; dy < size; dy++ {
		y0, y1 := float64(dy)*sh/float64(size), float64(dy+1)*sh/float64(size)
		for dx := 0; dx < size; dx++ {
			x0, x1 := float64(dx)*sw/float64(size), float64(dx+1)*sw/float64(size)
			var r, g, bl, a, wsum float64
			for sy := int(y0); float64(sy) < y1 && sy < b.Dy(); sy++ {
				wy := math.Min(y1, float64(sy+1)) - math.Max(y0, float64(sy))
				for sx := int(x0); float64(sx) < x1 && sx < b.Dx(); sx++ {
					w := wy * (math.Min(x1, float64(sx+1)) - math.Max(x0, float64(sx)))
					pr, pg, pb, pa := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA() // premultiplied, 16 bit
					r, g, bl, a, wsum = r+w*float64(pr), g+w*float64(pg), bl+w*float64(pb), a+w*float64(pa), wsum+w
				}
			}
			if a == 0 || wsum == 0 {
				continue
			}
			to8 := func(v float64) uint8 { return uint8(math.Min(255, math.Round(v/a*255))) } // un-premultiply
			out.SetNRGBA(dx, dy, color.NRGBA{to8(r), to8(g), to8(bl), uint8(math.Round(a / wsum / 65535 * 255))})
		}
	}
	return out
}

func stateColor(state present.TrayState) color.NRGBA {
	var tok present.ColorToken
	switch state {
	case present.TrayConnecting:
		tok = present.StateColor(present.StateWarn)
	case present.TraySomeFailed:
		tok = present.StateColor(present.StateError)
	case present.TrayInCall, present.TrayIncoming:
		tok = present.StateColor(present.StateIncoming)
	case present.TrayAllRegistered:
		tok = present.StateColor(present.StateOK)
	default:
		tok = present.StateColor(present.StateEnded)
	}
	v := tok.Light
	return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

// badgeBorder is the light 1 px edge that separates a badge from dark and light taskbars alike.
var badgeBorder = color.NRGBA{250, 250, 250, 255}

// Badge geometry in units of size/32: outer radius (border included) 7, so the badge fills the bottom-right corner
// touching both edges.
const badgeOuter = 7.0

// BadgeCentre is the badge centre for an icon of this size (bottom-right; the badge stays inside the image).
func BadgeCentre(size int) (cx, cy, outer float64) {
	u := float64(size) / 32
	return float64(size) - badgeOuter*u, float64(size) - badgeOuter*u, badgeOuter * u
}

func renderApp(state present.TrayState, size int) *image.NRGBA {
	img := AppIcon(size)
	if state == present.TrayAllRegistered {
		return img // "use the icon directly"
	}
	u := float64(size) / 32
	cx, cy, outer := BadgeCentre(size)
	col := stateColor(state)
	light := badgeBorder
	// paint is the badge colour and coverage at a point (coverage 0 outside the badge).
	type px = struct {
		c color.NRGBA
		a float64
	}
	paint := func(x, y float64) px {
		dx, dy := x-cx, y-cy
		d := math.Hypot(dx, dy)
		edge := cover(d - outer)
		if edge == 0 {
			return px{}
		}
		fill := light
		inner := 6.0 * u // colour radius inside the 1 unit border
		switch state {
		case present.TrayConnecting:
			if d <= inner && d >= 3.2*u {
				fill = col
			}
		case present.TrayNoAccounts:
			if d <= inner && d >= 4.2*u {
				fill = col
			}
		case present.TraySomeFailed:
			fill = col
			if math.Abs(dx) <= 3.5*u && math.Abs(dy) <= 1.0*u {
				fill = light
			}
			if d > inner {
				fill = light
			}
		case present.TrayInCall:
			fill = col
			if d <= 2.1*u || d > inner {
				fill = light
			}
		case present.TrayIncoming:
			if d <= 2.6*u || (d >= 4.3*u && d <= inner) {
				fill = col
			}
		}
		return px{fill, edge}
	}
	out := image.NewNRGBA(img.Bounds())
	copy(out.Pix, img.Pix)
	const ss = 4
	for py := 0; py < size; py++ {
		for pxl := 0; pxl < size; pxl++ {
			if math.Hypot(float64(pxl)+0.5-cx, float64(py)+0.5-cy) > outer+1.5 {
				continue
			}
			var r, g, b, a float64 // supersampled, premultiplied
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					p := paint(float64(pxl)+(float64(sx)+0.5)/ss, float64(py)+(float64(sy)+0.5)/ss)
					r, g, b, a = r+p.a*float64(p.c.R), g+p.a*float64(p.c.G), b+p.a*float64(p.c.B), a+p.a
				}
			}
			a /= ss * ss
			r, g, b = r/(ss*ss), g/(ss*ss), b/(ss*ss) // premultiplied badge (colour * coverage)
			if a == 0 {
				continue
			}
			o := out.NRGBAAt(pxl, py)
			oa := float64(o.A) / 255
			ra := a + oa*(1-a)
			mix := func(badgePremul float64, below uint8) uint8 {
				return uint8(math.Round((badgePremul + float64(below)*oa*(1-a)) / ra))
			}
			out.SetNRGBA(pxl, py, color.NRGBA{mix(r, o.R), mix(g, o.G), mix(b, o.B), uint8(math.Round(ra * 255))})
		}
	}
	return out
}
