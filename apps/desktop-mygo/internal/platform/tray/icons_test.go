package tray

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"dringgphone/desktop/internal/core/present"
)

func alphaBox(img *image.NRGBA, min uint8) (x0, y0, x1, y1 int, ok bool) {
	b := img.Bounds()
	x0, y0, x1, y1 = b.Dx(), b.Dy(), -1, -1
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			if img.NRGBAAt(x, y).A >= min {
				x0, y0, x1, y1, ok = min2(x0, x), min2(y0, y), max2(x1, x), max2(y1, y), true
			}
		}
	}
	return
}

func min2(a, b int) int { return min(a, b) }
func max2(a, b int) int { return max(a, b) }

func mass(img *image.NRGBA) (sum float64) {
	for i := 3; i < len(img.Pix); i += 4 {
		sum += float64(img.Pix[i]) / 255
	}
	return
}

func TestEveryTrayStateHasAnIconInBothFamilies(t *testing.T) {
	all := present.AllTrayStates()
	if len(all) != 6 {
		t.Fatalf("a TrayState was added (%d states): give it an icon in renderTemplate/renderApp and update the table", len(all))
	}
	for _, tmpl := range []bool{true, false} {
		for _, size := range []int{18, 36, 16, 32, 48} {
			seen := map[string]present.TrayState{}
			for _, s := range all {
				img := Render(s, size, tmpl)
				if img.Bounds().Dx() != size || img.Bounds().Dy() != size || mass(img) == 0 {
					t.Fatalf("template=%v size=%d state=%d: empty or wrong size", tmpl, size, s)
				}
				if o, dup := seen[string(img.Pix)]; dup {
					t.Fatalf("template=%v size=%d: states %d and %d look the same", tmpl, size, o, s)
				}
				seen[string(img.Pix)] = s
			}
		}
	}
	// An out-of-range state shows the neutral idle icon, as IconName does.
	for _, tmpl := range []bool{true, false} {
		if !bytes.Equal(Render(present.TrayState(99), 36, tmpl).Pix, Render(present.TrayNoAccounts, 36, tmpl).Pix) {
			t.Fatalf("template=%v: unknown state is not the idle icon", tmpl)
		}
	}
}

func TestTemplateHandsetGeometry(t *testing.T) {
	for _, size := range []int{18, 36, 54, 72} {
		u := float64(size) / 36
		img := Render(present.TrayAllRegistered, size, true)
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i]|img.Pix[i+1]|img.Pix[i+2] != 0 {
				t.Fatalf("size %d: template pixel not black", size)
			}
		}
		x0, y0, x1, y1, ok := alphaBox(img, 1)
		if !ok {
			t.Fatal("empty")
		}
		l, top, r, bot := x0, y0, size-1-x1, size-1-y1
		if abs(l-r) > 1 || abs(top-bot) > 1 {
			t.Errorf("size %d: not centred within 1 px: margins l%d r%d t%d b%d", size, l, r, top, bot)
		}
		pad := int(math.Round(2 * u))
		for name, m := range map[string]int{"left": l, "right": r, "top": top, "bottom": bot} {
			if m < pad-1 || m > pad+1 {
				t.Errorf("size %d: %s padding %d, want about %d", size, name, m, pad)
			}
		}
		// Not the old disc: a disc fills pi/4 of its box and is mirror symmetric; the handset is neither.
		bw, bh := float64(x1-x0+1), float64(y1-y0+1)
		fill := mass(img) / (bw * bh)
		if math.Abs(fill-math.Pi/4) < 0.08 {
			t.Errorf("size %d: bounding box fill %.3f looks like a disc", size, fill)
		}
		var flipDiff float64
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				flipDiff += math.Abs(float64(img.NRGBAAt(x, y).A)-float64(img.NRGBAAt(size-1-x, y).A)) / 255
			}
		}
		if flipDiff/mass(img) < 0.2 {
			t.Errorf("size %d: left-right symmetric like a disc (%.2f)", size, flipDiff/mass(img))
		}
		// The centre of a handset is open (the ears and the grip surround it); a disc is full there.
		if img.NRGBAAt(size*2/3, size/3).A != 0 {
			t.Errorf("size %d: the area between the ears is not empty", size)
		}
	}
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}

