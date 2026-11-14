//! Design tokens of `docs/specifications/ui-design-system.md` (sections 2-5) as constants. The GPUI theme is generated
//! from these; nothing in a view may hard-code a value. Ported from `Tokens.swift` / `Colors.swift`.

/// Logical pixels (1 spec px == 1 logical px).
pub mod space {
    pub const S0: f32 = 0.0;
    pub const S1: f32 = 4.0;
    pub const S2: f32 = 8.0;
    pub const S3: f32 = 12.0;
    pub const S4: f32 = 16.0;
    pub const S5: f32 = 20.0;
    pub const S6: f32 = 24.0;
    pub const S8: f32 = 32.0;
    pub const S10: f32 = 40.0;
    pub const S12: f32 = 48.0;
    /// The spec's scale in order.
    pub const SCALE: [f32; 10] = [S0, S1, S2, S3, S4, S5, S6, S8, S10, S12];
}

pub mod radius {
    pub const SM: f32 = 6.0;
    pub const MD: f32 = 10.0;
    pub const LG: f32 = 14.0;
    pub const XL: f32 = 20.0;
    pub const PILL: f32 = 999.0;
}

pub mod stroke {
    pub const FOCUS_WIDTH: f32 = 2.0;
    pub const FOCUS_OFFSET: f32 = 2.0;
    /// 1 device pixel: `1 / scale` logical pixels.
    pub fn hairline(display_scale: f32) -> f32 {
        1.0 / display_scale.max(1.0)
    }
}

pub mod size {
    pub const CONTROL_HEIGHT: f32 = 28.0;
    pub const TEXT_INPUT_HEIGHT: f32 = 32.0;
    pub const ROW: f32 = 36.0;
    pub const ICON: f32 = 16.0;
    pub const PILL_HEIGHT: f32 = 20.0;
    pub const PILL_DOT: f32 = 8.0;
    pub const METER_HEIGHT: f32 = 4.0;
    pub const TOP_BAR: f32 = 40.0;
    pub const BOTTOM_NAV: f32 = 60.0;
    pub const MIN_WINDOW: (f32, f32) = (320.0, 480.0);
    pub const DEFAULT_WINDOW: (f32, f32) = (380.0, 680.0);
    /// Round dial-pad key and the round call button.
    pub const DIAL_KEY: f32 = 64.0;
    pub const AVATAR: f32 = 36.0;
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum FontWeight {
    Regular,
    Medium,
    Semibold,
}

/// A type-scale role.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct TypeStyle {
    pub name: &'static str,
    pub size: f32,
    pub line_height: f32,
    pub weight: FontWeight,
    pub tabular_figures: bool,
}

pub mod typography {
    use super::{FontWeight::*, TypeStyle};
    const fn t(name: &'static str, size: f32, line_height: f32, weight: super::FontWeight, tabular: bool) -> TypeStyle {
        TypeStyle { name, size, line_height, weight, tabular_figures: tabular }
    }
    pub const CAPTION: TypeStyle = t("caption", 11.0, 16.0, Regular, false);
    pub const LABEL: TypeStyle = t("label", 12.0, 16.0, Medium, false);
    pub const BODY: TypeStyle = t("body", 13.0, 20.0, Regular, false);
    pub const TITLE: TypeStyle = t("title", 15.0, 20.0, Semibold, false);
    pub const HEADING: TypeStyle = t("heading", 20.0, 28.0, Semibold, false);
    pub const DISPLAY: TypeStyle = t("display", 28.0, 36.0, Regular, true);
    pub const ALL: [TypeStyle; 6] = [CAPTION, LABEL, BODY, TITLE, HEADING, DISPLAY];
}

/// A motion token.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Motion {
    pub name: &'static str,
    pub milliseconds: u32,
    /// Cubic bezier control points.
    pub curve: (f32, f32, f32, f32),
}

