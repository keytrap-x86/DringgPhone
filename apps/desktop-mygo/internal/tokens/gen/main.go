// Command gen writes tokens_gen.go from the design inputs of this module:
// design/theme.css (colors, radius, motion, font stacks), design/brand.css
// (brand colors) and design/brand/brand.json (badge geometry).
//
// It reads them through dringgphone/desktop/design.Assets, the embedded copy
// the app ships, so the generated file cannot drift from a stale path. Run it with `go generate ./internal/tokens` (or
// `go run ./internal/tokens/gen`). It fails on every token it does not know,
// on a var() it cannot resolve, and on a color that has no dark value, so a
// change to theme.css can never be skipped silently.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"os"
	"regexp"
	"strconv"
	"strings"

	"dringgphone/desktop/design"
)

func main() {
	out := flag.String("o", "tokens_gen.go", "output file")
	check := flag.Bool("check", false, "fail when the output file is stale instead of writing it")
	flag.Parse()
	src, err := generate()
	if err != nil {
		fmt.Fprintln(os.Stderr, "tokens:", err)
		os.Exit(1)
	}
	if *check {
		current, err := os.ReadFile(*out)
		if err != nil || !bytes.Equal(current, src) {
			fmt.Fprintln(os.Stderr, "tokens: tokens_gen.go is stale; run go generate ./internal/tokens")
			os.Exit(1)
		}
		return
	}
	if err := os.WriteFile(*out, src, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "tokens:", err)
		os.Exit(1)
	}
}

// colorFields maps every color custom property to its Go field, in the
// order of theme.css. A property missing here makes the generator fail.
var colorFields = []struct{ css, field string }{
	{"--ui-brand-ink", "BrandInk"}, {"--ui-on-brand-ink", "OnBrandInk"},
	{"--ui-surface", "Surface"}, {"--ui-surface-raised", "SurfaceRaised"}, {"--ui-surface-muted", "SurfaceMuted"},
	{"--ui-text", "Text"}, {"--ui-text-secondary", "TextSecondary"}, {"--ui-text-muted", "TextMuted"},
	{"--ui-border", "Border"}, {"--ui-border-strong", "BorderStrong"},
	{"--ui-accent", "Accent"}, {"--ui-accent-hover", "AccentHover"}, {"--ui-accent-soft", "AccentSoft"},
	{"--ui-accent-border", "AccentBorder"}, {"--ui-on-accent", "OnAccent"}, {"--ui-info", "Info"},
	{"--ui-success", "Success"}, {"--ui-success-soft", "SuccessSoft"}, {"--ui-success-border", "SuccessBorder"},
	{"--ui-warning", "Warning"}, {"--ui-warning-soft", "WarningSoft"}, {"--ui-warning-border", "WarningBorder"},
	{"--ui-danger", "Danger"}, {"--ui-danger-soft", "DangerSoft"}, {"--ui-danger-border", "DangerBorder"},
	{"--ui-danger-solid", "DangerSolid"}, {"--ui-on-danger", "OnDanger"},
	{"--ui-hover", "Hover"}, {"--ui-overlay", "Overlay"}, {"--ui-shadow-color", "ShadowColor"},
	{"--ui-dialog-shadow", "DialogShadow"}, {"--ui-texture-dot", "TextureDot"},
	{"--ui-toggle-track", "ToggleTrack"}, {"--ui-toggle-thumb", "ToggleThumb"}, {"--ui-toggle-on", "ToggleOn"}, {"--ui-focus", "Focus"}, {"--ui-selection", "Selection"},
	{"--ui-scrollbar-track", "ScrollbarTrack"}, {"--ui-scrollbar-thumb", "ScrollbarThumb"},
	{"--ui-scrollbar-thumb-hover", "ScrollbarThumbHover"}, {"--ui-scrollbar-thumb-active", "ScrollbarThumbActive"},
	// DringgPhone call tokens (docs/ui-spec.md 9).
	{"--ui-success-solid", "SuccessSolid"}, {"--ui-on-success", "OnSuccess"},
	{"--ui-call-live", "CallLive"}, {"--ui-call-live-soft", "CallLiveSoft"}, {"--ui-call-live-border", "CallLiveBorder"},
	{"--ui-call-held", "CallHeld"}, {"--ui-call-held-soft", "CallHeldSoft"}, {"--ui-call-held-border", "CallHeldBorder"},
	{"--ui-call-ringing", "CallRinging"}, {"--ui-call-ringing-soft", "CallRingingSoft"}, {"--ui-call-ringing-border", "CallRingingBorder"},
	{"--ui-call-ended", "CallEnded"}, {"--ui-call-ended-soft", "CallEndedSoft"}, {"--ui-call-ended-border", "CallEndedBorder"},
	// Avatar tones (DringgPhone): six subtle tints for the initials discs.
	{"--ui-avatar-tone-1", "AvatarTone1"}, {"--ui-avatar-tone-2", "AvatarTone2"}, {"--ui-avatar-tone-3", "AvatarTone3"},
	{"--ui-avatar-tone-4", "AvatarTone4"}, {"--ui-avatar-tone-5", "AvatarTone5"}, {"--ui-avatar-tone-6", "AvatarTone6"},
}

