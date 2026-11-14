package org.dringg.app.core.design

import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow

/**
 * Design tokens of docs/specifications/ui-design-system.md with the 2026-11-14 desktop visual refresh, which the Android
 * app shares (violet-tinted palette, large radii, round 64 dp dial keys, pill call button). Authoritative values:
 * apps/desktop/crates/dringg-app-core/src/design/mod.rs; the token tests pin them. The Compose theme is built from these;
 * no view hard-codes a colour or size.
 */
object Space {
    const val S0 = 0f
    const val S1 = 4f
    const val S2 = 8f
    const val S3 = 12f
    const val S4 = 16f
    const val S5 = 20f
    const val S6 = 24f
    const val S8 = 32f
    const val S10 = 40f
    const val S12 = 48f
    val SCALE = listOf(S0, S1, S2, S3, S4, S5, S6, S8, S10, S12)
}

object Radius {
    const val SM = 6f
    const val MD = 10f
    const val LG = 14f
    const val XL = 20f
    const val PILL = 999f
}

object Stroke {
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

/** Android sizes in dp (spec sections 2, 7, 10, 12 and the desktop refresh shared by the mobile apps). */
object MobileSize {
    /** Minimum touch target on Android (spec 12: >= 48 dp). */
    const val TOUCH_TARGET = 48f
    /** `size-row-mobile`. */
    const val ROW = 56f
    const val ICON = 20f
    const val CALL_CONTROL_ICON = 24f
    /** Account status pill (minimum; grows with the font scale). */
    const val PILL_HEIGHT = 24f
    const val PILL_DOT = 8f
    /** Round dial key (refresh: 64 px keys); never smaller than the touch target. */
    const val DIAL_KEY = 64f
    /** Pill-shaped call button height (refresh). */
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
    val INSTANT = Motion("motion-instant", 0, listOf(0f, 0f, 1f, 1f))
    val FAST = Motion("motion-fast", 100, listOf(0.2f, 0f, 0f, 1f))
    val BASE = Motion("motion-base", 160, listOf(0.2f, 0f, 0f, 1f))
    val SLOW = Motion("motion-slow", 240, listOf(0.2f, 0f, 0f, 1f))
    /** Ringing pulse: 1200 ms loop, ease-in-out, opacity 100 % to 60 %. */
    const val RING_MILLISECONDS = 1200
    const val RING_MIN_OPACITY = 0.6f

    /** Duration to use: reduced motion makes everything instant, except opacity-only changes of at most 100 ms. */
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

/** Every colour token (spec section 5 with the 2026-11-14 refresh). Names match the spec (kebab-case). */
object Colors {
    val BG = ColorToken("bg", 0xF5F5FA, 0x0E0E14)
    val SURFACE = ColorToken("surface", 0xFFFFFF, 0x17171F)
    val SURFACE_RAISED = ColorToken("surface-raised", 0xFFFFFF, 0x21212C)
    val SURFACE_SUNKEN = ColorToken("surface-sunken", 0xEBEBF3, 0x1D1D27)
    val BORDER_SUBTLE = ColorToken("border-subtle", 0xE2E2EC, 0x2A2A37)
    val BORDER_STRONG = ColorToken("border-strong", 0x7B7B90, 0x70708A)
    val TEXT = ColorToken("text", 0x15151C, 0xEEEEF5)
    val TEXT_SECONDARY = ColorToken("text-secondary", 0x54546A, 0xAAAABD)
    val TEXT_TERTIARY = ColorToken("text-tertiary", 0x63637A, 0x9393A8)
    val ACCENT = ColorToken("accent", 0x5746E0, 0xA69BFF)
    val ON_ACCENT = ColorToken("on-accent", 0xFFFFFF, 0x0F0B26)
    val ACCENT_SUBTLE = ColorToken("accent-subtle", 0xEAE7FD, 0x282352)
    val FOCUS = ColorToken("focus", 0x5746E0, 0xA69BFF)
    val STATE_OK = ColorToken("state-ok", 0x14803C, 0x3DD68C)
    val STATE_WARN = ColorToken("state-warn", 0x8A5700, 0xE8B04B)
    val STATE_ERROR = ColorToken("state-error", 0xC0262D, 0xFF7A7A)
    val STATE_INCOMING = ColorToken("state-incoming", 0x5746E0, 0xA69BFF)
    val STATE_ENDED = ColorToken("state-ended", 0x5E6674, 0x9AA3B0)
    val DESTRUCTIVE = ColorToken("destructive", 0xC0262D, 0xFF7A7A)
    /** Text on a filled destructive button. */
    val ON_DESTRUCTIVE = ColorToken("on-destructive", 0xFFFFFF, 0x1A0505)

    val ALL = listOf(
        BG, SURFACE, SURFACE_RAISED, SURFACE_SUNKEN, BORDER_SUBTLE, BORDER_STRONG, TEXT, TEXT_SECONDARY, TEXT_TERTIARY,
        ACCENT, ON_ACCENT, ACCENT_SUBTLE, FOCUS, STATE_OK, STATE_WARN, STATE_ERROR, STATE_INCOMING, STATE_ENDED,
        DESTRUCTIVE, ON_DESTRUCTIVE,
    )

    /**
     * Opaque tinted background of a state pill: the state colour mixed into the surface (refresh: "tinted state pills").
     * The pill's text keeps the full state colour, so the fraction is the strongest tint that keeps EVERY state colour at
     * >= 4.5:1 on it (tested): 6 % light, 18 % dark. (The desktop draws 14 % alpha, which gives state-ok only 4.1:1 in
     * light mode; Android does not copy that.)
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
