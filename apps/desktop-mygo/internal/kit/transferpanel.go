package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// TransferPanelProps describes the inline transfer panel of the call surface
// (docs/ui-spec.md 4.6). It is a layout: the application passes builders for
// the mode Segmented, the SearchField, the result rows and the destination
// DialField, so the panel owns no state and no behaviour beyond its frame, its
// error line and its footer.
type TransferPanelProps struct {
	// Title is "Transfer Alice Martin"; CloseLabel names the X button (required).
	Title, CloseLabel string
	// Mode builds the Blind/Attended Segmented, Search the contact search,
	// Results the result rows (TransferResultRow; the app limits them to
	// tokens.TransferMaxResult, 8, and the list scrolls past four rows),
	// Destination the destination field. Any may be nil.
	Mode, Search, Results, Destination func()
	// ResultsLabel names the results list for assistive technology ("Contacts").
	ResultsLabel string
	// Error is the inline error under the destination ("Enter a number or a
	// SIP address"), an alert; empty shows none.
	Error string
	// CancelLabel and ConfirmLabel are the footer buttons ("Cancel", "Transfer"
	// or "Call to consult"). ConfirmDisabled disables the confirm button;
	// DisabledReason is the line that says why ("Finish the consultation
	// first"), shown as status text and as the tooltip. Busy shows a spinner in
	// the confirm button ("Transferring...").
	CancelLabel, ConfirmLabel string
	ConfirmDisabled, Busy     bool
	DisabledReason            string
	// Width is the panel's width; below 400 the footer buttons share the row
	// equally. Zero uses the window width.
	Width float32
	Key   any
}

// TransferPanelResult is what the panel reports for one frame.
type TransferPanelResult struct {
	Close, Cancel, Confirm bool
	Rect                   ui.Rect
}

// panelFrame draws the flat card of a panel and calls body inside it.
func panelFrame(c *ui.Context, env theme.Env, key any, label string, tone CallTone, body func()) ui.Element {
	cc := c
	if key != nil {
		cc = c.Key(key)
	}
	t := CallToneColors(env, tone)
	bg, border := env.P.Surface, env.P.Border
	if tone != ToneNone {
		bg, border = t.Soft, t.Border
	}
	e := ui.Column(cc).AlignSelf(ui.Stretch).Padding(tokens.TransferPad).Gap(tokens.TransferGap).Radius(tokens.Radius).Role(ui.RoleGroup).Label(label).
		Background(bg).Border(tokens.BorderWidth, border).TextColor(env.P.Text)
	e.Children(body)
	return e
}

// TransferPanel draws the panel; build it every frame. Escape and focus
// restore are the application's (the panel is non-modal).
func TransferPanel(c *ui.Context, p TransferPanelProps) TransferPanelResult {
	var res TransferPanelResult
	env := theme.Of(c)
	w := p.Width
	if w == 0 {
		ww, _ := c.Size()
		w = ww
	}
	f := panelFrame(c, env, p.Key, p.Title, ToneNone, func() {
		ui.Row(c.Key("head")).AlignItems(ui.Center).Gap(tokens.CallGapNormal).Children(func() {
			Text(c, p.Title, tokens.CardTitle).Grow(1).Shrink(1).MinWidth(0).MaxLines(2).Role(ui.RoleHeading)
			if BarButton(c, BarButtonProps{Key: "close", AccessLabel: p.CloseLabel, Tooltip: p.CloseLabel, Icon: IconX, IconSize: 16, Width: 28, Height: 28}).Clicked() {
				res.Close = true
			}
		})
		for i, f := range [4]func(){p.Mode, p.Search, p.Results, p.Destination} {
			if f == nil {
				continue
			}
			if i == 2 {
				// The results scroll past four rows.
				ScrollArea(c, ScrollProps{MaxHeight: tokens.TransferResultsMH, Label: p.ResultsLabel}, func() {
					ui.Column(c.Key("results")).AlignSelf(ui.Stretch).Gap(tokens.TransferResultGap).Children(f)
				}).Shrink(0)
				continue
			}
			ui.Column(c.Key(i)).AlignSelf(ui.Stretch).Gap(tokens.CallGapNormal).Children(f)
			if i == 3 && p.Error != "" {
				ui.Row(c.Key("error")).AlignItems(ui.Center).Gap(tokens.CallGapMid).Margin(-tokens.CallGapSmall, 0, 0, 0).Role(ui.RoleAlert).Label(p.Error).TextColor(env.P.Danger).Children(func() {
					ui.Icon(c, IconCircleAlert).FontSize(tokens.StateIconSize).Shrink(0)
					Text(c, p.Error, tokens.CallCaption).Shrink(1).MinWidth(0)
				})
			}
		}
		if p.ConfirmDisabled && p.DisabledReason != "" {
			Text(c, p.DisabledReason, tokens.CallCaption).TextColor(env.P.TextSecondary).Role(ui.RoleStatus)
		}
		foot := ui.Row(c.Key("foot")).AlignSelf(ui.Stretch).Gap(tokens.CallActionGap)
		if w >= tokens.TransferWideWidth {
			foot = foot.Justify(ui.End)
		} else {
			// Narrow: full-width buttons, the confirm button first (a long label such
			// as "Appeler pour consulter" needs the whole width).
			foot = foot.Column().AlignItems(ui.Stretch).Reverse()
		}
		foot.Children(func() {
			cancel := Button(c, ButtonProps{Key: "cancel", Label: p.CancelLabel, Variant: VariantGhost})
			confirm := Button(c, ButtonProps{Key: "confirm", Label: p.ConfirmLabel, Disabled: p.ConfirmDisabled || p.Busy, Busy: p.Busy})
			if p.ConfirmDisabled && p.DisabledReason != "" {
				confirm.Description(p.DisabledReason)
			}
			res.Cancel = cancel.Clicked()
			res.Confirm = confirm.Clicked() && !p.ConfirmDisabled && !p.Busy
		})
	})
	res.Rect = f.Bounds()
	return res
}

