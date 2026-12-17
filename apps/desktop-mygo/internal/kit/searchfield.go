package kit

import (
	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

// SearchFieldProps describes a list search (docs/ui-spec.md 4.7, 4.8, 8.2).
type SearchFieldProps struct {
	// Value is the search text, owned by the caller (required).
	Value *string
	// Placeholder shows while empty; AccessLabel names the field (required);
	// ClearLabel names the clear button ("Clear search", required).
	Placeholder, AccessLabel, ClearLabel string
	// Shortcut is the key hint shown at the end while the field is empty and
	// not focused ("Ctrl+F"); empty shows none.
	Shortcut string
	// ResultsLabel is read after the name by assistive technology ("3 results");
	// empty says nothing.
	ResultsLabel string
	// PassEmptyEscape lets Escape propagate to parent containers (such as an inline
	// TransferPanel) when the search field is already empty instead of blurring to a sink.
	PassEmptyEscape bool
	// Loading turns the search icon into a spinner (a search under way).
	Loading   bool
	Disabled  bool
	AutoFocus bool
	Key       any
}

// SearchFieldResult is what a search field reports for one frame.
type SearchFieldResult struct {
	// Changed: the text changed in this frame by typing, paste, the clear
	// button or Escape.
	Changed bool
	// Cleared: the clear button or Escape emptied a non-empty field.
	Cleared bool
	// Blurred: Escape was pressed on an empty field, and the focus left it (it
	// moved to an invisible stop right after the field, so Tab goes on to the
	// next control; MyGo has no "no focus" call).
	Blurred bool
	// Focused: the field has the keyboard focus.
	Focused bool
	// Submitted: Enter was pressed in the field.
	Submitted bool
	Rect      ui.Rect
}

// searchState is the plain state shared with OnTextKey, which runs between frames.
type searchState struct{ cleared, blur bool }

// SearchField is a single-line input with a leading search icon, a clear
// button that shows while there is text, an optional shortcut hint, and
// Escape that clears first, then leaves the field. The field keeps its place
// in the tree whatever the state, so typing never loses the focus.
func SearchField(c *ui.Context, p SearchFieldProps) SearchFieldResult {
	var res SearchFieldResult
	if p.Value == nil {
		return res
	}
	cc := c
	if p.Key != nil {
		cc = c.Key(p.Key)
	}
	env := theme.Of(cc)
	fieldH := tokens.SearchFieldHeight
	if sc := textScale(c); sc > 1 {
		need := float32(int(tokens.InputText.Size*sc*1.35 + 2*tokens.InputPaddingY + 4))
		if need > fieldH {
			fieldH = need
		}
	}
	box := ui.Box(cc).WidthPercent(100).MinWidth(0).Shrink(1).Height(fieldH)
	res.Rect = box.Bounds()
	box.Children(func() {
		var field ui.Element
		field = Input(c, InputProps{Key: "field", Value: p.Value, Variant: InputSearch, Height: fieldH, Placeholder: p.Placeholder,
			AccessLabel: p.AccessLabel, Disabled: p.Disabled, AutoFocus: p.AutoFocus, NoSuggestions: true})
		st := ui.Local(field, "search", func() searchState { return searchState{} })
		// The shortcut hint shows while the field is empty and unfocused, if the
		// placeholder still fits beside it: at a narrow width the cap goes first.
		hint := p.Shortcut != "" && *p.Value == ""
		if hint {
			room := res.Rect.W - tokens.SearchFieldPadStart - tokens.SearchFieldPadEnd - tokens.SearchFieldHintReserve
			if res.Rect.W > 0 && measureLine(c, p.Placeholder, tokens.InputText) > room {
				hint = false
			}
		}
		right := tokens.SearchFieldPadEnd + tokens.SearchFieldClear
		if hint {
			right = tokens.SearchFieldPadEnd + tokens.SearchFieldHintReserve // the placeholder stops before the hint
		}
		field = field.Padding(tokens.InputPaddingY, right, tokens.InputPaddingY, tokens.SearchFieldPadStart).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEscape || k.Mods != 0 {
					return false
				}
				if k.Text() != "" {
					k.SetText("")
					st.cleared = true
					return true
				}
				if p.PassEmptyEscape {
					return false
				}
				st.blur = true
				return true
			})
		field = field.Search()
		if p.ResultsLabel != "" {
			field = field.Description(p.ResultsLabel)
		}
		if env.HighContrast && field.Focused() {
			hcInputOutline(c, env)
		}
		icon := ui.Box(c.Key("icon")).Absolute().Left(tokens.SearchFieldIconLeft).Top((fieldH-tokens.SearchFieldIcon)/2).
			Size(tokens.SearchFieldIcon, tokens.SearchFieldIcon).IgnoreInput(true).AccessHidden(true).TextColor(env.P.TextMuted)
		icon.Children(func() {
			if p.Loading {
				Spinner(c, tokens.SearchFieldIcon)
			} else {
				ui.Icon(c, IconSearch).FontSize(tokens.SearchFieldIcon)
			}
		})
		// The trailing slot: the clear button with text, the shortcut hint without.
		slot := ui.Row(c.Key("end")).Absolute().Right(tokens.SearchFieldPadEnd).Top(0).Bottom(0).AlignItems(ui.Center).Gap(tokens.SearchFieldHintGap)
		slot.Children(func() {
			switch {
			case *p.Value != "":
				cl := BarButton(c, BarButtonProps{Key: "clear", AccessLabel: p.ClearLabel, Tooltip: p.ClearLabel, Icon: IconX, IconSize: tokens.SearchFieldClearIcon,
					Width: tokens.SearchFieldClear, Height: tokens.SearchFieldClear, Disabled: p.Disabled})
				if cl.Clicked() {
					*p.Value = ""
					st.cleared = true
					field.Focus()
				}
			case hint && !field.Focused():
				KeyCaps(c, []string{p.Shortcut}, "hint")
			}
		})
		sink := ui.Box(c.Key("blur-sink")).Size(0, 0).Focusable().TabStop(false).AccessHidden(true)
		res.Focused = field.Focused()
		res.Submitted = field.Submitted()
		res.Changed = field.Changed()
		if st.cleared {
			st.cleared = false
			res.Changed, res.Cleared = true, true
		}
		if st.blur {
			st.blur = false
			sink.Focus()
			res.Blurred = true
		}
	})
	return res
}