pub mod motion {
    use super::Motion;
    pub const INSTANT: Motion = Motion { name: "motion-instant", milliseconds: 0, curve: (0.0, 0.0, 1.0, 1.0) };
    pub const FAST: Motion = Motion { name: "motion-fast", milliseconds: 100, curve: (0.2, 0.0, 0.0, 1.0) };
    pub const BASE: Motion = Motion { name: "motion-base", milliseconds: 160, curve: (0.2, 0.0, 0.0, 1.0) };
    pub const SLOW: Motion = Motion { name: "motion-slow", milliseconds: 240, curve: (0.2, 0.0, 0.0, 1.0) };
    /// Ringing pulse: 1200 ms loop, ease-in-out, opacity 100 % to 60 %.
    pub const RING_MILLISECONDS: u32 = 1200;
    pub const RING_MIN_OPACITY: f32 = 0.6;

    /// Duration to use: reduced motion makes everything instant, except opacity-only changes of at most 100 ms.
    pub fn effective_ms(m: Motion, reduce_motion: bool, opacity_only: bool) -> u32 {
        if reduce_motion && !(opacity_only && m.milliseconds <= 100) {
            0
        } else {
            m.milliseconds
        }
    }
}

/// Elevation: `(y, blur, light alpha, dark alpha)` from spec section 4. Dark e1 has no shadow (raised surface + border).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Elevation {
    E0,
    E1,
    E2,
    E3,
}

#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Shadow {
    pub y: f32,
    pub blur: f32,
    pub light_alpha: f32,
    pub dark_alpha: f32,
}

