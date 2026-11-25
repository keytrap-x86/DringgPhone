// Package tokens holds the DringgPhone design tokens as Go values. The visual
// language is deliberately the one of the Dringg design system: the values of
// theme.css are copied unchanged.
//
// tokens_gen.go is generated from design/ (theme.css, brand.css,
// brand/brand.json): colors per theme, the 4 px radius, motion durations and
// easings, font stacks and brand geometry. spec.go holds the values that only
// exist in the ui-spec (shadows, spacing, z-layers, type scale, focus ring,
// hard-coded colors), each with its section. fonts.go registers Geist.
//
// Never hand-edit tokens_gen.go: run `go generate ./internal/tokens`.
package tokens

//go:generate go run ./gen