func TestTemplateStateModifiers(t *testing.T) {
	const size = 36
	plain := Render(present.TrayAllRegistered, size, true)
	pm := mass(plain)
	// Badge states only ADD ink in the empty top-right quarter and leave the handset untouched.
	for _, s := range []present.TrayState{present.TrayConnecting, present.TrayInCall, present.TrayIncoming} {
		img := Render(s, size, true)
		for y := 0; y < size; y++ {
			for x := 0; x < size; x++ {
				d := int(img.NRGBAAt(x, y).A) - int(plain.NRGBAAt(x, y).A)
				if d < 0 {
					t.Fatalf("state %d: removed ink at %d,%d", s, x, y)
				}
				if d > 0 && !(x >= size/2 && y < size/2) {
					t.Fatalf("state %d: badge ink outside the top-right quarter at %d,%d", s, x, y)
				}
			}
		}
		if mass(img) < pm+8 {
			t.Errorf("state %d: badge too faint (%.1f extra)", s, mass(img)-pm)
		}
	}
	// Failed: a slash that both removes ink (gap) and adds ink (the bar), and crosses the whole handset diagonally.
	f := Render(present.TraySomeFailed, size, true)
	var removed, added float64
	for i := 3; i < len(f.Pix); i += 4 {
		d := float64(f.Pix[i]) - float64(plain.Pix[i])
		if d < 0 {
			removed -= d / 255
		} else {
			added += d / 255
		}
	}
	if removed < 10 || added < 20 {
		t.Errorf("slash too weak: removed %.1f added %.1f", removed, added)
	}
	// No accounts: the same silhouette, faded.
	n := Render(present.TrayNoAccounts, size, true)
	for i := 3; i < len(n.Pix); i += 4 {
		if n.Pix[i] > plain.Pix[i] || (plain.Pix[i] == 255 && n.Pix[i] > 110) {
			t.Fatal("idle handset is not a faded copy")
		}
	}
}

func TestAppIconFamily(t *testing.T) {
	for _, size := range []int{16, 20, 24, 32, 48} {
		base := AppIcon(size)
		got := Render(present.TrayAllRegistered, size, false)
		if !bytes.Equal(got.Pix, base.Pix) {
			t.Errorf("size %d: the registered icon is not the downscaled app icon", size)
		}
		// The icon is a squircle with transparent corners and an opaque, blue centre carrying the white handset.
		if base.NRGBAAt(0, 0).A != 0 || base.NRGBAAt(size/2, size/2).A < 250 {
			t.Errorf("size %d: not the app icon shape", size)
		}
		if c := base.NRGBAAt(size/8*2, size/2); c.B < c.R+60 {
			t.Errorf("size %d: left of the handset is not blue: %v", size, c)
		}
		// Non-normal states change ONLY the bottom-right badge area.
		cx, cy, outer := BadgeCentre(size)
		for _, s := range present.AllTrayStates() {
			if s == present.TrayAllRegistered {
				continue
			}
			img := Render(s, size, false)
			x0, y0, x1, y1 := size, size, -1, -1
			for y := 0; y < size; y++ {
				for x := 0; x < size; x++ {
					if img.NRGBAAt(x, y) != base.NRGBAAt(x, y) {
						x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
					}
				}
			}
			if x1 < 0 {
				t.Fatalf("size %d state %d: no badge", size, s)
			}
			if float64(x0) < cx-outer-2 || float64(y0) < cy-outer-2 || x1 > size-1 || y1 > size-1 {
				t.Errorf("size %d state %d: badge pixels %d,%d..%d,%d outside the corner box (centre %.1f %.1f r %.1f)", size, s, x0, y0, x1, y1, cx, cy, outer)
			}
			if img.NRGBAAt(int(cx), int(cy)).A != 255 {
				t.Errorf("size %d state %d: badge centre not opaque", size, s)
			}
		}
	}
	// The badge carries the Rust state colour: the amber ring of "connecting", the red disc of "failed".
	warn, errc := stateColor(present.TrayConnecting), stateColor(present.TraySomeFailed)
	if warn == errc || warn.R < warn.B || errc.R < errc.B {
		t.Fatalf("state colours: %v %v", warn, errc)
	}
	img := Render(present.TraySomeFailed, 32, false)
	cx, cy, _ := BadgeCentre(32)
	if c := img.NRGBAAt(int(cx), int(cy)+4); c.R < 150 || c.G > 120 {
		t.Errorf("failed badge is not red: %v", c)
	}
}