impl Elevation {
    pub fn shadow(self) -> Option<Shadow> {
        match self {
            Elevation::E0 => None,
            Elevation::E1 => Some(Shadow { y: 1.0, blur: 2.0, light_alpha: 0.08, dark_alpha: 0.0 }),
            Elevation::E2 => Some(Shadow { y: 4.0, blur: 12.0, light_alpha: 0.16, dark_alpha: 0.40 }),
            Elevation::E3 => Some(Shadow { y: 8.0, blur: 24.0, light_alpha: 0.24, dark_alpha: 0.56 }),
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ColorScheme {
    Light,
    Dark,
}

/// A colour token with exact light and dark sRGB hex values (spec section 5).
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub struct ColorToken {
    pub name: &'static str,
    pub light: u32,
    pub dark: u32,
}

impl ColorToken {
    pub const fn new(name: &'static str, light: u32, dark: u32) -> ColorToken {
        ColorToken { name, light, dark }
    }
    pub fn value(self, scheme: ColorScheme) -> u32 {
        match scheme {
            ColorScheme::Light => self.light,
            ColorScheme::Dark => self.dark,
        }
    }
    /// "#RRGGBB".
    pub fn hex(self, scheme: ColorScheme) -> String {
        format!("#{:06X}", self.value(scheme))
    }
    /// Parses "#RRGGBB" (exactly; round-trip partner of `hex`).
    pub fn parse_hex(s: &str) -> Option<u32> {
        let h = s.strip_prefix('#')?;
        if h.len() != 6 || !h.bytes().all(|b| b.is_ascii_hexdigit()) {
            return None;
        }
        u32::from_str_radix(h, 16).ok()
    }
    /// sRGB components in 0...1.
    pub fn rgb(hex: u32) -> (f64, f64, f64) {
        (((hex >> 16) & 0xFF) as f64 / 255.0, ((hex >> 8) & 0xFF) as f64 / 255.0, (hex & 0xFF) as f64 / 255.0)
    }
}

/// WCAG relative luminance of an sRGB hex colour.
pub fn relative_luminance(hex: u32) -> f64 {
    let (r, g, b) = ColorToken::rgb(hex);
    let f = |v: f64| if v <= 0.03928 { v / 12.92 } else { ((v + 0.055) / 1.055).powf(2.4) };
    0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b)
}

/// WCAG contrast ratio of two colours (1...21).
pub fn contrast_ratio(a: u32, b: u32) -> f64 {
    let (x, y) = (relative_luminance(a), relative_luminance(b));
    (x.max(y) + 0.05) / (x.min(y) + 0.05)
}

/// Every colour token of the spec. Names match the spec (kebab-case).
pub mod color {
    use super::ColorToken as T;
    // 5.1 surfaces and text
    pub const BG: T = T::new("bg", 0xF5F5FA, 0x0E0E14);
    pub const SURFACE: T = T::new("surface", 0xFFFFFF, 0x17171F);
    pub const SURFACE_RAISED: T = T::new("surface-raised", 0xFFFFFF, 0x21212C);
    pub const SURFACE_SUNKEN: T = T::new("surface-sunken", 0xEBEBF3, 0x1D1D27);
    pub const BORDER_SUBTLE: T = T::new("border-subtle", 0xE2E2EC, 0x2A2A37);
    pub const BORDER_STRONG: T = T::new("border-strong", 0x7B7B90, 0x70708A);
    pub const TEXT: T = T::new("text", 0x15151C, 0xEEEEF5);
    pub const TEXT_SECONDARY: T = T::new("text-secondary", 0x54546A, 0xAAAABD);
    pub const TEXT_TERTIARY: T = T::new("text-tertiary", 0x63637A, 0x9393A8);
    pub const ACCENT: T = T::new("accent", 0x5746E0, 0xA69BFF);
    pub const ON_ACCENT: T = T::new("on-accent", 0xFFFFFF, 0x0F0B26);
    pub const ACCENT_SUBTLE: T = T::new("accent-subtle", 0xEAE7FD, 0x282352);
    pub const FOCUS: T = T::new("focus", 0x5746E0, 0xA69BFF);
    // 5.2 semantic state colours
    pub const STATE_OK: T = T::new("state-ok", 0x14803C, 0x3DD68C);
    pub const STATE_WARN: T = T::new("state-warn", 0x8A5700, 0xE8B04B);
    pub const STATE_ERROR: T = T::new("state-error", 0xC0262D, 0xFF7A7A);
    pub const STATE_INCOMING: T = T::new("state-incoming", 0x5746E0, 0xA69BFF);
    pub const STATE_ENDED: T = T::new("state-ended", 0x5E6674, 0x9AA3B0);
    pub const DESTRUCTIVE: T = T::new("destructive", 0xC0262D, 0xFF7A7A);
    /// Text on a filled destructive button (spec 5.2: #FFFFFF / #1A0505).
    pub const ON_DESTRUCTIVE: T = T::new("on-destructive", 0xFFFFFF, 0x1A0505);

    pub const ALL: [T; 20] = [
        BG, SURFACE, SURFACE_RAISED, SURFACE_SUNKEN, BORDER_SUBTLE, BORDER_STRONG, TEXT, TEXT_SECONDARY, TEXT_TERTIARY,
        ACCENT, ON_ACCENT, ACCENT_SUBTLE, FOCUS, STATE_OK, STATE_WARN, STATE_ERROR, STATE_INCOMING, STATE_ENDED,
        DESTRUCTIVE, ON_DESTRUCTIVE,
    ];
}

/// Level meter maths (dBFS), ported from `LevelMath`.
pub mod level {
    use super::{color, ColorToken};
    pub const FLOOR_DB: f64 = -60.0;
    /// Fill fraction over [-60, 0] dBFS, clamped.
    pub fn fraction(db: f64) -> f64 {
        ((db - FLOOR_DB) / -FLOOR_DB).clamp(0.0, 1.0)
    }
    pub fn color(db: f64) -> ColorToken {
        if db <= -12.0 {
            color::STATE_OK
        } else if db <= -3.0 {
            color::STATE_WARN
        } else {
            color::STATE_ERROR
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use ColorScheme::*;

    // From TokenTests.testSpacingScaleMatchesSpec.
    #[test]
    fn spacing_radius_and_sizes_match_spec() {
        assert_eq!(space::SCALE, [0.0, 4.0, 8.0, 12.0, 16.0, 20.0, 24.0, 32.0, 40.0, 48.0]);
        assert_eq!([radius::SM, radius::MD, radius::LG, radius::XL, radius::PILL], [6.0, 10.0, 14.0, 20.0, 999.0]);
        assert_eq!((size::CONTROL_HEIGHT, size::TEXT_INPUT_HEIGHT, size::ROW, size::PILL_HEIGHT), (28.0, 32.0, 36.0, 20.0));
        assert_eq!(size::MIN_WINDOW, (320.0, 480.0));
        assert_eq!(size::DEFAULT_WINDOW, (380.0, 680.0));
        assert_eq!((stroke::FOCUS_WIDTH, stroke::FOCUS_OFFSET), (2.0, 2.0));
        assert_eq!(stroke::hairline(2.0), 0.5);
        assert_eq!(stroke::hairline(0.5), 1.0);
    }

    // From TokenTests.testTypeScaleMatchesSpec.
    #[test]
    fn type_scale_matches_spec() {
        let names: Vec<_> = typography::ALL.iter().map(|t| t.name).collect();
        assert_eq!(names, ["caption", "label", "body", "title", "heading", "display"]);
        assert_eq!(typography::ALL.map(|t| t.size), [11.0, 12.0, 13.0, 15.0, 20.0, 28.0]);
        assert_eq!(typography::ALL.map(|t| t.line_height), [16.0, 16.0, 20.0, 20.0, 28.0, 36.0]);
        assert_eq!(typography::ALL.map(|t| t.tabular_figures), [false, false, false, false, false, true]);
        assert_eq!(typography::LABEL.weight, FontWeight::Medium);
        assert_eq!(typography::TITLE.weight, FontWeight::Semibold);
    }

    // From TokenTests.testMotionDurationsMatchSpec.
    #[test]
    fn motion_durations_match_spec_and_reduce_motion() {
        let ms = [motion::INSTANT, motion::FAST, motion::BASE, motion::SLOW].map(|m| m.milliseconds);
        assert_eq!(ms, [0, 100, 160, 240]);
        assert_eq!(motion::RING_MILLISECONDS, 1200);
        assert_eq!(motion::RING_MIN_OPACITY, 0.6);
        assert_eq!(motion::effective_ms(motion::BASE, true, false), 0);
        assert_eq!(motion::effective_ms(motion::BASE, false, false), 160);
        assert_eq!(motion::effective_ms(motion::FAST, true, true), 100, "opacity cross-fades <= 100 ms survive");
        assert_eq!(motion::effective_ms(motion::SLOW, true, true), 0);
    }

    #[test]
    fn elevation_shadows() {
        assert_eq!(Elevation::E0.shadow(), None);
        assert_eq!(Elevation::E1.shadow().map(|s| s.dark_alpha), Some(0.0));
        assert_eq!(Elevation::E3.shadow().map(|s| (s.y, s.blur)), Some((8.0, 24.0)));
    }

    // From TokenTests.testColourHexValuesMatchSpec.
    #[test]
    fn colour_hex_values_match_spec() {
        use color::*;
        let expected: [(ColorToken, &str, &str); 20] = [
            (BG, "#F5F5FA", "#0E0E14"),
            (SURFACE, "#FFFFFF", "#17171F"),
            (SURFACE_RAISED, "#FFFFFF", "#21212C"),
            (SURFACE_SUNKEN, "#EBEBF3", "#1D1D27"),
            (BORDER_SUBTLE, "#E2E2EC", "#2A2A37"),
            (BORDER_STRONG, "#7B7B90", "#70708A"),
            (TEXT, "#15151C", "#EEEEF5"),
            (TEXT_SECONDARY, "#54546A", "#AAAABD"),
            (TEXT_TERTIARY, "#63637A", "#9393A8"),
            (ACCENT, "#5746E0", "#A69BFF"),
            (ON_ACCENT, "#FFFFFF", "#0F0B26"),
            (ACCENT_SUBTLE, "#EAE7FD", "#282352"),
            (FOCUS, "#5746E0", "#A69BFF"),
            (STATE_OK, "#14803C", "#3DD68C"),
            (STATE_WARN, "#8A5700", "#E8B04B"),
            (STATE_ERROR, "#C0262D", "#FF7A7A"),
            (STATE_INCOMING, "#5746E0", "#A69BFF"),
            (STATE_ENDED, "#5E6674", "#9AA3B0"),
            (DESTRUCTIVE, "#C0262D", "#FF7A7A"),
            (ON_DESTRUCTIVE, "#FFFFFF", "#1A0505"),
        ];
        assert_eq!(expected.len(), ALL.len(), "every token is covered");
        for (t, l, d) in expected {
            assert_eq!(t.hex(Light), l, "{}", t.name);
            assert_eq!(t.hex(Dark), d, "{}", t.name);
            assert_eq!(ColorToken::parse_hex(&t.hex(Light)), Some(t.light));
            assert_eq!(ColorToken::parse_hex(&t.hex(Dark)), Some(t.dark));
            assert!(ALL.contains(&t));
        }
        assert_eq!(ColorToken::parse_hex("2B5FD9"), None);
        assert_eq!(ColorToken::parse_hex("#2B5FD"), None);
        assert_eq!(ColorToken::parse_hex("#2B5FDZ"), None);
        let mut names: Vec<_> = ALL.iter().map(|t| t.name).collect();
        names.sort();
        names.dedup();
        assert_eq!(names.len(), ALL.len(), "unique names");
    }

    // From TokenTests.testContrastRatiosMeetSpec (spec 5.3).
    #[test]
    fn contrast_ratios_meet_spec() {
        use color::*;
        // Desktop refresh 2026-11-14: body text stays far above AAA on its surface in both schemes.
        assert!(contrast_ratio(TEXT.light, SURFACE.light) >= 15.0);
        assert!(contrast_ratio(TEXT.dark, SURFACE.dark) >= 14.0);
        assert!(contrast_ratio(STATE_OK.dark, SURFACE_SUNKEN.dark) >= 7.0);
        for t in [TEXT, TEXT_SECONDARY, TEXT_TERTIARY] {
            assert!(contrast_ratio(t.light, BG.light) >= 4.5, "{} light on bg", t.name);
            assert!(contrast_ratio(t.dark, BG.dark) >= 4.5, "{} dark on bg", t.name);
            assert!(contrast_ratio(t.light, SURFACE_SUNKEN.light) >= 4.5, "{} light on sunken", t.name);
            assert!(contrast_ratio(t.dark, SURFACE_SUNKEN.dark) >= 4.5, "{} dark on sunken", t.name);
        }
        for t in [TEXT, TEXT_SECONDARY, TEXT_TERTIARY, ACCENT, STATE_OK, STATE_WARN, STATE_ERROR, STATE_ENDED] {
            assert!(contrast_ratio(t.light, SURFACE.light) >= 4.5, "{} light", t.name);
            assert!(contrast_ratio(t.dark, SURFACE.dark) >= 4.5, "{} dark", t.name);
        }
        assert!(contrast_ratio(BORDER_STRONG.light, SURFACE.light) >= 3.0);
        // Filled buttons: on-accent over accent and on-destructive over destructive keep text contrast.
        assert!(contrast_ratio(ON_ACCENT.light, ACCENT.light) >= 4.5);
        assert!(contrast_ratio(ON_ACCENT.dark, ACCENT.dark) >= 4.5);
        assert!(contrast_ratio(ON_DESTRUCTIVE.light, DESTRUCTIVE.light) >= 4.5);
        assert!(contrast_ratio(ON_DESTRUCTIVE.dark, DESTRUCTIVE.dark) >= 4.5);
        assert_eq!(contrast_ratio(0xFFFFFF, 0x000000).round(), 21.0);
    }

    // From TokenTests.testLevelMeterThresholds.
    #[test]
    fn level_meter_thresholds() {
        assert_eq!(level::color(-30.0), color::STATE_OK);
        assert_eq!(level::color(-12.0), color::STATE_OK);
        assert_eq!(level::color(-11.9), color::STATE_WARN);
        assert_eq!(level::color(-3.0), color::STATE_WARN);
        assert_eq!(level::color(-2.9), color::STATE_ERROR);
        assert_eq!((level::fraction(-60.0), level::fraction(5.0)), (0.0, 1.0));
        assert!((level::fraction(-30.0) - 0.5).abs() < 1e-9);
    }
}
