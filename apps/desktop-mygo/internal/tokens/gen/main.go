// Command gen writes typed design token files for Go (Desktop), Kotlin (Android),
// and Swift (Apple shared / iOS) from the canonical JSON specification in
// docs/design/tokens.json.
//
// Usage:
//
//	go run ./internal/tokens/gen           # verify WCAG 2.x contrast and write all platform files
//	go run ./internal/tokens/gen --check   # verify WCAG 2.x contrast and fail if any generated file is stale
//	go run ./internal/tokens/gen -o <file> # write only Desktop tokens_gen.go to <file> (used by go test)
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/format"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type tokenSpec struct {
	SchemaVersion int       `json:"schemaVersion"`
	Description   string    `json:"description"`
	Brand         brandSpec `json:"brand"`
	Spacing       struct {
		S0  float64 `json:"s0"`
		S1  float64 `json:"s1"`
		S2  float64 `json:"s2"`
		S3  float64 `json:"s3"`
		S4  float64 `json:"s4"`
		S5  float64 `json:"s5"`
		S6  float64 `json:"s6"`
		S8  float64 `json:"s8"`
		S10 float64 `json:"s10"`
		S12 float64 `json:"s12"`
	} `json:"spacing"`
	Radii struct {
		Control float64 `json:"control"`
		SM      float64 `json:"sm"`
		MD      float64 `json:"md"`
		LG      float64 `json:"lg"`
		XL      float64 `json:"xl"`
		Pill    float64 `json:"pill"`
	} `json:"radii"`
	Motion struct {
		InstantMs      int        `json:"instantMs"`
		FastMs         int        `json:"fastMs"`
		DurationMs     int        `json:"durationMs"`
		BaseMs         int        `json:"baseMs"`
		ExitMs         int        `json:"exitMs"`
		SlowMs         int        `json:"slowMs"`
		SlideDurationMs int       `json:"slideDurationMs"`
		RingMs         int        `json:"ringMs"`
		RingMinOpacity float64    `json:"ringMinOpacity"`
		PressScale     float64    `json:"pressScale"`
		DialogScale    float64    `json:"dialogScale"`
		Ease           [4]float64 `json:"ease"`
		SlideEase      [4]float64 `json:"slideEase"`
		StandardCurve  [4]float64 `json:"standardCurve"`
	} `json:"motion"`
	Colors struct {
		Shared    map[string]colorPair `json:"shared"`
		Desktop   map[string]colorPair `json:"desktop"`
		Constants map[string]string    `json:"constants"`
	} `json:"colors"`
	DesktopFonts struct {
		Sans []string `json:"sans"`
		Mono []string `json:"mono"`
	} `json:"desktopFonts"`
}

type brandSpec struct {
	Cobalt string `json:"cobalt"`
	White  string `json:"white"`
	Badge  struct {
		ReferenceSize float64 `json:"referenceSize"`
		CornerRadius  float64 `json:"cornerRadius"`
	} `json:"badge"`
}

type colorPair struct {
	Light   string `json:"light"`
	Dark    string `json:"dark"`
	HCLight string `json:"hcLight,omitempty"`
	HCDark  string `json:"hcDark,omitempty"`
}

