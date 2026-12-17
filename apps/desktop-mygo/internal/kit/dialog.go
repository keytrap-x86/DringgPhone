package kit

import (
	"fmt"
	"sort"
	"time"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// OverlayRects collects the on-screen rectangles of the overlays of one
// window (dialogs, menus, tooltips) so that a window with a native surface
// (video, a map) can cut holes in it where UI must show above it. A window
// owns one value and passes its pointer to every overlay through the Rects
// field of the props.
//
// Concurrency: UI thread only, as the rest of the window state.
//
// Rectangles are those MyGo committed with the previous frame, in window DIPs
// (0,0 is the top-left corner of the window): an overlay that opens shows no
// rectangle until its second frame, and one that closes is removed in the
// frame that no longer builds it, even while its exit fade still draws.
type OverlayRects struct {
	m    map[string]ui.Rect
	next int
}

// newID returns an id no other overlay of the collector uses.
func (o *OverlayRects) newID(kind string) string {
	o.next++
	return fmt.Sprintf("%s#%d", kind, o.next)
}

// Set records the rectangle of the overlay named id. An empty or zero-sized
// rectangle removes it, as it means "not laid out yet".
func (o *OverlayRects) Set(id string, r ui.Rect) {
	if o == nil {
		return
	}
	if r.W <= 0 || r.H <= 0 {
		o.Remove(id)
		return
	}
	if o.m == nil {
		o.m = map[string]ui.Rect{}
	}
	o.m[id] = r
}

// Remove forgets the overlay named id. It is idempotent.
func (o *OverlayRects) Remove(id string) {
	if o != nil {
		delete(o.m, id)
	}
}

// Clear forgets every overlay (window closing, session switch).
func (o *OverlayRects) Clear() {
	if o != nil {
		clear(o.m)
	}
}

// Rects returns the recorded rectangles in a stable order (by id).
func (o *OverlayRects) Rects() []ui.Rect {
	if o == nil || len(o.m) == 0 {
		return nil
	}
	ids := make([]string, 0, len(o.m))
	for id := range o.m {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]ui.Rect, 0, len(ids))
	for _, id := range ids {
		out = append(out, o.m[id])
	}
	return out
}

// Get returns the rectangle recorded for id.
func (o *OverlayRects) Get(id string) (ui.Rect, bool) {
	if o == nil {
		return ui.Rect{}, false
	}
	r, ok := o.m[id]
	return r, ok
}

// DialogVariant selects the size and anatomy of a dialog (ui-spec 4.3).
type DialogVariant uint8

const (
	// DialogGeneric is .support-dialog: min(580, window - 32) wide. It is the
	// default for a plain dialog.
	DialogGeneric DialogVariant = iota
	// DialogSettings is .settings-dialog: clamp(580, 72 % of the window, 1120)
	// wide and min(960, 84 % of the window) high, with an optional tab strip
	// and a scrolling body.
	DialogSettings
	// DialogNarrow is a narrower form dialog: min(530, window - 32), whose
	// heading keeps 20 DIPs at the bottom in a compact window.
	DialogNarrow
	// DialogAnnouncement is .announcement-dialog: min(540, window - 32), at
	// most window - 48 high.
	DialogAnnouncement
	// DialogSmall is a small dialog: min(440, window - 32), 26 padding,
	// no heading band and no corner accent, close button in the corner.
	DialogSmall
)

// DialogBox is the size a dialog takes in a window of a given size.
type DialogBox struct {
	Width float32
	// Height is a fixed height (settings only); 0 means "fit the content up
	// to MaxHeight".
	Height    float32
	MaxHeight float32
}

// rectID names an overlay in an OverlayRects: the explicit key when given,
// else the kind plus the component's Key, so that two menus or dialogs of one
// window never share an entry.
func rectID(kind, explicit string, key any) string {
	if explicit != "" {
		return explicit
	}
	if key == nil {
		return kind
	}
	return fmt.Sprintf("%s:%v", kind, key)
}