// TransferResultProps describes one result row of the contact search.
type TransferResultProps struct {
	// Name and Detail (the number or address, mono) are already translated or
	// sanitised; AccessLabel defaults to Name.
	Name, Detail, AccessLabel string
	Selected                  bool
	Key                       any
}

// TransferResultRow draws a contact result row and reports a press: an avatar,
// the name and the mono address, an accent border when selected.
func TransferResultRow(c *ui.Context, p TransferResultProps) bool {
	env := theme.Of(c)
	e := ui.ButtonBase(c.Key(p.Key))
	st := stateOf(e, false)
	bg, border := env.P.Surface, env.P.Border
	switch {
	case p.Selected:
		bg, border = env.P.AccentSoft, env.P.Accent
	case st.Hovered:
		bg = env.P.Hover
	}
	name := p.AccessLabel
	if name == "" {
		name = p.Name
	}
	e = e.Label(name).AccessSelected(p.Selected).AlignSelf(ui.Stretch).MinHeight(tokens.TransferResultH).Shrink(0).AlignItems(ui.Center).Gap(tokens.SuggestionGap).
		Padding(4, tokens.SuggestionRowPadX).Radius(tokens.Radius).FocusRing(false).Cursor(ui.CursorPointer).
		Background(fade(e, env, "bg", bg)).Border(tokens.BorderWidth, fade(e, env, "border", border))
	if st.Focus {
		e = supportOutline(e, env, tokens.OutlineOffsetInset)
	}
	e.Children(func() {
		Avatar(c, AvatarProps{Key: "av", Name: p.Name, Size: tokens.AvatarMedium})
		ui.Column(c.Key("t")).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			Text(c, p.Name, tokens.SuggestionName).SingleLine()
			if p.Detail != "" {
				Text(c, p.Detail, tokens.SuggestionAddress).TextColor(env.P.TextSecondary).TruncateMiddle().SingleLine()
			}
		})
		if p.Selected {
			ui.Icon(c, IconCheck).FontSize(tokens.ActionIconSize).Shrink(0).TextColor(env.P.Accent)
		}
	})
	return e.Clicked()
}

// ConsultPanelProps describes the "consulting" variant of the panel
// (docs/ui-spec.md 4.5): an attended transfer is in progress, the original
// call is on hold, and the user decides.
type ConsultPanelProps struct {
	// Title is "Consultation with Carl Dupont"; Subtitle "Alice Martin on
	// hold"; Duration the consultation call's time, DurationLabel its name.
	Title, Subtitle, Duration, DurationLabel string
	// Status is the status line ("Calling...", "Ready", "Transferring...",
	// "Failed: ...").
	Status CallStatus
	// CompleteLabel and ReturnLabel are the buttons ("Complete transfer",
	// "Return to Alice"). CompleteDisabled is true until the phase is Ready and
	// while busy; ReturnDisabled while completing.
	CompleteLabel, ReturnLabel       string
	CompleteDisabled, ReturnDisabled bool
	// Controls builds the consultation call's own row (CallRow or the Mute,
	// Hold, Hang up buttons); nil shows none.
	Controls func()
	Width    float32
	Key      any
}

// ConsultPanelResult is what the consulting panel reports.
type ConsultPanelResult struct {
	Complete, Return bool
	Rect             ui.Rect
}

// ConsultPanel draws the consulting panel: title and time, subtitle, status
// line, "Complete transfer" (accent) and "Return" (secondary) buttons, and the
// slot for the second call's controls.
func ConsultPanel(c *ui.Context, p ConsultPanelProps) ConsultPanelResult {
	var res ConsultPanelResult
	env := theme.Of(c)
	f := panelFrame(c, env, p.Key, p.Title, ToneHeld, func() {
		ui.Row(c.Key("head")).AlignItems(ui.Center).Gap(tokens.CallGapNormal).Children(func() {
			Text(c, p.Title, tokens.CardTitle).Grow(1).Shrink(1).MinWidth(0).MaxLines(2).Role(ui.RoleHeading)
			if p.Duration != "" {
				t := Text(c, p.Duration, tokens.CallTimerSmall).SingleLine().Shrink(0).Role(ui.RoleTimer)
				if p.DurationLabel != "" {
					t.Label(p.DurationLabel)
				}
			}
		})
		if p.Subtitle != "" {
			Text(c, p.Subtitle, tokens.CallCaption).TextColor(env.P.TextSecondary).Margin(-tokens.CallGapMid, 0, 0, 0)
		}
		statusLine(c, env, p.Status, tokens.CallState, "status")
		ui.Column(c.Key("buttons")).AlignSelf(ui.Stretch).Gap(tokens.CallActionGap).Children(func() {
			done := Button(c, ButtonProps{Key: "complete", Label: p.CompleteLabel, Icon: IconArrowRightLeft, Disabled: p.CompleteDisabled}).AlignSelf(ui.Stretch)
			back := Button(c, ButtonProps{Key: "return", Label: p.ReturnLabel, Variant: VariantSecondary, Disabled: p.ReturnDisabled}).AlignSelf(ui.Stretch)
			res.Complete = done.Clicked() && !p.CompleteDisabled
			res.Return = back.Clicked() && !p.ReturnDisabled
		})
		if p.Controls != nil {
			ui.Column(c.Key("controls")).AlignSelf(ui.Stretch).Gap(tokens.CallGapSmall).Children(p.Controls)
		}
	})
	res.Rect = f.Bounds()
	return res
}
