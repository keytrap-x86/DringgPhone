package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"dringgphone/desktop/internal/kit"
	"dringgphone/desktop/internal/theme"
	"dringgphone/desktop/internal/tokens"
)

const appName = "DringgPhone"

// placeholderGap is the spacing of the throwaway placeholder only; real views take
// their numbers from internal/tokens.
const placeholderGap float32 = 16

// placeholder is the one view of the foundations build: the app name, the
// badge and a kit button that proves input reaches kit components. State is read
// and written on the UI thread only.
type placeholder struct {
	themes *theme.Manager
	clicks int
}

func (p *placeholder) view(c *ui.Context) {
	env := p.themes.Apply(c) // first line of every root view
	ui.Column(c).Fill().Center().Gap(placeholderGap).Background(env.P.Surface).TextColor(env.P.Text).Children(func() {
		kit.BrandBadge(c, 56)
		kit.Text(c, appName, tokens.PageTitle)
		label := "Placeholder"
		if p.clicks > 0 {
			label = fmt.Sprintf("Clicked %d", p.clicks)
		}
		if kit.Button(c, kit.ButtonProps{Label: label}).Clicked() {
			p.clicks++
		}
	})
}