// DialogGeometry computes the box of a dialog from the window size in DIPs,
// as the CSS did with 100vw and 100dvh (ui-spec 4.3). It is a pure function.
// max-width and max-height always win over width and height, as in CSS.
func DialogGeometry(v DialogVariant, w, h float32) DialogBox {
	edge := w - tokens.DialogEdgeGutter
	b := DialogBox{MaxHeight: h - tokens.DialogMaxHeightGap}
	switch v {
	case DialogSettings:
		b.Width = min(min(max(tokens.DialogSettingsWidthVW*w, tokens.DialogSettingsMinWidth), tokens.DialogSettingsMaxWidth), edge)
		b.Height = min(tokens.DialogSettingsMaxHeight, tokens.DialogSettingsHeightVH*h, b.MaxHeight)
	case DialogNarrow:
		b.Width = min(tokens.DialogNarrowWidth, edge)
	case DialogAnnouncement:
		b.Width = min(tokens.DialogAnnouncementWidth, edge)
		b.MaxHeight = h - tokens.DialogAnnouncementMaxHeightGap
	case DialogSmall:
		b.Width = min(tokens.DialogSmallWidth, edge)
	default:
		b.Width = min(tokens.DialogWidth, edge)
	}
	if b.Width < 0 {
		b.Width = 0
	}
	if b.MaxHeight < 0 {
		b.MaxHeight = 0
	}
	return b
}

// DialogCompact reports whether a window of width w uses the paddings of the
// max-width: 680px media query.
func DialogCompact(w float32) bool { return w <= tokens.DialogCompactWidth }

// DialogProps describes one dialog. The zero value with Open, Title and Body
// is a generic home dialog.
type DialogProps struct {
	// Open is the application's flag: the dialog shows while *Open is true.
	// The dialog sets it to false when the user closes it. Nil never shows.
	Open *bool
	// Key gives a stable identity when several dialogs are built by the same
	// view; each dialog of a window needs its own.
	Key any
	// Variant picks the size and anatomy.
	Variant DialogVariant

	// Title and Description are already translated. The description is
	// optional; the title also names the dialog for screen readers.
	Title, Description string
	// TitleStyle overrides the heading style (the home dialogs use
	// tokens.DialogTitleLarge, 24 / 550 in the brand ink; the support theme's
	// 21 / 650 is tokens.DialogTitle).
	TitleStyle *tokens.TextStyle
	// CloseLabel names the close button ("Fermer", "Annuler la connexion"...).
	// Empty draws no close button (Escape and the backdrop still close it).
	CloseLabel string
	// CloseDisabled disables the close button while the dialog is busy
	// (the deny dialog). Escape and the backdrop still close it, as the
	// source's bits-ui dialog does, unless Persistent.
	CloseDisabled bool
	// BodyBleed removes the body padding: the content touches the dialog edge,
	// as the announcement dialog of the source (AnnouncementBand.svelte:74-82
	// put the description and the link straight into the dialog box).
	BodyBleed bool
	// Persistent keeps the dialog open when Escape or a click on the backdrop
	// would close it. The close button still works unless CloseDisabled. The
	// default (false) is the source's behavior: both dismiss.
	Persistent bool

	// Tabs, when set, puts a settings-style tab strip under the heading and
	// fades the body in again when the selection changes (ui-spec 4.3). The
	// dialog gives the strip the dialog gutter (25, 21 in a compact window).
	Tabs *TabsProps
	// FormBody makes the body a form: padding 0 25 18 (0 21 16 compact) in
	// place of .dialog-body's 24 / 25.
	FormBody bool
	// Body builds the content inside the scrolling body, which has the
	// paddings of .dialog-body. For DialogSmall it is the whole content
	// below the title.
	Body func()
	// Actions builds the stacked buttons of the dialog (Cancel, then the confirmation) in a column that is stretched, with
	// tokens.DialogActionsGap between the buttons and tokens.DialogActionsTop between what is above (the description or
	// Body) and the first button. Use it instead of a column with a margin of your own in Body: the spacing is then the same
	// in every dialog. For DialogSmall it sits below Body; for the others at the end of the body.
	Actions func()
	// Opener, when set, is the handle (ui.Element.Bind) of the control that opened the dialog. MyGo already returns the focus to
	// the element that had it; Opener covers an opener that is not that element (a control rebuilt under another key). After the
	// dialog closes, whatever closed it, the kit watches for a few frames (at most half a second): if NOTHING has the keyboard
	// focus it asks once for the opener, and it never takes the focus from anything else (a field the screen focuses in the
	// closing frame, what the user clicks). It cancels its own request when the watch ends, so an opener that is absent never
	// gets focus later, when it comes back.
	Opener *ui.Handle
	// ScrollbarGutter reserves that many DIPs at the right of the body, outside
	// its padding, also when nothing scrolls (scrollbar-gutter: stable). The
	// settings dialog uses tokens.SettingsBodyGutter.
	ScrollbarGutter float32
	// Footer builds the right side of the footer (buttons, right-aligned),
	// FooterNote the 10 px note on its left. No footer without either.
	Footer     func()
	FooterNote string

	// Rects, when set, receives the panel rectangle under RectKey and the
	// backdrop rectangle under RectKey+".backdrop" while the dialog shows.
	// The default RectKey is "dialog:<Key>", so dialogs with distinct Keys
	// never overwrite each other's rectangle.
	Rects   *OverlayRects
	RectKey string
}

