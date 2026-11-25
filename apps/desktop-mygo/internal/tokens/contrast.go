package tokens

// High contrast (A-51). The original answers the system setting with CSS
// forced-colors rules (home.css:112, app.css:23, WindowControls.svelte:65,
// SlidingTabIndicator.svelte:77, HomeTitlebar.svelte:117): borders and
// scrollbar thumbs take the text color, accents take the system highlight and
// the title bar texture is hidden. MyGo reports the setting as
// ui.Preferences.HighContrast but has no system color keywords, so the
// native app derives a palette from the brand one: the same hues, with every
// border, secondary text and scrollbar thumb at full text contrast.

// ContrastPalette returns p with borders, secondary and muted text, the
// accent border and the scrollbar thumbs at the primary text color. Surfaces,
// accent and status colors keep their value (they already meet contrast).
func ContrastPalette(p Palette) Palette {
	p.TextSecondary = p.Text
	p.TextMuted = p.Text
	p.Border = p.Text
	p.BorderStrong = p.Text
	p.AccentBorder = p.Text
	p.ScrollbarThumb = p.Text
	p.ScrollbarThumbHover = p.Text
	p.ScrollbarThumbActive = p.Text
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
