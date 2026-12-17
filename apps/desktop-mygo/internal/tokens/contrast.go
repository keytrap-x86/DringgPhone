package tokens

// High contrast (A-51). The web design answers the system setting with CSS
// forced-colors rules: borders and scrollbar thumbs take the text color,
// accents take the system highlight and the title bar texture is hidden. MyGo reports the setting as
// ui.Preferences.HighContrast but has no system color keywords, so the
// native app derives a palette from the brand one: the same hues, with every
// border, secondary text and scrollbar thumb at full text contrast.

// ContrastPalette returns p with borders, secondary and muted text, the
// accent border, the call-state borders and the scrollbar thumbs at full strength. Surfaces,
// accent and status colors keep their value (they already meet contrast).
func ContrastPalette(p Palette) Palette {
	p.TextSecondary = p.Text
	p.TextMuted = p.Text
	p.Border = p.Text
	p.BorderStrong = p.Text
	p.AccentBorder = p.Text
	// The focus colour of a text field is the accent at full strength: the dark mid blue is 2.7:1 on the lighter field fill the
	// high-contrast dark palette has (its strong border is the text colour).
	p.Focus = p.Accent
	p.ScrollbarThumb = p.Text
	p.ScrollbarThumbHover = p.Text
	p.ScrollbarThumbActive = p.Text
	// Call-state outlines (live, held, ringing, ended, failed, the incoming
	// card's border) are tints in the regular palettes, 1.2:1 to 2:1 against the
	// surface: in high contrast a card is told by a full-strength outline, in the
	// colour of its state's text (ended: the primary text).
	p.CallLiveBorder = p.CallLive
	p.CallHeldBorder = p.CallHeld
	p.CallRingingBorder = p.CallRinging
	p.CallEndedBorder = p.Text
	p.SuccessBorder = p.Success
	p.WarningBorder = p.Warning
	p.DangerBorder = p.Danger
	return p
}

// LightContrast and DarkContrast are the high-contrast palettes. They are
// derived once; code selects them with PaletteFor.
var (
	LightContrast = ContrastPalette(Light)
	DarkContrast  = ContrastPalette(Dark)
)

// PaletteFor returns the palette of an appearance and contrast setting.
func PaletteFor(dark, highContrast bool) *Palette {
	switch {
	case dark && highContrast:
		return &DarkContrast
	case dark:
		return &Dark
	case highContrast:
		return &LightContrast
	}
	return &Light
}