// CloseReason tells how a dialog closed in a frame.
type CloseReason uint8

const (
	CloseNone    CloseReason = iota // still as it was
	CloseButton                     // the close button was pressed
	CloseDismiss                    // Escape or a click on the backdrop
)

// DialogResult is what a dialog reports for one frame.
type DialogResult struct {
	// Shown is true while the dialog is built in this frame.
	Shown bool
	// Closed is the reason the dialog went from open to closed in this frame,
	// CloseNone otherwise. It is never set for a Persistent dialog dismissed
	// by Escape (it stays open). The application reacts to it (cancelJoin).
	Closed CloseReason
	// Panel and Backdrop are the committed rectangles of the previous frame
	// (zero until the second frame).
	Panel, Backdrop ui.Rect
}

// Dialog shows a modal dialog over the dimmed window while *p.Open is true
// (ui-spec 4.3). MyGo keeps the keyboard in it (focus goes to the first
// focusable element or the one that asked with AutoFocus, Tab goes round, the
// window's shortcuts wait) and gives the focus back to the element that had
// it when the dialog closes (WAI dialog rules, as bits-ui did).
//
// Dismissal follows the source: Escape and a click on the backdrop close it
// (set Persistent to forbid it) and so does the close button. Build it every
// frame, after the content it covers:
//
//	if kit.Dialog(c, kit.DialogProps{Open: &w.help, Key: "help", Title: tr("Aide"), Body: w.helpBody}).Closed != kit.CloseNone { ... }
//
// Motion: the panel fades and scales 0.985 to 1 in 140 ms, out in 100 ms; the
// backdrop fades; under reduced motion both appear and go at once (ui-spec
// 1.10, 7 items 3-6). The 3 DIP backdrop blur of the source cannot be drawn:
// MyGo has no backdrop filter (parity B-65 note).
//
// The dialog must be built on the UI thread. Cleanup is automatic: nothing is
// retained once *Open is false.
func Dialog(c *ui.Context, p DialogProps) DialogResult {
	var res DialogResult
	if p.Open == nil {
		return res
	}
	rectKey := rectID("dialog", p.RectKey, p.Key)
	wasOpen := *p.Open
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	env := theme.Of(cc)
	w, h := cc.Size()
	box := DialogGeometry(p.Variant, w, h)
	compact := DialogCompact(w)

	closeClicked := false
	var panelRect, backRect ui.Rect
	d := ui.DialogBase(cc, p.Open, func(backdrop, panel ui.Element) {
		backdrop.Background(env.P.Overlay)
		fadeIn, pop := dialogTransitions(env)
		backdrop.Transition(fadeIn)
		panelRect, backRect = panel.Bounds(), backdrop.Bounds()

		sh := tokens.ShadowDialogLarge
		if p.Variant == DialogSmall {
			sh = tokens.ShadowDialogSmall
		}
		panel.Width(box.Width).MaxHeight(box.MaxHeight).Background(env.P.SurfaceRaised).
			Border(tokens.BorderWidth, env.P.Border).Radius(tokens.Radius).Clip().
			Shadow(sh.X, sh.Y, sh.Blur, sh.Spread, sh.Resolve(env.P)).
			Role(ui.RoleDialog).Label(p.Title).Shrink(1).Transition(pop)
		if box.Height > 0 {
			panel.Height(box.Height)
		}
		if p.Description != "" {
			panel.Description(p.Description)
		}
		if p.Variant == DialogSmall {
			closeClicked = smallDialogBody(cc, env, p, panel)
			return
		}
		panel.Column().Children(func() {
			if dialogHeading(cc, env, p, compact) {
				closeClicked = true
			}
			if p.Tabs != nil {
				tabs := *p.Tabs
				if tabs.Gutter == 0 {
					tabs.Gutter = tokens.SettingsGutter
					if compact {
						tabs.Gutter = tokens.SettingsGutterCompact
					}
				}
				Tabs(cc, tabs)
			}
			dialogBody(cc, env, p, compact, box)
			dialogFooter(cc, env, p, compact)
			// The accent bar is absolute and last, so it draws above the heading.
			if p.Variant != DialogSmall {
				ui.Box(cc).Absolute().Top(0).Left(0).Width(tokens.DialogAccentBarWidth).
					Height(tokens.DialogAccentBarHeight).Background(env.P.Accent).IgnoreInput(true)
			}
		})
	})

	res.Panel, res.Backdrop = panelRect, backRect
	if wasOpen {
		dismissed := d.Dismissed()
		switch {
		case dismissed && p.Persistent:
			*p.Open = true
		case dismissed:
			res.Closed = CloseDismiss
		case closeClicked:
			*p.Open = false
			res.Closed = CloseButton
		}
	}
	res.Shown = *p.Open
	if p.Opener != nil {
		// A tiny absolute node carries "was open" from frame to frame; it takes no room and is invisible to assistive technology.
		marker := ui.Box(cc.Key("opener-marker")).Absolute().Size(0, 0).IgnoreInput(true).AccessHidden(true)
		st := ui.Local(marker, "opener-focus", func() openerFocus { return openerFocus{} })
		now := cc.Now()
		if st.was && !res.Shown {
			st.frames, st.until, st.requested = openerFocusFrames, now.Add(openerFocusWindow), false
		}
		st.was = res.Shown
		switch {
		case res.Shown:
			st.frames = 0
		case st.frames > 0:
			st.frames--
			over := st.frames == 0 || now.After(st.until)
			switch {
			case p.Opener.Focused(cc):
				over = true // MyGo (or an earlier request) already put it back
			case cc.Root().FocusWithin():
				// something has the focus: the screen's own request, the user, or the dialog still leaving. Never take it.
			case !st.requested:
				// nothing has the focus: the focus MyGo restores did not land (the opener was rebuilt). Ask once.
				p.Opener.Focus(cc)
				st.requested = true
			}
			if over {
				if st.requested {
					p.Opener.CancelFocus(cc) // never leave a request armed: it would fire when the opener comes back much later
				}
				st.frames = 0
			} else {
				cc.AnimationFrame()
			}
		}
	}
	if res.Shown {
		p.Rects.Set(rectKey, panelRect)
		p.Rects.Set(rectKey+".backdrop", backRect)
	} else {
		p.Rects.Remove(rectKey)
		p.Rects.Remove(rectKey + ".backdrop")
	}
	return res
}