// constantColors are the theme-independent colors of theme.css (the macOS
// window dots). Their values are the same in both themes.
var constantColors = []struct{ css, field string }{
	{"--ui-window-close", "WindowClose"}, {"--ui-window-minimise", "WindowMinimise"},
	{"--ui-window-fullscreen", "WindowFullscreen"}, {"--ui-window-symbol", "WindowSymbol"},
	{"--ui-window-border", "WindowBorder"},
}

// ignored lists custom properties the port deliberately does not generate.
var ignored = map[string]string{
	"--ui-grid-size":           "console.css only (ui-spec 1.1, 8.16)",
	"--ui-display-font":        "equal to --ui-font; font-synthesis is a web setting",
	"--ui-brand-cobalt":        "brand.json carries the badge color",
	"--ui-brand-white":         "brand.json carries the mark color",
	"--background":             "shadcn alias; the Ui* tokens carry the values",
	"--foreground":             "alias",
	"--card":                   "alias",
	"--card-foreground":        "alias",
	"--popover":                "alias",
	"--popover-foreground":     "alias",
	"--primary":                "alias",
	"--primary-foreground":     "alias",
	"--secondary":              "alias",
	"--secondary-foreground":   "alias",
	"--muted":                  "alias",
	"--muted-foreground":       "alias",
	"--accent":                 "alias",
	"--accent-foreground":      "alias",
	"--destructive":            "alias",
	"--border":                 "alias",
	"--input":                  "alias",
	"--ring":                   "alias",
	"--scrollbar-track":        "alias",
	"--scrollbar-thumb":        "alias",
	"--scrollbar-thumb-hover":  "alias",
	"--scrollbar-thumb-active": "alias",
}

