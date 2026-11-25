// Package design bundles the design inputs of the desktop app: the color,
// radius, motion and font tokens (theme.css, copied unchanged from the Dringg
// design system so both apps share one visual language), the DringgPhone brand
// numbers and handset mark, and the Geist fonts with their licences.
//
// internal/tokens/gen reads theme.css, brand.css and brand/brand.json from
// here; internal/tokens registers the fonts from here.
package design

import "embed"

// Assets contains the token sources, the brand mark, the fonts and their
// licence notices. Consumers must not replace them with app-local copies.
//
//go:embed theme.css brand.css brand/mark.svg brand/brand.json fonts/geist-latin.ttf fonts/geist-mono-latin.ttf fonts/geist-LICENSE.txt fonts/geist-mono-LICENSE.txt
var Assets embed.FS