// openerFocus is the memory of Dialog.Opener: whether the dialog was shown in the last frame, and how many more frames
// the focus is asked for.
type openerFocus struct {
	was       bool
	frames    int
	until     time.Time
	requested bool
}

// openerFocusFrames and openerFocusWindow bound how long Dialog.Opener watches after the dialog closed (frames or time, whichever
// ends first); it asks at most once, only while nothing has the focus, and cancels its own request when the window ends.
const (
	openerFocusFrames = 8
	openerFocusWindow = 500 * time.Millisecond
)

// dialogHeading builds .dialog-heading and reports a press on the close
// button.
func dialogHeading(c *ui.Context, env theme.Env, p DialogProps, compact bool) (closed bool) {
	side := tokens.DialogBodySide
	top := tokens.DialogHeadingTop
	if p.Variant == DialogSettings {
		side = tokens.SettingsGutter
		if compact {
			side = tokens.SettingsGutterCompact
		}
	}
	bottom := tokens.DialogHeadingPaddingBottom
	if compact {
		side, top = tokens.DialogCompactPadding, tokens.DialogCompactPadding
		if p.Variant != DialogNarrow {
			// .dialog-heading,.dialog-body{padding:21px} at <= 680; only the
			// narrow dialog's heading keeps 20 at the bottom.
			bottom = tokens.DialogCompactPadding
		}
	}
	if env.Compact {
		side, top, bottom = tokens.CompactDialogPad, tokens.CompactDialogPad, tokens.CompactDialogHeadingBottom
	}
	style := tokens.DialogTitleLarge
	if p.TitleStyle != nil {
		style = *p.TitleStyle
	}
	if p.Variant == DialogSettings && p.TitleStyle == nil {
		style.LineHeight = tokens.DialogSettingsTitleLineHeight
	}
	ui.Row(c).Shrink(0).AlignItems(ui.Start).Justify(ui.SpaceBetween).Gap(tokens.DialogHeadingGap).
		Padding(top, side, bottom, side).Children(func() {
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			Text(c, p.Title, style).TextColor(env.P.BrandInk).Role(ui.RoleHeading).Level(1)
			if p.Description != "" {
				Text(c, p.Description, tokens.DialogDescription).TextColor(env.P.TextMuted).
					Margin(tokens.DialogDescriptionGap, 0, 0, 0)
			}
		})
		if p.CloseLabel != "" {
			closed = dialogClose(c, env, p.CloseLabel, p.CloseDisabled, tokens.DialogCloseSize, tokens.DialogCloseIcon, tokens.OutlineOffsetSupport, false)
		}
	})
	return closed
}