var hexRE = regexp.MustCompile(`^#([0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)

func main() {
	tokensPath := flag.String("tokens", "", "path to canonical docs/design/tokens.json (auto-discovered if empty)")
	out := flag.String("o", "", "output file for desktop tokens_gen.go only (if set, only that file is written/checked)")
	check := flag.Bool("check", false, "verify WCAG 2.x contrast and fail when any generated file is stale")
	flag.Parse()

	root, specPath, err := locateSpec(*tokensPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tokens:", err)
		os.Exit(1)
	}
	spec, err := loadSpec(specPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tokens:", err)
		os.Exit(1)
	}
	if err := validateSpec(spec); err != nil {
		fmt.Fprintln(os.Stderr, "tokens:", err)
		os.Exit(1)
	}
	if err := verifyContrast(spec); err != nil {
		fmt.Fprintln(os.Stderr, "tokens: WCAG 2.x contrast check failed:\n", err)
		os.Exit(1)
	}

	if *out != "" {
		src, err := generateDesktopTokens(spec)
		if err != nil {
			fmt.Fprintln(os.Stderr, "tokens:", err)
			os.Exit(1)
		}
		if *check {
			current, err := os.ReadFile(*out)
			if err != nil || !bytes.Equal(current, src) {
				fmt.Fprintf(os.Stderr, "tokens: %s is stale; run go run ./internal/tokens/gen\n", *out)
				os.Exit(1)
			}
			return
		}
		if err := os.WriteFile(*out, src, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "tokens:", err)
			os.Exit(1)
		}
		return
	}

	outputs := []struct {
		rel string
		fn  func(*tokenSpec) ([]byte, error)
	}{
		{"apps/desktop-mygo/internal/tokens/tokens_gen.go", generateDesktopTokens},
		{"apps/desktop-mygo/internal/core/present/design.go", generateDesktopPresentDesign},
		{"apps/android/core-logic/src/main/kotlin/org/dringg/app/core/design/Tokens.kt", generateKotlinTokens},
		{"apps/apple-shared/Sources/DringgAppCore/DesignSystem/Colors.swift", generateSwiftColors},
		{"apps/apple-shared/Sources/DringgAppCore/DesignSystem/Tokens.swift", generateSwiftTokens},
	}

	var stale []string
	for _, target := range outputs {
		src, err := target.fn(spec)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tokens: generating %s: %v\n", target.rel, err)
			os.Exit(1)
		}
		fullPath := filepath.Join(root, target.rel)
		if *check {
			current, err := os.ReadFile(fullPath)
			if err != nil || !bytes.Equal(current, src) {
				stale = append(stale, target.rel)
			}
			continue
		}
		if err := os.WriteFile(fullPath, src, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "tokens: writing %s: %v\n", target.rel, err)
			os.Exit(1)
		}
	}
	if *check && len(stale) > 0 {
		fmt.Fprintf(os.Stderr, "tokens: generated files are stale (%s); run `go run ./internal/tokens/gen`\n", strings.Join(stale, ", "))
		os.Exit(1)
	}
}

func locateSpec(explicit string) (root, specPath string, err error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", "", err
		}
		// Assume docs/design/tokens.json -> repo root is two levels up from docs/design.
		return filepath.Clean(filepath.Join(filepath.Dir(abs), "..", "..")), abs, nil
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	for {
		cand := filepath.Join(dir, "docs", "design", "tokens.json")
		if _, err := os.Stat(cand); err == nil {
			return dir, cand, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", "", errors.New("could not find docs/design/tokens.json in current or parent directories")
		}
		dir = parent
	}
}

func loadSpec(path string) (*tokenSpec, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s tokenSpec
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &s, nil
}

func validateSpec(s *tokenSpec) error {
	if s.SchemaVersion != 1 {
		return fmt.Errorf("unsupported schemaVersion %d", s.SchemaVersion)
	}
	checkHex := func(name, v string) error {
		if !hexRE.MatchString(v) {
			return fmt.Errorf("%s: %q is not #rrggbb or #rrggbbaa", name, v)
		}
		return nil
	}
	if err := checkHex("brand.cobalt", s.Brand.Cobalt); err != nil {
		return err
	}
	if err := checkHex("brand.white", s.Brand.White); err != nil {
		return err
	}
	for k, p := range s.Colors.Shared {
		if err := checkHex("shared."+k+".light", p.Light); err != nil {
			return err
		}
		if err := checkHex("shared."+k+".dark", p.Dark); err != nil {
			return err
		}
		if p.HCLight != "" {
			if err := checkHex("shared."+k+".hcLight", p.HCLight); err != nil {
				return err
			}
		}
		if p.HCDark != "" {
			if err := checkHex("shared."+k+".hcDark", p.HCDark); err != nil {
				return err
			}
		}
	}
	for k, p := range s.Colors.Desktop {
		if err := checkHex("desktop."+k+".light", p.Light); err != nil {
			return err
		}
		if err := checkHex("desktop."+k+".dark", p.Dark); err != nil {
			return err
		}
	}
	for k, v := range s.Colors.Constants {
		if err := checkHex("constants."+k, v); err != nil {
			return err
		}
	}
	for _, f := range sharedColorOrder {
		if _, ok := s.Colors.Shared[f.key]; !ok {
			return fmt.Errorf("missing shared color %q", f.key)
		}
	}
	return nil
}

type rgb struct{ r, g, b float64 }

func parseRGB(hex string) (rgb, error) {
	h := strings.TrimPrefix(hex, "#")
	if len(h) != 6 && len(h) != 8 {
		return rgb{}, fmt.Errorf("invalid hex %q", hex)
	}
	rv, err := strconv.ParseUint(h[0:2], 16, 8)
	if err != nil {
		return rgb{}, err
	}
	gv, err := strconv.ParseUint(h[2:4], 16, 8)
	if err != nil {
		return rgb{}, err
	}
	bv, err := strconv.ParseUint(h[4:6], 16, 8)
	if err != nil {
		return rgb{}, err
	}
	return rgb{float64(rv) / 255, float64(gv) / 255, float64(bv) / 255}, nil
}

func relativeLuminance(c rgb) float64 {
	lin := func(v float64) float64 {
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(c.r) + 0.7152*lin(c.g) + 0.0722*lin(c.b)
}

func contrastRatio(a, b rgb) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func mixRGB(fg, bg rgb, fraction float64) rgb {
	// Matches Android Colors.tint integer truncation so the check is exact.
	mixCh := func(a, b float64) float64 {
		v := b + (a-b)*fraction
		if v < 0 {
			v = 0
		} else if v > 1 {
			v = 1
		}
		return float64(int(v*255)) / 255.0
	}
	return rgb{mixCh(fg.r, bg.r), mixCh(fg.g, bg.g), mixCh(fg.b, bg.b)}
}

func verifyContrast(s *tokenSpec) error {
	var errs []string
	check := func(mode, desc, fgHex, bgHex string, min float64) {
		fg, err := parseRGB(fgHex)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s %s: %v", mode, desc, err))
			return
		}
		bg, err := parseRGB(bgHex)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s %s: %v", mode, desc, err))
			return
		}
		if r := contrastRatio(fg, bg); r < min {
			errs = append(errs, fmt.Sprintf("%s: %s (%s on %s) = %.2f:1, want >= %.1f:1", mode, desc, fgHex, bgHex, r, min))
		}
	}

	for _, dark := range []bool{false, true} {
		mode := "light"
		pillFrac := 0.06
		if dark {
			mode = "dark"
			pillFrac = 0.18
		}
		getShared := func(k string) string {
			p := s.Colors.Shared[k]
			if dark {
				return p.Dark
			}
			return p.Light
		}
		getDesk := func(k string) string {
			p := s.Colors.Desktop[k]
			if dark {
				return p.Dark
			}
			return p.Light
		}

		bg := getShared("bg")
		surface := getShared("surface")
		raised := getShared("surface-raised")
		sunken := getShared("surface-sunken")

		for _, tok := range []string{"text", "text-secondary", "text-tertiary"} {
			v := getShared(tok)
			check(mode, tok+" on bg", v, bg, 4.5)
			check(mode, tok+" on surface", v, surface, 4.5)
			check(mode, tok+" on surface-sunken", v, sunken, 4.5)
		}
		for _, tok := range []string{"text", "text-secondary", "accent"} {
			check(mode, tok+" on surface-raised", getShared(tok), raised, 4.5)
		}
		for _, tok := range []string{"accent", "state-ok", "state-warn", "state-error", "state-incoming", "state-ended", "destructive"} {
			check(mode, tok+" on surface", getShared(tok), surface, 4.5)
		}
		check(mode, "on-accent on accent", getShared("on-accent"), getShared("accent"), 4.5)
		check(mode, "on-destructive on destructive", getShared("on-destructive"), getShared("destructive"), 4.5)
		check(mode, "on-danger on danger-solid", getDesk("on-danger"), getDesk("danger-solid"), 4.5)
		check(mode, "on-success on success-solid", getDesk("on-success"), getDesk("success-solid"), 4.5)
		check(mode, "on-brand-ink on brand-ink", getDesk("on-brand-ink"), getDesk("brand-ink"), 4.5)
		check(mode, "text on accent-subtle", getShared("text"), getShared("accent-subtle"), 4.5)
		check(mode, "accent on accent-subtle", getShared("accent"), getShared("accent-subtle"), 4.5)
		check(mode, "text on selection", getShared("text"), getDesk("selection"), 4.5)

		// Non-text UI borders & focus rings (>= 3.0:1).
		borderStrong := getShared("border-strong")
		focus := getShared("focus")
		for _, surf := range []struct{ name, hex string }{
			{"bg", bg}, {"surface", surface}, {"surface-raised", raised}, {"surface-sunken", sunken},
		} {
			check(mode, "border-strong on "+surf.name, borderStrong, surf.hex, 3.0)
			check(mode, "focus on "+surf.name, focus, surf.hex, 3.0)
			check(mode, "toggle-track on "+surf.name, getDesk("toggle-track"), surf.hex, 3.0)
			check(mode, "toggle-on on "+surf.name, getDesk("toggle-on"), surf.hex, 3.0)
		}
		check(mode, "toggle-thumb on toggle-track", getDesk("toggle-thumb"), getDesk("toggle-track"), 3.0)
		check(mode, "toggle-thumb on toggle-on", getDesk("toggle-thumb"), getDesk("toggle-on"), 3.0)

		// Desktop soft state tints.
		check(mode, "state-ok on success-soft", getShared("state-ok"), getDesk("success-soft"), 4.5)
		check(mode, "state-warn on warning-soft", getShared("state-warn"), getDesk("warning-soft"), 4.5)
		check(mode, "state-error on danger-soft", getShared("state-error"), getDesk("danger-soft"), 4.5)
		check(mode, "state-incoming on call-ringing-soft", getShared("state-incoming"), getDesk("call-ringing-soft"), 4.5)

		// Mobile tinted state pills.
		surfRGB, _ := parseRGB(surface)
		for _, st := range []string{"state-ok", "state-warn", "state-error", "state-incoming", "state-ended"} {
			fgRGB, _ := parseRGB(getShared(st))
			tintBG := mixRGB(fgRGB, surfRGB, pillFrac)
			if r := contrastRatio(fgRGB, tintBG); r < 4.5 {
				errs = append(errs, fmt.Sprintf("%s: %s on tinted pill = %.2f:1, want >= 4.5:1", mode, st, r))
			}
		}

		// Avatar tones.
		for i := 1; i <= 6; i++ {
			k := fmt.Sprintf("avatar-tone-%d", i)
			check(mode, "text on "+k, getShared("text"), getDesk(k), 4.5)
		}
	}

	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "\n"))
	}
	return nil
}

// desktopColorFields defines the exact field order of tokens.Palette in Go.
var desktopColorFields = []struct {
	field  string
	css    string
	source string // "shared" or "desktop"
	key    string
}{
	{"BrandInk", "--ui-brand-ink", "desktop", "brand-ink"},
	{"OnBrandInk", "--ui-on-brand-ink", "desktop", "on-brand-ink"},
	{"Surface", "--ui-surface", "shared", "surface"},
	{"SurfaceRaised", "--ui-surface-raised", "shared", "surface-raised"},
	{"SurfaceMuted", "--ui-surface-muted", "shared", "surface-sunken"},
	{"Text", "--ui-text", "shared", "text"},
	{"TextSecondary", "--ui-text-secondary", "shared", "text-secondary"},
	{"TextMuted", "--ui-text-muted", "shared", "text-tertiary"},
	{"Border", "--ui-border", "shared", "border-subtle"},
	{"BorderStrong", "--ui-border-strong", "shared", "border-strong"},
	{"Accent", "--ui-accent", "shared", "accent"},
	{"AccentHover", "--ui-accent-hover", "desktop", "accent-hover"},
	{"AccentSoft", "--ui-accent-soft", "desktop", "accent-soft"},
	{"AccentBorder", "--ui-accent-border", "desktop", "accent-border"},
	{"OnAccent", "--ui-on-accent", "shared", "on-accent"},
	{"Info", "--ui-info", "desktop", "info"},
	{"Success", "--ui-success", "shared", "state-ok"},
	{"SuccessSoft", "--ui-success-soft", "desktop", "success-soft"},
	{"SuccessBorder", "--ui-success-border", "desktop", "success-border"},
	{"Warning", "--ui-warning", "shared", "state-warn"},
	{"WarningSoft", "--ui-warning-soft", "desktop", "warning-soft"},
	{"WarningBorder", "--ui-warning-border", "desktop", "warning-border"},
	{"Danger", "--ui-danger", "shared", "state-error"},
	{"DangerSoft", "--ui-danger-soft", "desktop", "danger-soft"},
	{"DangerBorder", "--ui-danger-border", "desktop", "danger-border"},
	{"DangerSolid", "--ui-danger-solid", "desktop", "danger-solid"},
	{"OnDanger", "--ui-on-danger", "desktop", "on-danger"},
	{"Hover", "--ui-hover", "desktop", "hover"},
	{"Overlay", "--ui-overlay", "desktop", "overlay"},
	{"ShadowColor", "--ui-shadow-color", "desktop", "shadow-color"},
	{"DialogShadow", "--ui-dialog-shadow", "desktop", "dialog-shadow"},
	{"TextureDot", "--ui-texture-dot", "desktop", "texture-dot"},
	{"ToggleTrack", "--ui-toggle-track", "desktop", "toggle-track"},
	{"ToggleThumb", "--ui-toggle-thumb", "desktop", "toggle-thumb"},
	{"ToggleOn", "--ui-toggle-on", "desktop", "toggle-on"},
	{"Focus", "--ui-focus", "shared", "focus"},
	{"Selection", "--ui-selection", "desktop", "selection"},
	{"ScrollbarTrack", "--ui-scrollbar-track", "desktop", "scrollbar-track"},
	{"ScrollbarThumb", "--ui-scrollbar-thumb", "desktop", "scrollbar-thumb"},
	{"ScrollbarThumbHover", "--ui-scrollbar-thumb-hover", "desktop", "scrollbar-thumb-hover"},
	{"ScrollbarThumbActive", "--ui-scrollbar-thumb-active", "desktop", "scrollbar-thumb-active"},
	{"SuccessSolid", "--ui-success-solid", "desktop", "success-solid"},
	{"OnSuccess", "--ui-on-success", "desktop", "on-success"},
	{"CallLive", "--ui-call-live", "shared", "state-ok"},
	{"CallLiveSoft", "--ui-call-live-soft", "desktop", "success-soft"},
	{"CallLiveBorder", "--ui-call-live-border", "desktop", "success-border"},
	{"CallHeld", "--ui-call-held", "shared", "state-warn"},
	{"CallHeldSoft", "--ui-call-held-soft", "desktop", "warning-soft"},
	{"CallHeldBorder", "--ui-call-held-border", "desktop", "warning-border"},
	{"CallRinging", "--ui-call-ringing", "shared", "state-incoming"},
	{"CallRingingSoft", "--ui-call-ringing-soft", "desktop", "call-ringing-soft"},
	{"CallRingingBorder", "--ui-call-ringing-border", "desktop", "call-ringing-border"},
	{"CallEnded", "--ui-call-ended", "shared", "state-ended"},
	{"CallEndedSoft", "--ui-call-ended-soft", "shared", "surface-sunken"},
	{"CallEndedBorder", "--ui-call-ended-border", "shared", "border-subtle"},
	{"AvatarTone1", "--ui-avatar-tone-1", "desktop", "avatar-tone-1"},
	{"AvatarTone2", "--ui-avatar-tone-2", "desktop", "avatar-tone-2"},
	{"AvatarTone3", "--ui-avatar-tone-3", "desktop", "avatar-tone-3"},
	{"AvatarTone4", "--ui-avatar-tone-4", "desktop", "avatar-tone-4"},
	{"AvatarTone5", "--ui-avatar-tone-5", "desktop", "avatar-tone-5"},
	{"AvatarTone6", "--ui-avatar-tone-6", "desktop", "avatar-tone-6"},
}

var constantColors = []struct {
	field string
	css   string
	key   string
}{
	{"WindowClose", "--ui-window-close", "window-close"},
	{"WindowMinimise", "--ui-window-minimise", "window-minimise"},
	{"WindowFullscreen", "--ui-window-fullscreen", "window-fullscreen"},
	{"WindowSymbol", "--ui-window-symbol", "window-symbol"},
	{"WindowBorder", "--ui-window-border", "window-border"},
}

var sharedColorOrder = []struct {
	key        string
	kotlinName string
	swiftName  string
}{
	{"bg", "BG", "bg"},
	{"surface", "SURFACE", "surface"},
	{"surface-raised", "SURFACE_RAISED", "surfaceRaised"},
	{"surface-sunken", "SURFACE_SUNKEN", "surfaceSunken"},
	{"border-subtle", "BORDER_SUBTLE", "borderSubtle"},
	{"border-strong", "BORDER_STRONG", "borderStrong"},
	{"text", "TEXT", "text"},
	{"text-secondary", "TEXT_SECONDARY", "textSecondary"},
	{"text-tertiary", "TEXT_TERTIARY", "textTertiary"},
	{"accent", "ACCENT", "accent"},
	{"on-accent", "ON_ACCENT", "onAccent"},
	{"accent-subtle", "ACCENT_SUBTLE", "accentSubtle"},
	{"focus", "FOCUS", "focus"},
	{"state-ok", "STATE_OK", "stateOk"},
	{"state-warn", "STATE_WARN", "stateWarn"},
	{"state-error", "STATE_ERROR", "stateError"},
	{"state-incoming", "STATE_INCOMING", "stateIncoming"},
	{"state-ended", "STATE_ENDED", "stateEnded"},
	{"destructive", "DESTRUCTIVE", "destructive"},
	{"on-destructive", "ON_DESTRUCTIVE", "onDestructive"},
}

func resolveDesktopPair(s *tokenSpec, source, key string) (colorPair, error) {
	if source == "shared" {
		p, ok := s.Colors.Shared[key]
		if !ok {
			return colorPair{}, fmt.Errorf("missing shared color %q", key)
		}
		return p, nil
	}
	p, ok := s.Colors.Desktop[key]
	if !ok {
		return colorPair{}, fmt.Errorf("missing desktop color %q", key)
	}
	return p, nil
}

func generateDesktopTokens(s *tokenSpec) ([]byte, error) {
	var b bytes.Buffer
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	w("// Code generated by internal/tokens/gen from docs/design/tokens.json; DO NOT EDIT.\n\n")
	w("package tokens\n\nimport (\n\t\"time\"\n\n\t\"github.com/egoist/mygo/ui\"\n)\n\n")
	w("// Palette is the set of theme colors from docs/design/tokens.json (ui-spec 1.1).\n")
	w("// Light is the light theme palette, Dark is the dark theme palette.\ntype Palette struct {\n")
	for _, f := range desktopColorFields {
		w("\t%s ui.Color // %s\n", f.field, f.css)
	}
	w("}\n\n")
	for _, tc := range []struct {
		name string
		dark bool
	}{{"Light", false}, {"Dark", true}} {
		w("// %s is the %s palette.\nvar %s = Palette{\n", tc.name, strings.ToLower(tc.name), tc.name)
		for _, f := range desktopColorFields {
			p, err := resolveDesktopPair(s, f.source, f.key)
			if err != nil {
				return nil, err
			}
			v := strings.ToLower(p.Light)
			if tc.dark {
				v = strings.ToLower(p.Dark)
			}
			w("\t%s: ui.Hex(%q),\n", f.field, v)
		}
		w("}\n\n")
	}
	w("// Colors that are the same in both themes (macOS window dots).\nvar (\n")
	for _, f := range constantColors {
		v, ok := s.Colors.Constants[f.key]
		if !ok {
			return nil, fmt.Errorf("missing constant color %q", f.key)
		}
		w("\t%s = ui.Hex(%q) // %s\n", f.field, strings.ToLower(v), f.css)
	}
	w(")\n\n")

	w("// Radius is the shared control corner radius in DIPs (4 px): every control, card, dialog and menu.\nconst Radius float32 = %s\n\n", num(s.Radii.Control))
	w("// Motion tokens (docs/design/tokens.json; ui-spec 1.8).\nconst (\n")
	w("\tMotionFast = %d * time.Millisecond // --ui-motion-fast\n", s.Motion.FastMs)
	w("\tMotionDuration = %d * time.Millisecond // --ui-motion-duration\n", s.Motion.DurationMs)
	w("\tMotionExit = %d * time.Millisecond // --ui-motion-exit\n", s.Motion.ExitMs)
	w("\tMotionSlideDuration = %d * time.Millisecond // --ui-motion-slide-duration\n", s.Motion.SlideDurationMs)
	w(")\n\n")

	w("// MotionPressScale is --ui-motion-press-scale.\nconst MotionPressScale float32 = %s\n\n", num(s.Motion.PressScale))
	w("// MotionDialogScale is --ui-motion-dialog-scale.\nconst MotionDialogScale float32 = %s\n\n", num(s.Motion.DialogScale))
	w("// MotionEase is --ui-motion-ease as control points; ui.CubicBezier(MotionEase...) makes the easing.\nvar MotionEase = [4]float32{%s}\n\n", bezier4(s.Motion.Ease))
	w("// MotionSlideEase is --ui-motion-slide-ease as control points; ui.CubicBezier(MotionSlideEase...) makes the easing.\nvar MotionSlideEase = [4]float32{%s}\n\n", bezier4(s.Motion.SlideEase))
	w("// Easings built from the control points above.\nvar (\n\tEase = ui.CubicBezier(MotionEase[0], MotionEase[1], MotionEase[2], MotionEase[3])\n\tSlideEase = ui.CubicBezier(MotionSlideEase[0], MotionSlideEase[1], MotionSlideEase[2], MotionSlideEase[3])\n)\n\n")

	w("// FontSansStack is --ui-font from docs/design/tokens.json, generic families included.\nvar FontSansStack = []string{%s}\n\n", quoteSlice(s.DesktopFonts.Sans))
	w("// FontMonoStack is --ui-mono-font from docs/design/tokens.json, generic families included.\nvar FontMonoStack = []string{%s}\n\n", quoteSlice(s.DesktopFonts.Mono))

	w("// Brand geometry (docs/design/tokens.json).\nvar (\n\tBrandCobalt = ui.Hex(%q)\n\tBrandWhite  = ui.Hex(%q)\n)\n\n", strings.ToLower(s.Brand.Cobalt), strings.ToLower(s.Brand.White))
	w("const (\n\t// BadgeReferenceSize is the 96-unit vector reference of the mark.\n\tBadgeReferenceSize float32 = %s\n", num(s.Brand.Badge.ReferenceSize))
	w("\t// BadgeCornerRadius is the badge radius in DIPs at any size (the shared radius, not scaled).\n\tBadgeCornerRadius float32 = %s\n", num(s.Brand.Badge.CornerRadius))
	w(")\n")

	formatted, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format tokens_gen.go: %w\n%s", err, b.String())
	}
	return formatted, nil
}

func generateDesktopPresentDesign(s *tokenSpec) ([]byte, error) {
	hexUint := func(k string) (string, string) {
		p := s.Colors.Shared[k]
		return "0x" + strings.ToUpper(strings.TrimPrefix(p.Light, "#")), "0x" + strings.ToUpper(strings.TrimPrefix(p.Dark, "#"))
	}
	okL, okD := hexUint("state-ok")
	warnL, warnD := hexUint("state-warn")
	errL, errD := hexUint("state-error")
	incL, incD := hexUint("state-incoming")
	endL, endD := hexUint("state-ended")

	var b bytes.Buffer
	fmt.Fprintf(&b, `// Code generated by internal/tokens/gen from docs/design/tokens.json; DO NOT EDIT.

package present

// Design values the presentation functions need. Semantic state colour hex values are generated
// from docs/design/tokens.json so Desktop, Android, and iOS stay in sync.

// ColorScheme is the light or dark appearance.
type ColorScheme int

// ColorScheme values.
const (
	ColorSchemeLight ColorScheme = iota
	ColorSchemeDark
)

// ColorToken is a colour token with exact light and dark sRGB hex values (spec section 5).
// The UI layer maps a token to its theme by Name. Comparable.
type ColorToken struct {
	Name  string
	Light uint32
	Dark  uint32
}

// Value is the sRGB hex value of the token in a scheme.
func (t ColorToken) Value(scheme ColorScheme) uint32 {
	if scheme == ColorSchemeDark {
		return t.Dark
	}
	return t.Light
}

// Semantic state colours (spec section 5.2). The presentations build their tokens with
// the unexported functions below, so the exported variables are only a read-only convenience: assigning to one has NO
// effect on any presentation. (They stay variables, not functions, because a struct cannot be a constant and
// internal/platform/tray reads them as values; new code should call [StateColor].)
var (
	ColorStateOK       = colorStateOK()
	ColorStateWarn     = colorStateWarn()
	ColorStateError    = colorStateError()
	ColorStateIncoming = colorStateIncoming()
	ColorStateEnded    = colorStateEnded()
)

func colorStateOK() ColorToken       { return ColorToken{"state-ok", %s, %s} }
func colorStateWarn() ColorToken     { return ColorToken{"state-warn", %s, %s} }
func colorStateError() ColorToken    { return ColorToken{"state-error", %s, %s} }
func colorStateIncoming() ColorToken { return ColorToken{"state-incoming", %s, %s} }
func colorStateEnded() ColorToken    { return ColorToken{"state-ended", %s, %s} }

// StateColorKind names one of the semantic state colours.
type StateColorKind int

// StateColorKind values.
const (
	StateOK StateColorKind = iota
	StateWarn
	StateError
	StateIncoming
	StateEnded
)

// StateColor returns the token of a semantic state colour as a fresh value (nothing shared, nothing assignable). An
// unknown kind is the neutral "ended" colour.
func StateColor(k StateColorKind) ColorToken {
	switch k {
	case StateOK:
		return colorStateOK()
	case StateWarn:
		return colorStateWarn()
	case StateError:
		return colorStateError()
	case StateIncoming:
		return colorStateIncoming()
	}
	return colorStateEnded()
}
`, okL, okD, warnL, warnD, errL, errD, incL, incD, endL, endD)

	formatted, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format present/design.go: %w\n%s", err, b.String())
	}
	return formatted, nil
}

func generateKotlinTokens(s *tokenSpec) ([]byte, error) {
	var b bytes.Buffer
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	w("// Code generated by apps/desktop-mygo/internal/tokens/gen from docs/design/tokens.json; DO NOT EDIT.\n")
	w("package org.dringg.app.core.design\n\n")
	w("import kotlin.math.max\nimport kotlin.math.min\nimport kotlin.math.pow\n\n")
	w("/**\n")
	w(" * Canonical design tokens from docs/design/tokens.json (warm stone neutrals + cobalt accent, 4 dp control radius).\n")
	w(" * The Compose theme is built from these; no view hard-codes a colour or size.\n")
	w(" */\n")
	w("object Space {\n")
	w("    const val S0 = %sf\n", num(s.Spacing.S0))
	w("    const val S1 = %sf\n", num(s.Spacing.S1))
	w("    const val S2 = %sf\n", num(s.Spacing.S2))
	w("    const val S3 = %sf\n", num(s.Spacing.S3))
	w("    const val S4 = %sf\n", num(s.Spacing.S4))
	w("    const val S5 = %sf\n", num(s.Spacing.S5))
	w("    const val S6 = %sf\n", num(s.Spacing.S6))
	w("    const val S8 = %sf\n", num(s.Spacing.S8))
	w("    const val S10 = %sf\n", num(s.Spacing.S10))
	w("    const val S12 = %sf\n", num(s.Spacing.S12))
	w("    val SCALE = listOf(S0, S1, S2, S3, S4, S5, S6, S8, S10, S12)\n")
	w("}\n\n")

	w("object Radius {\n")
	w("    const val SM = %sf\n", num(s.Radii.SM))
	w("    const val MD = %sf\n", num(s.Radii.MD))
	w("    const val LG = %sf\n", num(s.Radii.LG))
	w("    const val XL = %sf\n", num(s.Radii.XL))
	w("    const val PILL = %sf\n", num(s.Radii.Pill))
	w("}\n\n")

	w(`object Stroke {
    const val FOCUS_WIDTH = 2f
    const val FOCUS_OFFSET = 2f
    /** 1 device pixel: 1 / density logical units. */
    fun hairline(displayScale: Float): Float = 1f / max(displayScale, 1f)
}

/** Desktop sizes (kept for the token tests; the Android app uses [MobileSize]). */
object Size {
    const val CONTROL_HEIGHT = 28f
    const val TEXT_INPUT_HEIGHT = 32f
    const val ROW = 36f
    const val ICON = 16f
    const val PILL_HEIGHT = 20f
    const val PILL_DOT = 8f
    const val DIAL_KEY = 64f
    const val AVATAR = 36f
}

/** Android sizes in dp (spec sections 2, 7, 10, 12). */
object MobileSize {
    /** Minimum touch target on Android (spec 12: >= 48 dp). */
    const val TOUCH_TARGET = 48f
    /** ` + "`size-row-mobile`" + `. */
    const val ROW = 56f
    const val ICON = 20f
    const val CALL_CONTROL_ICON = 24f
    /** Account status pill (minimum; grows with the font scale). */
    const val PILL_HEIGHT = 24f
    const val PILL_DOT = 8f
    /** Dial key width/height baseline (64 dp); never smaller than the touch target. */
    const val DIAL_KEY = 64f
    /** Call button height (56 dp). */
    const val CALL_BUTTON_HEIGHT = 56f
    /** In-call controls in a 3 x 2 grid, each at least 56 dp. */
    const val CALL_CONTROL = 56f
    /** Incoming-call banner buttons: at least 48 dp. */
    const val BANNER_BUTTON = 48f
    /** Initials badge next to account and caller names. */
    const val AVATAR = 40f
    const val GUTTER = 16f
    /** Tablet uses the two-pane layout from this width. */
    const val TABLET_BREAKPOINT = 600f
    /** Bottom navigation entries in order (spec layout table; Settings is the fourth). */
    val NAVIGATION_ITEMS = listOf("Keypad", "Calls", "History", "Settings")
}

enum class FontWeight(val value: Int) { Regular(400), Medium(500), Semibold(600) }

/** A type-scale role. Sizes in sp on Android. */
data class TypeStyle(val name: String, val size: Float, val lineHeight: Float, val weight: FontWeight, val tabularFigures: Boolean)

/** Desktop type scale (spec section 3). */
object Typography {
    val CAPTION = TypeStyle("caption", 11f, 16f, FontWeight.Regular, false)
    val LABEL = TypeStyle("label", 12f, 16f, FontWeight.Medium, false)
    val BODY = TypeStyle("body", 13f, 20f, FontWeight.Regular, false)
    val TITLE = TypeStyle("title", 15f, 20f, FontWeight.Semibold, false)
    val HEADING = TypeStyle("heading", 20f, 28f, FontWeight.Semibold, false)
    val DISPLAY = TypeStyle("display", 28f, 36f, FontWeight.Regular, true)
    val ALL = listOf(CAPTION, LABEL, BODY, TITLE, HEADING, DISPLAY)
}

/** Mobile type scale (spec section 3, "Mobile size/line"); Android maps the roles to Material type roles. */
object MobileTypography {
    val CAPTION = TypeStyle("caption", 12f, 16f, FontWeight.Regular, false)
    val LABEL = TypeStyle("label", 13f, 18f, FontWeight.Medium, false)
    val BODY = TypeStyle("body", 16f, 22f, FontWeight.Regular, false)
    val TITLE = TypeStyle("title", 17f, 24f, FontWeight.Semibold, false)
    val HEADING = TypeStyle("heading", 22f, 28f, FontWeight.Semibold, false)
    val DISPLAY = TypeStyle("display", 34f, 40f, FontWeight.Regular, true)
    val ALL = listOf(CAPTION, LABEL, BODY, TITLE, HEADING, DISPLAY)
    /** Spec section 3, Android row: the Material role each token maps to. */
    val MATERIAL_ROLE = mapOf(
        "label" to "labelMedium", "body" to "bodyLarge", "title" to "titleMedium",
        "heading" to "headlineSmall", "display" to "displaySmall", "caption" to "bodySmall",
    )
}

data class Motion(val name: String, val milliseconds: Int, val curve: List<Float>)

object MotionTokens {
`)
	stdCurve := fmt.Sprintf("listOf(%sf, %sf, %sf, %sf)",
		num(s.Motion.StandardCurve[0]), num(s.Motion.StandardCurve[1]),
		num(s.Motion.StandardCurve[2]), num(s.Motion.StandardCurve[3]))
	w("    val INSTANT = Motion(\"motion-instant\", %d, listOf(0f, 0f, 1f, 1f))\n", s.Motion.InstantMs)
	w("    val FAST = Motion(\"motion-fast\", %d, %s)\n", s.Motion.FastMs, stdCurve)
	w("    val BASE = Motion(\"motion-base\", %d, %s)\n", s.Motion.BaseMs, stdCurve)
	w("    val SLOW = Motion(\"motion-slow\", %d, %s)\n", s.Motion.SlowMs, stdCurve)
	w("    /** Ringing pulse: %d ms loop, ease-in-out, opacity 100 %% to %.0f %%. */\n", s.Motion.RingMs, s.Motion.RingMinOpacity*100)
	w("    const val RING_MILLISECONDS = %d\n", s.Motion.RingMs)
	w("    const val RING_MIN_OPACITY = %sf\n\n", num(s.Motion.RingMinOpacity))
	b.WriteString(`    /** Duration to use: reduced motion makes everything instant, except opacity-only changes of at most 100 ms. */
    fun effectiveMs(m: Motion, reduceMotion: Boolean, opacityOnly: Boolean): Int =
        if (reduceMotion && !(opacityOnly && m.milliseconds <= 100)) 0 else m.milliseconds
}

data class Shadow(val y: Float, val blur: Float, val lightAlpha: Float, val darkAlpha: Float)

enum class Elevation(val shadow: Shadow?) {
    E0(null),
    E1(Shadow(1f, 2f, 0.08f, 0f)),
    E2(Shadow(4f, 12f, 0.16f, 0.40f)),
    E3(Shadow(8f, 24f, 0.24f, 0.56f)),
}

enum class ColorScheme { Light, Dark }

/** A colour token with exact light and dark sRGB values (0xRRGGBB). */
data class ColorToken(val name: String, val light: Int, val dark: Int) {
    fun value(scheme: ColorScheme): Int = if (scheme == ColorScheme.Light) light else dark
    /** "#RRGGBB". */
    fun hex(scheme: ColorScheme): String = "#%06X".format(value(scheme))

    companion object {
        /** Parses "#RRGGBB" exactly (round-trip partner of [hex]). */
        fun parseHex(s: String): Int? {
            if (!s.startsWith("#") || s.length != 7) return null
            val h = s.substring(1)
            if (!h.all { it in '0'..'9' || it in 'a'..'f' || it in 'A'..'F' }) return null
            return h.toInt(16)
        }

        fun rgb(hex: Int): Triple<Double, Double, Double> =
            Triple(((hex shr 16) and 0xFF) / 255.0, ((hex shr 8) and 0xFF) / 255.0, (hex and 0xFF) / 255.0)
    }
}

/** WCAG relative luminance of an sRGB colour. */
fun relativeLuminance(hex: Int): Double {
    val (r, g, b) = ColorToken.rgb(hex)
    fun f(v: Double) = if (v <= 0.03928) v / 12.92 else ((v + 0.055) / 1.055).pow(2.4)
    return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b)
}