var (
	blockRE   = regexp.MustCompile(`(?s)([^{}]+)\{([^{}]*)\}`)
	declRE    = regexp.MustCompile(`(--[A-Za-z0-9-]+)\s*:\s*([^;]+);`)
	varRE     = regexp.MustCompile(`^var\((--[A-Za-z0-9-]+)\)$`)
	hexRE     = regexp.MustCompile(`^#([0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	commentRE = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

type scope map[string]string

func parse(css string) (light, dark, shared scope) {
	css = commentRE.ReplaceAllString(css, "")
	light, dark, shared = scope{}, scope{}, scope{}
	for _, m := range blockRE.FindAllStringSubmatch(css, -1) {
		head := m[1]
		if i := strings.LastIndex(head, ";"); i >= 0 {
			head = head[i+1:] // skip @import lines before the first rule
		}
		selector := strings.Join(strings.Fields(head), " ")
		var target scope
		switch {
		case strings.Contains(selector, `[data-theme="dark"]`):
			target = dark
		case selector == `:root, :root[data-theme="light"]`:
			target = light
		case selector == `:root, :root[data-theme]`, selector == `:root`:
			target = shared
		default:
			continue // h1, h2... rules
		}
		for _, d := range declRE.FindAllStringSubmatch(m[2], -1) {
			target[d[1]] = strings.TrimSpace(d[2])
		}
	}
	return
}

func resolve(name string, chain ...scope) (string, error) {
	for depth := 0; depth < 8; depth++ {
		var value string
		found := false
		for _, s := range chain {
			if v, ok := s[name]; ok {
				value, found = v, true
				break
			}
		}
		if !found {
			return "", fmt.Errorf("unresolved token %s", name)
		}
		m := varRE.FindStringSubmatch(value)
		if m == nil {
			if strings.Contains(value, "var(") {
				return "", fmt.Errorf("%s: unsupported value %q", name, value)
			}
			return value, nil
		}
		name = m[1]
	}
	return "", fmt.Errorf("var() cycle at %s", name)
}

func hexLiteral(name, v string) (string, error) {
	if !hexRE.MatchString(v) {
		return "", fmt.Errorf("%s: %q is not #rrggbb or #rrggbbaa", name, v)
	}
	return strings.ToLower(v), nil
}

func generate() ([]byte, error) {
	themeCSS, err := design.Assets.ReadFile("theme.css")
	if err != nil {
		return nil, err
	}
	brandCSS, err := design.Assets.ReadFile("brand.css")
	if err != nil {
		return nil, err
	}
	brandJSON, err := design.Assets.ReadFile("brand/brand.json")
	if err != nil {
		return nil, err
	}
	light, dark, shared := parse(string(themeCSS))
	_, _, brandShared := parse(string(brandCSS))
	for k, v := range brandShared {
		shared[k] = v
	}

	// Every property must be known, and lights must have a dark twin.
	known := map[string]bool{}
	for _, f := range colorFields {
		known[f.css] = true
	}
	for _, f := range constantColors {
		known[f.css] = true
	}
	for _, k := range []string{"--ui-font", "--ui-mono-font", "--radius", "--ui-motion-fast", "--ui-motion-duration",
		"--ui-motion-exit", "--ui-motion-ease", "--ui-motion-slide-duration", "--ui-motion-slide-ease",
		"--ui-motion-press-scale", "--ui-motion-dialog-scale"} {
		known[k] = true
	}
	for _, s := range []scope{light, dark, shared} {
		for k := range s {
			if _, skip := ignored[k]; !known[k] && !skip {
				return nil, fmt.Errorf("theme.css defines %s, which the generator does not map; add it to colorFields or ignored", k)
			}
		}
	}
	for _, f := range colorFields {
		if _, ok := light[f.css]; !ok {
			return nil, fmt.Errorf("%s has no light value", f.css)
		}
		if _, ok := dark[f.css]; !ok {
			return nil, fmt.Errorf("%s has no dark value", f.css)
		}
	}

	var b bytes.Buffer
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	w("// Code generated by internal/tokens/gen from design; DO NOT EDIT.\n\n")
	w("package tokens\n\nimport \"github.com/egoist/mygo/ui\"\n\n")
	w("// Palette is the set of theme colors of design/theme.css (ui-spec 1.1).\n")
	w("// Light is the :root block, Dark the :root[data-theme=\"dark\"] block.\ntype Palette struct {\n")
	for _, f := range colorFields {
		w("\t%s ui.Color // %s\n", f.field, f.css)
	}
	w("}\n\n")
	for _, p := range []struct {
		name string
		s    scope
	}{{"Light", light}, {"Dark", dark}} {
		w("// %s is the %s palette.\nvar %s = Palette{\n", p.name, strings.ToLower(p.name), p.name)
		for _, f := range colorFields {
			v, err := resolve(f.css, p.s, shared)
			if err != nil {
				return nil, err
			}
			v, err = hexLiteral(f.css, v)
			if err != nil {
				return nil, err
			}
			w("\t%s: ui.Hex(%q),\n", f.field, v)
		}
		w("}\n\n")
	}
	w("// Colors that are the same in both themes (theme.css, macOS window dots).\nvar (\n")
	for _, f := range constantColors {
		v, err := resolve(f.css, shared)
		if err != nil {
			return nil, err
		}
		if v, err = hexLiteral(f.css, v); err != nil {
			return nil, err
		}
		w("\t%s = ui.Hex(%q) // %s\n", f.field, v, f.css)
	}
	w(")\n\n")

	// Radius, motion.
	radius, err := resolve("--radius", shared, light)
	if err != nil {
		return nil, err
	}
	r, err := cssLength(radius)
	if err != nil {
		return nil, err
	}
	w("// Radius is --radius in DIPs (0.25rem at 16px): every control, card, dialog and menu.\nconst Radius float32 = %s\n\n", num(r))
	w("// Motion tokens (theme.css; ui-spec 1.8).\nconst (\n")
	for _, d := range []struct{ css, name string }{
		{"--ui-motion-fast", "MotionFast"}, {"--ui-motion-duration", "MotionDuration"},
		{"--ui-motion-exit", "MotionExit"}, {"--ui-motion-slide-duration", "MotionSlideDuration"},
	} {
		v, err := resolve(d.css, shared, light)
		if err != nil {
			return nil, err
		}
		ms, err := cssMillis(v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.css, err)
		}
		w("\t%s = %d * time.Millisecond // %s\n", d.name, ms, d.css)
	}
	w(")\n\n")
	for _, d := range []struct{ css, name string }{{"--ui-motion-press-scale", "MotionPressScale"}, {"--ui-motion-dialog-scale", "MotionDialogScale"}} {
		v, err := resolve(d.css, shared, light)
		if err != nil {
			return nil, err
		}
		f, err := strconv.ParseFloat(v, 32)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.css, err)
		}
		w("// %s is %s.\nconst %s float32 = %s\n\n", d.name, d.css, d.name, num(f))
	}
	for _, d := range []struct{ css, name string }{{"--ui-motion-ease", "MotionEase"}, {"--ui-motion-slide-ease", "MotionSlideEase"}} {
		v, err := resolve(d.css, shared, light)
		if err != nil {
			return nil, err
		}
		c, err := cubicBezier(v)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", d.css, err)
		}
		w("// %s is %s as control points; ui.CubicBezier(%s...) makes the easing.\nvar %s = [4]float32{%s}\n\n", d.name, d.css, d.name, d.name, c)
	}
	w("// Easings built from the control points above.\nvar (\n\tEase = ui.CubicBezier(MotionEase[0], MotionEase[1], MotionEase[2], MotionEase[3])\n\tSlideEase = ui.CubicBezier(MotionSlideEase[0], MotionSlideEase[1], MotionSlideEase[2], MotionSlideEase[3])\n)\n\n")

	// Font stacks.
	for _, d := range []struct{ css, name string }{{"--ui-font", "FontSansStack"}, {"--ui-mono-font", "FontMonoStack"}} {
		v, err := resolve(d.css, shared, light)
		if err != nil {
			return nil, err
		}
		var parts []string
		for _, p := range strings.Split(v, ",") {
			parts = append(parts, strconv.Quote(strings.Trim(strings.TrimSpace(p), `"`)))
		}
		w("// %s is %s as written in theme.css, generic families included.\nvar %s = []string{%s}\n\n", d.name, d.css, d.name, strings.Join(parts, ", "))
	}

	// Brand.
	var brand struct {
		Color string `json:"color"`
		White string `json:"white"`
		Badge struct {
			ReferenceSize float64 `json:"referenceSize"`
			CornerRadius  float64 `json:"cornerRadius"`
		} `json:"badge"`
	}
	if err := json.Unmarshal(brandJSON, &brand); err != nil {
		return nil, err
	}
	cobalt, err := hexLiteral("brand.json color", brand.Color)
	if err != nil {
		return nil, err
	}
	white, err := hexLiteral("brand.json white", brand.White)
	if err != nil {
		return nil, err
	}
	w("// Brand geometry (design/brand/brand.json, design/brand.css).\nvar (\n\tBrandCobalt = ui.Hex(%q)\n\tBrandWhite  = ui.Hex(%q)\n)\n\n", cobalt, white)
	w("const (\n\t// BadgeReferenceSize is the 96-unit vector reference of the mark.\n\tBadgeReferenceSize float32 = %s\n", num(brand.Badge.ReferenceSize))
	w("\t// BadgeCornerRadius is the badge radius in DIPs at any size (the shared radius, not scaled).\n\tBadgeCornerRadius float32 = %s\n", num(brand.Badge.CornerRadius))
	w(")\n")

	out := bytes.ReplaceAll(b.Bytes(), []byte("import \"github.com/egoist/mygo/ui\""), []byte("import (\n\t\"time\"\n\n\t\"github.com/egoist/mygo/ui\"\n)"))
	formatted, err := format.Source(out)
	if err != nil {
		return nil, fmt.Errorf("format: %w\n%s", err, out)
	}
	return formatted, nil
}

func num(f float64) string { return strconv.FormatFloat(f, 'g', -1, 32) }

func cssLength(v string) (float64, error) {
	switch {
	case strings.HasSuffix(v, "rem"):
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "rem"), 64)
		return f * 16, err
	case strings.HasSuffix(v, "px"):
		return strconv.ParseFloat(strings.TrimSuffix(v, "px"), 64)
	}
	return 0, fmt.Errorf("unsupported length %q", v)
}

func cssMillis(v string) (int, error) {
	if !strings.HasSuffix(v, "ms") {
		return 0, fmt.Errorf("unsupported duration %q", v)
	}
	return strconv.Atoi(strings.TrimSuffix(v, "ms"))
}

func cubicBezier(v string) (string, error) {
	if !strings.HasPrefix(v, "cubic-bezier(") || !strings.HasSuffix(v, ")") {
		return "", fmt.Errorf("unsupported easing %q", v)
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(v, "cubic-bezier("), ")"), ",")
	if len(parts) != 4 {
		return "", fmt.Errorf("easing %q needs four numbers", v)
	}
	out := make([]string, 4)
	for i, p := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 32)
		if err != nil {
			return "", err
		}
		out[i] = num(f)
	}
	return strings.Join(out, ", "), nil
}