// dialogClose draws the ghost close button (.dialog-close, 30 x 30, muted, hover
// --ui-hover) and reports a press on it. size is the box, icon the glyph size.
func dialogClose(c *ui.Context, env theme.Env, label string, disabled bool, size, icon, outlineOffset float32, small bool) bool {
	e := ui.ButtonBase(c.Key("dialog-close"))
	st := stateOf(e, disabled)
	bg := ui.Transparent
	if st.Hovered {
		bg = env.P.Hover
	}
	e = e.Label(label).Radius(tokens.Radius).Width(size).Height(size).Shrink(0).Center().Disabled(disabled).
		FocusRing(false).Background(fade(e, env, "bg", bg)).TextColor(env.P.TextMuted)
	if !disabled {
		e = e.Cursor(ui.CursorPointer)
	}
	if st.Focus {
		e = supportOutline(e, env, outlineOffset)
		if small {
			e = e.FocusRingColor(env.P.Focus)
		}
	}
	e.Children(func() { ui.Icon(c, IconX).FontSize(icon).Shrink(0) })
	return e.Clicked() && !disabled
}

// dialogBody builds the scrolling .dialog-body, with the tab panel fade.
func dialogBody(c *ui.Context, env theme.Env, p DialogProps, compact bool, box DialogBox) {
	if p.Body == nil && p.Actions == nil {
		return
	}
	side, vert := tokens.DialogBodySide, tokens.DialogBodyPaddingY
	if p.Variant == DialogSettings {
		side = tokens.SettingsGutter
		if compact {
			side = tokens.SettingsGutterCompact
		}
	}
	if compact {
		side, vert = tokens.DialogCompactPadding, tokens.DialogCompactPadding
	}
	if env.Compact {
		side, vert = tokens.CompactDialogPad, tokens.CompactDialogPad
	}
	if p.BodyBleed {
		side, vert = 0, 0
	}
	bottom := vert
	if p.FormBody {
		vert, bottom = 0, tokens.DialogFormPaddingBottom
		if compact {
			bottom = tokens.DialogFormPaddingBottomCompact
		}
	}
	sc := ui.Scroll(c.Key("dialog-body")).Shrink(1).MinHeight(0)
	if box.Height > 0 {
		sc = sc.Grow(1) // flex: 1 1 0 in the fixed-height settings dialog
	}
	sc.Children(func() {
		col := c
		if p.Tabs != nil && p.Tabs.Selected != nil {
			col = c.Key(*p.Tabs.Selected) // keyed panel: the fade restarts on a new tab
		}
		panel := ui.Column(col).Padding(vert, side, bottom, side)
		if p.ScrollbarGutter > 0 {
			panel = panel.Margin(0, p.ScrollbarGutter, 0, 0)
		}
		if p.Tabs != nil {
			tr := ui.ElementTransition{Duration: tokens.TabsPanelFadeDuration, Ease: tokens.Ease, Enter: &ui.Motion{}}
			if env.ReduceMotion {
				tr.Duration = -1
			}
			panel = panel.Transition(tr)
		}
		panel.Children(func() {
			if p.Body != nil {
				p.Body()
			}
			dialogActions(c, p)
		})
	})
}

// dialogActions builds the stacked action buttons of Dialog.Actions.
func dialogActions(c *ui.Context, p DialogProps) {
	if p.Actions == nil {
		return
	}
	gap, top := tokens.DialogActionsGap, tokens.DialogActionsTop
	if theme.Of(c).Compact {
		gap, top = tokens.CompactDialogActionsGap, tokens.CompactDialogActionsTop
	}
	ui.Column(c.Key("dialog-actions")).AlignItems(ui.Stretch).Gap(gap).
		Margin(top, 0, 0, 0).Children(p.Actions)
}

