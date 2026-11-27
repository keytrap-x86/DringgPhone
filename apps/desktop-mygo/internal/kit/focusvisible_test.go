package kit

import (
	"fmt"
	"image"
	"testing"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit/kittest"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// ringPixel is one pixel of the keyboard focus indicator of a control, as the Tab key drew it.
type ringPixel struct {
	x, y int
	c    ui.Color
}

// A control draws its focus indicator only when the focus came from the keyboard (Element.FocusVisible), as RowList does: after a pointer
// click on it there is no ring; after Tab there is. Driven from the phone gallery, which holds every family of control (buttons of
// all variants, icon buttons, nav items, segmented options, selects, checkboxes, toggles, disclosure, dialog close, call controls,
// history and contact rows, the title-bar chip). Text fields are the exception: they keep their ring on focus, as a text field
// conventionally does, and are not part of this rule.
func TestFocusIndicatorIsKeyboardOnly(t *testing.T) {
	views := map[string]func() func(*ui.Context){
		"phone2":   func() func(*ui.Context) { return newGallery2().view },
		"phone":    func() func(*ui.Context) { return (&phoneGallery{}).view },
		"kit":      func() func(*ui.Context) { return (&gallery{}).view },
		"families": func() func(*ui.Context) { return (&focusFamilies{}).view },
	}
	families := map[string]struct{ ring, none int }{}
	clickFocused := 0
	for vname, mk := range views {
		for _, dark := range []bool{false, true} {
			for _, w := range []int{360, 760} {
				name := fmt.Sprintf("%s/dark=%v/w=%d", vname, dark, w)
				pal := tokens.PaletteFor(dark, false)
				near := func(a, b ui.Color) bool { return kittest.Near(a, b, 40) }
				opts := kittest.Options{W: w, H: 6400, Dark: dark, ReduceMotion: true}
				type stop struct {
					name string
					role ui.Role
					box  ui.Rect
					ring []ringPixel
				}
				var stops []stop
				tt := kittest.New(t, mk(), opts)
				tabStops(t, tt, 120, func(n string, role ui.Role, box ui.Rect, before, after *image.RGBA) {
					if box.W <= 0 || box.H <= 0 || role == ui.RoleOption || role == ui.RoleTextField || role == ui.RoleComboBox {
						return
					}
					s := stop{name: n, role: role, box: box}
					for y := max(int(box.Y)-6, 0); y < min(int(box.Y+box.H)+6, after.Bounds().Max.Y); y++ {
						for x := max(int(box.X)-6, 0); x < min(int(box.X+box.W)+6, after.Bounds().Max.X); x++ {
							a, p := kittest.PixelAt(after, float32(x), float32(y)), kittest.PixelAt(before, float32(x), float32(y))
							if colorDist(a, p) < 24 {
								continue
							}
							// the ring is on the edge: a label or an icon that changes with the focus inside the box is not it
							if fx, fy := float32(x), float32(y); fx > box.X+3 && fx < box.X+box.W-3 && fy > box.Y+3 && fy < box.Y+box.H-3 {
								continue
							}
							// only what is drawn with the Focus token counts (a selection fill or a hover tint is not the ring)
							if near(a, pal.Focus) || near(a, pal.Focus.Alpha(tokens.RingAlpha).Over(pal.Surface)) || near(a, pal.Focus.Alpha(tokens.FieldRingAlpha).Over(pal.Surface)) ||
								near(a, pal.DangerSolid.Alpha(0.2).Over(pal.Surface)) || near(a, pal.DangerSolid.Alpha(0.4).Over(pal.Surface)) { // the destructive variant rings in its own colour
								s.ring = append(s.ring, ringPixel{x, y, a})
							}
						}
					}
					stops = append(stops, s)
				})
				if len(stops) < 8 {
					t.Fatalf("%s: only %d tab stops", name, len(stops))
				}
				for _, s := range stops {
					need := int((s.box.W + s.box.H) / 2)
					fam := fmt.Sprintf("%s role %d", vname, s.role)
					f := families[fam]
					if len(s.ring) < need {
						t.Errorf("%s: after Tab, %q (%s) draws no focus indicator (%d pixels, want %d)", name, s.name, fam, len(s.ring), need)
						continue
					}
					f.ring++
					// a fresh window, a pointer click at the centre of the control, no key
					ct := kittest.New(t, mk(), opts)
					kittest.Hover(ct, s.box) // the baseline carries the hover tint, so only a ring is told from a state fill
					base := kittest.ImageOf(ct)
					ct.ClickAt(s.box.X+s.box.W/2, s.box.Y+s.box.H/2)
					ct.Frame()
					kittest.Settle(ct)
					img := kittest.ImageOf(ct)
					for _, a := range ct.AccessAll() {
						if a.Focused && a.Bounds.X < s.box.X+s.box.W && a.Bounds.X+a.Bounds.W > s.box.X && a.Bounds.Y < s.box.Y+s.box.H && a.Bounds.Y+a.Bounds.H > s.box.Y {
							clickFocused++
							break
						}
					}
					same := 0
					for _, p := range s.ring {
						got := kittest.PixelAt(img, float32(p.x), float32(p.y))
						if kittest.Near(got, p.c, 10) && colorDist(got, kittest.PixelAt(base, float32(p.x), float32(p.y))) >= 24 {
							same++
						}
					}
					if same*4 > len(s.ring) {
						t.Errorf("%s: after a click, %q (%s) still draws its keyboard focus indicator (%d of %d ring pixels)", name, s.name, fam, same, len(s.ring))
					} else {
						f.none++
					}
					families[fam] = f
				}
			}
		}
	}
	t.Logf("controls by role: %v; %d of the clicked controls held the focus (the click gave it, the ring stayed off)", families, clickFocused)
	if clickFocused < 20 {
		t.Errorf("only %d clicks left a control focused: the test no longer proves that a focused-by-pointer control shows no ring", clickFocused)
	}
}

// focusFamilies holds the families of control the other galleries lack: checkbox, switch, select, segmented options, tabs,
// disclosure, the dialog close button, link and solid buttons with the strong outline, icon buttons.
type focusFamilies struct {
	chk, chk2, on bool
	val           string
	seg, tab      int
	open          bool
}

func (g *focusFamilies) view(c *ui.Context) {
	env := theme.Of(c)
	c.SetTheme(theme.Build(env.Dark, c.Preferences()))
	if g.val == "" {
		g.val = "auto"
	}
	ui.Column(c).Fill().Padding(20).Gap(14).AlignItems(ui.Start).Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
		Checkbox(c, CheckboxProps{Key: "c1", Checked: &g.chk, Label: "Se souvenir de moi"})
		Checkbox(c, CheckboxProps{Key: "c2", Checked: &g.chk2, Label: "Compact", Compact: true, SupportOutline: true})
		Toggle(c, ToggleProps{Key: "t", On: &g.on, AccessLabel: "Activé"})
		Select(c, SelectProps{Key: "sel", Value: &g.val, AccessLabel: "Codec", Options: testOptions})
		Segmented(c, SegmentedProps{Key: "seg", AccessLabel: "Mode", Selected: &g.seg, Options: []SegmentedOption{{Label: "UDP"}, {Label: "TCP"}, {Label: "TLS"}}})
		Tabs(c, TabsProps{Key: "tabs", AccessLabel: "Sections", Selected: &g.tab, Tabs: []Tab{{Label: "Clavier"}, {Label: "Appels"}}})
		Disclosure(c, DisclosureProps{Key: "d", Label: "Options avancées", Open: &g.open, Body: func() { Text(c, "Contenu", tokens.Body) }})
		ui.Row(c.Key("btns")).Gap(10).Wrap().AlignItems(ui.Center).Children(func() {
			for i, v := range []ButtonVariant{VariantDefault, VariantSecondary, VariantOutline, VariantGhost, VariantLink, VariantDestructive, VariantSuccess, VariantDanger} {
				Button(c, ButtonProps{Key: i, Label: fmt.Sprint("Bouton ", i), Variant: v})
			}
			Button(c, ButtonProps{Key: "icon", Icon: IconSearch, AccessLabel: "Chercher", Size: SizeIcon, Variant: VariantOutline})
			Button(c, ButtonProps{Key: "strong", Label: "Fort", Variant: VariantOutline, StrongFocus: true})
			Button(c, ButtonProps{Key: "sup", Label: "Soutien", Variant: VariantOutline, SupportOutline: true})
		})
		for i, small := range []bool{false, true} {
			ui.Row(c.Key(fmt.Sprint("close", i))).Children(func() {
				dialogClose(c, env, "Fermer", false, tokens.DialogCloseSize, tokens.DialogCloseIcon, tokens.OutlineOffsetSupport, small)
			})
		}
	})
}