func TestIconReturnsCopies(t *testing.T) {
	a := Icon(present.TrayInCall, 36, true)
	a[len(a)-1] ^= 0xff
	b := Icon(present.TrayInCall, 36, true)
	if bytes.Equal(a, b) {
		t.Fatal("cache handed out its own slice")
	}
	if _, err := png.Decode(bytes.NewReader(b)); err != nil {
		t.Fatal(err)
	}
}

// Preview images for a human (DRINGGPHONE_SNAPSHOTS names the folder): one PNG per OS, state and size, and a contact
// sheet per OS with the icons on a light and a dark strip at 1x and 4x.
func TestTrayIconSnapshots(t *testing.T) {
	dir := os.Getenv("DRINGGPHONE_SNAPSHOTS")
	if dir == "" {
		t.Skip("DRINGGPHONE_SNAPSHOTS not set")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name string, img image.Image) {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	type family struct {
		name     string
		template bool
		sizes    []int // device pixels; the sheet shows the first at 1x, the last at 1x and 4x
	}
	for _, f := range []family{{"macos", true, []int{18, 36}}, {"windows", false, []int{16, 20, 24, 32}}} {
		for _, s := range present.AllTrayStates() {
			for _, sz := range f.sizes {
				write("tray-"+f.name+"-"+s.IconName()+"-"+strconv.Itoa(sz)+".png", Render(s, sz, f.template))
			}
		}
		write("tray-sheet-"+f.name+".png", contactSheet(f.template, f.sizes))
	}
}

func contactSheet(template bool, sizes []int) *image.NRGBA {
	states := present.AllTrayStates()
	big := sizes[len(sizes)-1]
	cell := big*4 + 24
	type row struct {
		size, zoom int
	}
	var rows []row
	for _, sz := range sizes {
		rows = append(rows, row{sz, 1})
	}
	rows = append(rows, row{big, 4})
	stripH := 0
	for _, r := range rows {
		stripH += r.size*r.zoom + 16
	}
	stripH += 16
	sheet := image.NewNRGBA(image.Rect(0, 0, cell*len(states), 2*stripH))
	for strip, bg := range []color.NRGBA{{236, 236, 238, 255}, {32, 32, 36, 255}} {
		area := image.Rect(0, strip*stripH, sheet.Bounds().Dx(), (strip+1)*stripH)
		draw.Draw(sheet, area, image.NewUniform(bg), image.Point{}, draw.Src)
		y := area.Min.Y + 16
		for _, r := range rows {
			for i, s := range states {
				img := Render(s, r.size, template)
				if template { // macOS tints the template: black on a light bar, white on a dark one
					tint := color.NRGBA{A: 255}
					if strip == 1 {
						tint = color.NRGBA{255, 255, 255, 255}
					}
					tinted := image.NewNRGBA(img.Bounds())
					for p := 0; p < len(img.Pix); p += 4 {
						tinted.Pix[p], tinted.Pix[p+1], tinted.Pix[p+2], tinted.Pix[p+3] = tint.R, tint.G, tint.B, img.Pix[p+3]
					}
					img = tinted
				}
				x := i*cell + (cell-r.size*r.zoom)/2
				for py := 0; py < r.size*r.zoom; py++ {
					for px := 0; px < r.size*r.zoom; px++ {
						src := img.NRGBAAt(px/r.zoom, py/r.zoom)
						over(sheet, x+px, y+py, src)
					}
				}
			}
			y += r.size*r.zoom + 16
		}
	}
	return sheet
}

func over(dst *image.NRGBA, x, y int, s color.NRGBA) {
	d := dst.NRGBAAt(x, y)
	a := float64(s.A) / 255
	mix := func(sc, dc uint8) uint8 { return uint8(math.Round(float64(sc)*a + float64(dc)*(1-a))) }
	dst.SetNRGBA(x, y, color.NRGBA{mix(s.R, d.R), mix(s.G, d.G), mix(s.B, d.B), 255})
}