// dialogFooter builds .dialog-footer: note on the left, buttons on the right.
func dialogFooter(c *ui.Context, env theme.Env, p DialogProps, compact bool) {
	if p.Footer == nil && p.FooterNote == "" {
		return
	}
	side, vert := tokens.DialogBodySide, tokens.DialogFooterVertical
	noteMax := tokens.DialogFooterNoteMaxWidth
	if p.Variant == DialogSettings {
		side = tokens.SettingsGutter
	}
	if compact {
		side, vert = tokens.DialogCompactPadding, tokens.DialogFooterCompactY
		noteMax = tokens.DialogFooterNoteMaxCompact
	}
	if env.Compact {
		side, vert = tokens.CompactDialogPad, tokens.CompactDialogFooterY
	}
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(tokens.DialogFooterGap).
		Padding(vert, side).Background(env.P.SurfaceMuted).BorderWidth(tokens.BorderWidth, 0, 0, 0).BorderColor(env.P.Border).Children(func() {
		if p.FooterNote != "" {
			Text(c, p.FooterNote, tokens.DialogFooterNote).TextColor(env.P.TextMuted).MaxWidth(noteMax).Shrink(1)
		} else {
			ui.Box(c).Shrink(1) // keeps the buttons on the right
		}
		if p.Footer != nil {
			ui.Row(c).Shrink(0).Gap(tokens.DialogFooterButtonGap).AlignItems(ui.Center).Justify(ui.End).Children(p.Footer)
		}
	})
}

// smallDialogBody builds the small dialog: padding 26, title 18 / 600,
// description 13 / 1.6, the close button absolute in the corner. It reports a
// press on the close button.
func smallDialogBody(c *ui.Context, env theme.Env, p DialogProps, panel ui.Element) (closed bool) {
	pad := tokens.DialogSmallPadding
	if env.Compact {
		pad = tokens.CompactDialogPad
	}
	panel.Column().Padding(pad).Children(func() {
		sc := ui.Scroll(c.Key("dialog-body")).Shrink(1).MinHeight(0)
		sc.Children(func() {
			ui.Column(c).Children(func() {
				Text(c, p.Title, tokens.DialogSmallTitle).TextColor(env.P.Text).
					Margin(0, tokens.DialogSmallTitleMarginEnd, tokens.DialogSmallTitleMarginBot, 0).Role(ui.RoleHeading).Level(1)
				if p.Description != "" {
					Text(c, p.Description, tokens.DialogSmallDescription).TextColor(env.P.TextMuted)
				}
				if p.Body != nil {
					p.Body()
				}
				dialogActions(c, p)
			})
		})
		// Absolute offsets count from the padding box, as CSS top/right do.
		if p.CloseLabel == "" {
			return // a dialog without a close control (the clear history dialog)
		}
		size := tokens.DialogSmallCloseIcon + 2*tokens.DialogSmallClosePadding
		ui.Box(c).Absolute().Top(tokens.DialogSmallCloseInset).
			Right(tokens.DialogSmallCloseInset).Children(func() {
			closed = dialogClose(c, env, p.CloseLabel, p.CloseDisabled, size, tokens.DialogSmallCloseIcon, tokens.OutlineOffsetSelect, true)
		})
	})
	return closed
}

// dialogTransitions returns the backdrop fade and the panel pop of a dialog:
// opacity over MotionDuration in, MotionExit out; the panel also scales from
// and back to MotionDialogScale (0.985, ui-spec 1.8 and 1.10). Under reduced
// motion both are immediate (a negative duration).
func dialogTransitions(env theme.Env) (fade, pop ui.ElementTransition) {
	fade = ui.ElementTransition{Duration: tokens.MotionDuration, ExitDuration: tokens.MotionExit, Ease: tokens.Ease, Enter: &ui.Motion{}, Exit: &ui.Motion{}}
	pop = ui.ElementTransition{Duration: tokens.MotionDuration, ExitDuration: tokens.MotionExit, Ease: tokens.Ease, Shadows: true,
		Enter: &ui.Motion{Scale: tokens.MotionDialogScale}, Exit: &ui.Motion{Scale: tokens.MotionDialogScale}}
	if env.ReduceMotion {
		fade.Duration, fade.ExitDuration = -1, -1
		pop.Duration, pop.ExitDuration = -1, -1
	}
	return fade, pop
}