func colorDist(a, b ui.Color) int {
	d := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return d(a.R, b.R) + d(a.G, b.G) + d(a.B, b.B)
}

// Every focus outline that is drawn by hand has the one width of the toolkit's (tokens.OutlineWidth), the focused and selected row
// of a list and the card of an incoming call included: a row that also carries the selection bar must not look heavier than a
// focused button. Measured on pixels, in light and dark, across the top edge of the outline.
func TestFocusOutlineThicknessIsTheSameEverywhere(t *testing.T) {
	if tokens.RowFocusWidth != tokens.OutlineWidth || tokens.IncomingFocusWidth != tokens.OutlineWidth {
		t.Fatalf("hand-drawn outline widths: row %v, incoming card %v, toolkit %v", tokens.RowFocusWidth, tokens.IncomingFocusWidth, tokens.OutlineWidth)
	}
	for _, dark := range []bool{false, true} {
		pal := tokens.PaletteFor(dark, false)
		thickness := func(img *image.RGBA, box ui.Rect) int {
			x := float32(int(box.X + box.W/2)) // across the top edge, away from the selection bar at the left
			n := 0
			for y := int(box.Y) - 6; y < int(box.Y)+8; y++ {
				if kittest.Near(kittest.PixelAt(img, x, float32(y)), pal.Focus, 24) {
					n++
				}
			}
			return n
		}
		// a focused and selected row
		var st RowListState
		tt := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			c.SetTheme(theme.Build(env.Dark, c.Preferences()))
			ui.Column(c).Fill().Padding(16).AlignItems(ui.Stretch).Background(env.P.Surface).Children(func() {
				RowList(c, RowListProps{State: &st, Count: 3, ListLabel: "Liste", Height: 150,
					Label: func(i int) string { return fmt.Sprintf("Général %d", i) },
					Row: func(r RowListRow) {
						row := ui.Row(r.C.Key(r.Index)).AlignSelf(ui.Stretch).MinHeight(tokens.RowHeight).AlignItems(ui.Center).Padding(tokens.RowPadY, tokens.RowPadX).Radius(tokens.Radius)
						row.Children(func() {
							rowListDecor(r.C, env, &r)
							Text(r.C, fmt.Sprintf("Général %d", r.Index), tokens.Body)
						})
					}})
			})
		}, kittest.Options{W: 360, H: 300, Dark: dark, ReduceMotion: true})
		kittest.Settle(tt)
		kittest.Tab(tt)
		tt.Key(0, ui.KeyDown)
		tt.Frame()
		kittest.Settle(tt)
		img := kittest.ImageOf(tt)
		var row ui.Rect
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleListItem && a.Bounds.H > 0 {
				row = a.Bounds
				break
			}
		}
		if row.W == 0 {
			t.Fatal("no list row found")
		}
		if got := thickness(img, row); got != int(tokens.OutlineWidth) {
			t.Errorf("dark=%v: focused and selected row outline is %d px thick, want %v", dark, got, tokens.OutlineWidth)
		}
		// an incoming call card
		it := kittest.New(t, func(c *ui.Context) {
			env := theme.Of(c)
			c.SetTheme(theme.Build(env.Dark, c.Preferences()))
			ui.Column(c).Fill().Padding(16).AlignItems(ui.Stretch).Background(env.P.Surface).Children(func() {
				IncomingCallCard(c, IncomingCallProps{Variant: IncomingSurface, Label: "Appel entrant", Name: "Bob Durand", Address: "+33 4 56 78 90 12", Account: "sur Maison",
					AnswerLabel: "Répondre", DeclineLabel: "Refuser", AnswerAccess: "Répondre", DeclineAccess: "Refuser"})
			})
		}, kittest.Options{W: 420, H: 300, Dark: dark, ReduceMotion: true})
		kittest.Settle(it)
		kittest.Tab(it)
		var card ui.Rect
		for _, a := range it.AccessAll() {
			if a.Focused {
				card = a.Bounds
			}
		}
		_ = card
		cardBox := ui.Rect{X: 16, Y: 16, W: 388, H: 100}
		for _, a := range it.AccessAll() {
			if a.Role == ui.RoleGroup && a.Bounds.W > 300 {
				cardBox = a.Bounds
				break
			}
		}
		if got := thickness(kittest.ImageOf(it), cardBox); got != int(tokens.OutlineWidth) {
			t.Errorf("dark=%v: incoming card outline is %d px thick, want %v", dark, got, tokens.OutlineWidth)
		}
	}
}
