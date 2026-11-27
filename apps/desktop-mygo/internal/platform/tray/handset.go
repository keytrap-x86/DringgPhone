package tray

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"dringgphone/desktop/design"
)

// The handset silhouette of the tray comes from the brand mark (design/brand/mark.svg, the same path the in-app badge
// draws), parsed once and rasterised here with exact horizontal coverage and 16 sub-scanlines: the platform layer
// must not import the UI kit, and a tray image has to be an exact pixel grid, not an SVG.

type pt struct{ x, y float64 }

// handsetPoly is the flattened outline of the handset in mark units (a single closed contour) and its bounding box.
type handsetPoly struct {
	pts                    []pt
	minX, minY, maxX, maxY float64
}

var (
	handsetOnce sync.Once
	handsetVal  handsetPoly
)

var pathDataRE = regexp.MustCompile(`\sd="([^"]+)"`)

// handset returns the parsed handset; it panics on a broken embedded asset (a build defect the tests catch).
func handset() handsetPoly {
	handsetOnce.Do(func() {
		svg, err := design.Assets.ReadFile("brand/mark.svg")
		if err != nil {
			panic(err)
		}
		m := pathDataRE.FindSubmatch(svg)
		if m == nil {
			panic("tray: brand/mark.svg has no path")
		}
		handsetVal = flattenPath(string(m[1]))
	})
	return handsetVal
}

// flattenPath handles the absolute commands M H V L C Z, which is all the mark uses; anything else panics.
func flattenPath(d string) handsetPoly {
	f := strings.Fields(strings.NewReplacer(",", " ", "M", " M ", "H", " H ", "V", " V ", "L", " L ", "C", " C ", "Z", " Z ").Replace(d))
	num := func(i int) float64 {
		v, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			panic("tray: bad path number " + f[i])
		}
		return v
	}
	var out []pt
	cur := pt{}
	for i := 0; i < len(f); {
		switch f[i] {
		case "M", "L":
			cur = pt{num(i + 1), num(i + 2)}
			out = append(out, cur)
			i += 3
		case "H":
			cur.x = num(i + 1)
			out = append(out, cur)
			i += 2
		case "V":
			cur.y = num(i + 1)
			out = append(out, cur)
			i += 2
		case "C":
			p1, p2, p3 := pt{num(i + 1), num(i + 2)}, pt{num(i + 3), num(i + 4)}, pt{num(i + 5), num(i + 6)}
			const n = 24
			for k := 1; k <= n; k++ {
				t := float64(k) / n
				u := 1 - t
				out = append(out, pt{
					u*u*u*cur.x + 3*u*u*t*p1.x + 3*u*t*t*p2.x + t*t*t*p3.x,
					u*u*u*cur.y + 3*u*u*t*p1.y + 3*u*t*t*p2.y + t*t*t*p3.y,
				})
			}
			cur = p3
			i += 7
		case "Z":
			i++
		default:
			panic("tray: unsupported path command " + f[i])
		}
	}
	h := handsetPoly{pts: out, minX: math.Inf(1), minY: math.Inf(1), maxX: math.Inf(-1), maxY: math.Inf(-1)}
	for _, p := range out {
		h.minX, h.maxX = math.Min(h.minX, p.x), math.Max(h.maxX, p.x)
		h.minY, h.maxY = math.Min(h.minY, p.y), math.Max(h.maxY, p.y)
	}
	return h
}

// mask is a square coverage map (0..1) of size*size pixels.
type mask struct {
	size int
	a    []float64
}

func newMask(size int) *mask { return &mask{size: size, a: make([]float64, size*size)} }

// fillPoly adds the polygon (already in pixel coordinates, even-odd) to the mask: exact coverage along x, 16
// sub-scanlines along y.
func (m *mask) fillPoly(poly []pt, scale float64, off pt) {
	const sub = 16
	n := len(poly)
	xs := make([]float64, 0, 8)
	for sy := 0; sy < m.size*sub; sy++ {
		y := (float64(sy) + 0.5) / sub
		xs = xs[:0]
		for i := 0; i < n; i++ {
			a := pt{poly[i].x*scale + off.x, poly[i].y*scale + off.y}
			b := poly[(i+1)%n]
			b = pt{b.x*scale + off.x, b.y*scale + off.y}
			if (a.y <= y) != (b.y <= y) {
				xs = append(xs, a.x+(y-a.y)/(b.y-a.y)*(b.x-a.x))
			}
		}
		sort.Float64s(xs)
		row := sy / sub * m.size
		for i := 0; i+1 < len(xs); i += 2 {
			x0, x1 := math.Max(xs[i], 0), math.Min(xs[i+1], float64(m.size))
			for px := int(x0); float64(px) < x1; px++ {
				w := math.Min(x1, float64(px+1)) - math.Max(x0, float64(px))
				m.a[row+px] += w / sub
			}
		}
	}
	for i, v := range m.a {
		m.a[i] = math.Min(v, 1)
	}
}

// capsuleDist is the distance from (x,y) to the segment a-b.
func capsuleDist(x, y float64, a, b pt) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	t := math.Max(0, math.Min(1, ((x-a.x)*dx+(y-a.y)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(x-(a.x+t*dx), y-(a.y+t*dy))
}

// cover is the anti-aliased coverage of a pixel centre at signed distance d from an edge (d<0 inside).
func cover(d float64) float64 { return math.Max(0, math.Min(1, 0.5-d)) }

// eachPixel calls f with the pixel-centre coordinates and a pointer to its coverage.
func (m *mask) eachPixel(f func(x, y float64, a *float64)) {
	for py := 0; py < m.size; py++ {
		for px := 0; px < m.size; px++ {
			f(float64(px)+0.5, float64(py)+0.5, &m.a[py*m.size+px])
		}
	}
}

// cut removes the capsule a-b of radius r (plus a 1-pixel soft edge) from the mask: the transparent gap around a slash.
func (m *mask) cut(a, b pt, r float64) {
	m.eachPixel(func(x, y float64, v *float64) { *v *= 1 - cover(capsuleDist(x, y, a, b)-r) })
}

// addCapsule paints the capsule a-b of radius r.
func (m *mask) addCapsule(a, b pt, r float64) {
	m.eachPixel(func(x, y float64, v *float64) { *v = math.Max(*v, cover(capsuleDist(x, y, a, b)-r)) })
}

// addDisc paints a disc.
func (m *mask) addDisc(c pt, r float64) {
	m.eachPixel(func(x, y float64, v *float64) { *v = math.Max(*v, cover(math.Hypot(x-c.x, y-c.y)-r)) })
}

// cutDisc removes a disc (with a soft edge).
func (m *mask) cutDisc(c pt, r float64) {
	m.eachPixel(func(x, y float64, v *float64) { *v *= 1 - cover(math.Hypot(x-c.x, y-c.y)-r) })
}

// ring paints an annulus.
func (m *mask) ring(c pt, inner, outer float64) {
	m.eachPixel(func(x, y float64, v *float64) {
		d := math.Hypot(x-c.x, y-c.y)
		*v = math.Max(*v, math.Min(cover(d-outer), cover(inner-d)))
	})
}

// scaleAlpha multiplies the whole mask.
func (m *mask) scaleAlpha(k float64) {
	for i := range m.a {
		m.a[i] *= k
	}
}