/** WCAG contrast ratio of two colours (1..21). */
fun contrastRatio(a: Int, b: Int): Double {
    val x = relativeLuminance(a)
    val y = relativeLuminance(b)
    return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

/** Every colour token from docs/design/tokens.json. Names match the spec (kebab-case). */
object Colors {
`)
	for _, f := range sharedColorOrder {
		p := s.Colors.Shared[f.key]
		lHex := strings.ToUpper(strings.TrimPrefix(p.Light, "#"))
		dHex := strings.ToUpper(strings.TrimPrefix(p.Dark, "#"))
		if f.key == "on-destructive" {
			w("    /** Text on a filled destructive button. */\n")
		}
		w("    val %s = ColorToken(%q, 0x%s, 0x%s)\n", f.kotlinName, f.key, lHex, dHex)
	}
	w("\n    val ALL = listOf(\n")
	w("        BG, SURFACE, SURFACE_RAISED, SURFACE_SUNKEN, BORDER_SUBTLE, BORDER_STRONG, TEXT, TEXT_SECONDARY, TEXT_TERTIARY,\n")
	w("        ACCENT, ON_ACCENT, ACCENT_SUBTLE, FOCUS, STATE_OK, STATE_WARN, STATE_ERROR, STATE_INCOMING, STATE_ENDED,\n")
	w("        DESTRUCTIVE, ON_DESTRUCTIVE,\n")
	w("    )\n\n")
	b.WriteString(`    /**
     * Opaque tinted background of a state pill: the state colour mixed into the surface.
     * The pill's text keeps the full state colour, so the fraction keeps every state colour at
     * >= 4.5:1 on it (verified by the token generator and unit tests): 6 % light, 18 % dark.
     */
    const val PILL_TINT_LIGHT = 0.06
    const val PILL_TINT_DARK = 0.18

    fun tint(state: ColorToken, scheme: ColorScheme, fraction: Double = if (scheme == ColorScheme.Light) PILL_TINT_LIGHT else PILL_TINT_DARK): Int {
        val (sr, sg, sb) = ColorToken.rgb(state.value(scheme))
        val (br, bg, bb) = ColorToken.rgb(SURFACE.value(scheme))
        fun mix(a: Double, b: Double) = (b + (a - b) * fraction).coerceIn(0.0, 1.0)
        val r = (mix(sr, br) * 255).toInt()
        val g = (mix(sg, bg) * 255).toInt()
        val b = (mix(sb, bb) * 255).toInt()
        return (r shl 16) or (g shl 8) or b
    }
}

/** Level meter maths (dBFS). */
object Level {
    const val FLOOR_DB = -60.0
    fun fraction(db: Double): Double = ((db - FLOOR_DB) / -FLOOR_DB).coerceIn(0.0, 1.0)
    fun color(db: Double): ColorToken = when {
        db <= -12.0 -> Colors.STATE_OK
        db <= -3.0 -> Colors.STATE_WARN
        else -> Colors.STATE_ERROR
    }
}
`)
	return b.Bytes(), nil
}

func generateSwiftColors(s *tokenSpec) ([]byte, error) {
	var b bytes.Buffer
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	b.WriteString(`// Code generated by apps/desktop-mygo/internal/tokens/gen from docs/design/tokens.json; DO NOT EDIT.
import Foundation

/// The two themes of the design system (independent of SwiftUI ` + "`ColorScheme`" + ` / UIKit ` + "`UIUserInterfaceStyle`" + `).
public enum DGColorScheme: Sendable, Hashable { case light, dark }

/// A colour token with exact light and dark sRGB hex values (docs/design/tokens.json) and optional Increase Contrast overrides.
public struct ColorToken: Sendable, Hashable {
    public let name: String
    public let light: UInt32
    public let dark: UInt32
    public let highContrastLight: UInt32?
    public let highContrastDark: UInt32?

    public init(
        _ name: String,
        light: UInt32,
        dark: UInt32,
        highContrastLight: UInt32? = nil,
        highContrastDark: UInt32? = nil
    ) {
        self.name = name
        self.light = light
        self.dark = dark
        self.highContrastLight = highContrastLight
        self.highContrastDark = highContrastDark
    }

    public func value(_ scheme: DGColorScheme, highContrast: Bool = false) -> UInt32 {
        switch (scheme, highContrast) {
        case (.light, true): highContrastLight ?? light
        case (.dark, true): highContrastDark ?? dark
        case (.light, false): light
        case (.dark, false): dark
        }
    }
    public func hex(_ scheme: DGColorScheme, highContrast: Bool = false) -> String {
        String(format: "#%06X", value(scheme, highContrast: highContrast))
    }
    public static func rgb(_ hex: UInt32) -> (r: Double, g: Double, b: Double) {
        (Double((hex >> 16) & 0xFF) / 255, Double((hex >> 8) & 0xFF) / 255, Double(hex & 0xFF) / 255)
    }
    /// Parses "#RRGGBB" (round-trip partner of ` + "`hex`" + `).
    public static func parse(hex: String) -> UInt32? {
        guard hex.hasPrefix("#"), hex.count == 7 else { return nil }
        return UInt32(hex.dropFirst(), radix: 16)
    }
}

/// Every colour token from docs/design/tokens.json. Names match the spec (kebab-case -> camelCase).
public enum DGColor {
    // 5.1 surfaces and text
`)
	for _, f := range sharedColorOrder {
		if f.key == "state-ok" {
			w("    // 5.2 semantic state colours\n")
		}
		p := s.Colors.Shared[f.key]
		lHex := strings.ToUpper(strings.TrimPrefix(p.Light, "#"))
		dHex := strings.ToUpper(strings.TrimPrefix(p.Dark, "#"))
		if f.key == "on-destructive" {
			w("    /// Text on a filled destructive button (#%s / #%s).\n", lHex, dHex)
		}
		if p.HCLight != "" && p.HCDark != "" {
			hcLHex := strings.ToUpper(strings.TrimPrefix(p.HCLight, "#"))
			hcDHex := strings.ToUpper(strings.TrimPrefix(p.HCDark, "#"))
			w("    public static let %s = ColorToken(%q, light: 0x%s, dark: 0x%s, highContrastLight: 0x%s, highContrastDark: 0x%s)\n",
				f.swiftName, f.key, lHex, dHex, hcLHex, hcDHex)
		} else {
			w("    public static let %s = ColorToken(%q, light: 0x%s, dark: 0x%s)\n", f.swiftName, f.key, lHex, dHex)
		}
	}
	w(`
    public static let all: [ColorToken] = [
        bg, surface, surfaceRaised, surfaceSunken, borderSubtle, borderStrong, text, textSecondary,
        textTertiary, accent, onAccent, accentSubtle, focus, stateOk, stateWarn, stateError,
        stateIncoming, stateEnded, destructive, onDestructive,
    ]
}
`)
	return b.Bytes(), nil
}

func generateSwiftTokens(s *tokenSpec) ([]byte, error) {
	var b bytes.Buffer
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	w(`// Code generated by apps/desktop-mygo/internal/tokens/gen from docs/design/tokens.json; DO NOT EDIT.
import Foundation

/// Design tokens from docs/design/tokens.json (sections 2, 3, 4): plain values only, no SwiftUI or UIKit.
/// These are the DESKTOP values (macOS: 1 pt == 1 spec px); the mobile set is ` + "`DGMobile`" + ` (MobileTokens.swift).
public enum DGSpace {
`)
	w("    public static let s0: CGFloat = %s\n", num(s.Spacing.S0))
	w("    public static let s1: CGFloat = %s\n", num(s.Spacing.S1))
	w("    public static let s2: CGFloat = %s\n", num(s.Spacing.S2))
	w("    public static let s3: CGFloat = %s\n", num(s.Spacing.S3))
	w("    public static let s4: CGFloat = %s\n", num(s.Spacing.S4))
	w("    public static let s5: CGFloat = %s\n", num(s.Spacing.S5))
	w("    public static let s6: CGFloat = %s\n", num(s.Spacing.S6))
	w("    public static let s8: CGFloat = %s\n", num(s.Spacing.S8))
	w("    public static let s10: CGFloat = %s\n", num(s.Spacing.S10))
	w("    public static let s12: CGFloat = %s\n", num(s.Spacing.S12))
	w("    /// The spec's scale in order, for tests and the gallery.\n")
	w("    public static let scale: [CGFloat] = [s0, s1, s2, s3, s4, s5, s6, s8, s10, s12]\n")
	w("}\n\n")

	w("public enum DGRadius {\n")
	w("    public static let sm: CGFloat = %s\n", num(s.Radii.SM))
	w("    public static let md: CGFloat = %s\n", num(s.Radii.MD))
	w("    public static let lg: CGFloat = %s\n", num(s.Radii.LG))
	w("    public static let xl: CGFloat = %s\n", num(s.Radii.XL))
	w("    public static let pill: CGFloat = %s\n", num(s.Radii.Pill))
	w("}\n\n")

	w(`public enum DGStroke {
    /// 1 device pixel on high-DPI: callers use ` + "`hairline(scale:)`" + `.
    public static let hairlinePoints: CGFloat = 1
    public static func hairline(displayScale: CGFloat) -> CGFloat { 1 / max(displayScale, 1) }
    public static let focusWidth: CGFloat = 2
    public static let focusOffset: CGFloat = 2
}

public enum DGSize {
    public static let controlHeight: CGFloat = 28       // buttons
    public static let textInputHeight: CGFloat = 32
    public static let row: CGFloat = 36
    public static let icon: CGFloat = 16
    public static let pillHeight: CGFloat = 20
    public static let pillDot: CGFloat = 8
    public static let meterHeight: CGFloat = 4
    public static let topBar: CGFloat = 40
    public static let bottomNav: CGFloat = 48
    public static let minWindow = CGSize(width: 320, height: 480)
    public static let defaultWindow = CGSize(width: 360, height: 600)
}

// MARK: Type scale

/// Font weight of a type role, independent of SwiftUI/UIKit (` + "`Font.Weight`" + ` / ` + "`UIFont.Weight`" + ` are built from it).
public enum DGFontWeight: Sendable, Hashable { case regular, medium, semibold }

public struct DGTypeStyle: Sendable, Hashable {
    public let name: String
    public let size: CGFloat
    public let lineHeight: CGFloat
    public let weight: DGFontWeight
    public let tabularFigures: Bool

    /// Extra inter-line spacing that yields the spec line height.
    public var lineSpacing: CGFloat { max(0, lineHeight - size * 1.2) }

    public static let caption = DGTypeStyle(name: "caption", size: 11, lineHeight: 16, weight: .regular, tabularFigures: false)
    public static let label = DGTypeStyle(name: "label", size: 12, lineHeight: 16, weight: .medium, tabularFigures: false)
    public static let body = DGTypeStyle(name: "body", size: 13, lineHeight: 20, weight: .regular, tabularFigures: false)
    public static let title = DGTypeStyle(name: "title", size: 15, lineHeight: 20, weight: .semibold, tabularFigures: false)
    public static let heading = DGTypeStyle(name: "heading", size: 20, lineHeight: 28, weight: .semibold, tabularFigures: false)
    public static let display = DGTypeStyle(name: "display", size: 28, lineHeight: 36, weight: .regular, tabularFigures: true)
    public static let all: [DGTypeStyle] = [.caption, .label, .body, .title, .heading, .display]
}

// MARK: Motion

public struct DGMotion: Sendable, Hashable {
    public let name: String
    public let milliseconds: Int
    public let curve: (Double, Double, Double, Double)

    public static func == (l: DGMotion, r: DGMotion) -> Bool { l.name == r.name }
    public func hash(into h: inout Hasher) { h.combine(name) }

    public var duration: Double { Double(milliseconds) / 1000 }

`)
	stdCurve := fmt.Sprintf("(%s, %s, %s, %s)",
		num(s.Motion.StandardCurve[0]), num(s.Motion.StandardCurve[1]),
		num(s.Motion.StandardCurve[2]), num(s.Motion.StandardCurve[3]))
	w("    public static let instant = DGMotion(name: \"motion-instant\", milliseconds: %d, curve: (0, 0, 1, 1))\n", s.Motion.InstantMs)
	w("    public static let fast = DGMotion(name: \"motion-fast\", milliseconds: %d, curve: %s)\n", s.Motion.FastMs, stdCurve)
	w("    public static let base = DGMotion(name: \"motion-base\", milliseconds: %d, curve: %s)\n", s.Motion.BaseMs, stdCurve)
	w("    public static let slow = DGMotion(name: \"motion-slow\", milliseconds: %d, curve: %s)\n", s.Motion.SlowMs, stdCurve)
	w("    /// Ringing pulse: %d ms loop, ease-in-out, opacity 100 %% to %.0f %%.\n", s.Motion.RingMs, s.Motion.RingMinOpacity*100)
	w("    public static let ringMilliseconds = %d\n", s.Motion.RingMs)
	w("    public static let ringMinOpacity = %s\n", num(s.Motion.RingMinOpacity))
	w(`}

// MARK: Elevation

public enum DGElevation: Sendable, CaseIterable {
    case e0, e1, e2, e3
    /// (y, blur, light alpha, dark alpha) from spec section 4.
    var shadow: (y: CGFloat, blur: CGFloat, light: Double, dark: Double)? {
        switch self {
        case .e0: nil
        case .e1: (1, 2, 0.08, 0)        // dark: no shadow, raised surface + border
        case .e2: (4, 12, 0.16, 0.40)
        case .e3: (8, 24, 0.24, 0.56)
        }
    }
    public static func shadowSpec(_ e: DGElevation) -> (y: CGFloat, blur: CGFloat, light: Double, dark: Double)? { e.shadow }
}
`)
	return b.Bytes(), nil
}

func num(f float64) string { return strconv.FormatFloat(f, 'g', -1, 32) }

func bezier4(c [4]float64) string {
	return fmt.Sprintf("%s, %s, %s, %s", num(c[0]), num(c[1]), num(c[2]), num(c[3]))
}

func quoteSlice(items []string) string {
	parts := make([]string, len(items))
	for i, s := range items {
		parts[i] = strconv.Quote(s)
	}
	return strings.Join(parts, ", ")
}
