# UI design system (shared specification)

Status: specification (DOC-002). This is a **spec shared across apps, not a UI runtime**: each app implements it with its native toolkit (MyGo, SwiftUI/UIKit, Compose). Tokens are authored once in `docs/design/tokens.json` and generated into typed Go, Kotlin, and Swift token files by `apps/desktop-mygo/internal/tokens/gen`. Requirements trace to FR-UI-* and NFR-050..059.

## 1. Principles

1. Native first: use platform controls, window chrome, text rendering, focus and gesture behaviour; skin only through tokens.
2. Dense but calm: compact controls, 4 px grid, one accent colour used sparingly, no decorative gradients or illustrations.
3. State is always visible: registration, call state, hold, mute, SRTP and certificate state are readable at a glance and never conveyed by colour alone.
4. Light and dark are both first-class and contrast-checked; neither is derived by inversion.
5. Keyboard and screen-reader complete on desktop; touch and screen-reader complete on mobile.

## 2. Spacing and shape tokens

| Token | Value | Use |
|---|---|---|
| `space-0` | 0 | |
| `space-1` | 4 px | icon-to-text gap, tight stacks |
| `space-2` | 8 px | default gap between related controls |
| `space-3` | 12 px | list-row vertical padding, card inner gap |
| `space-4` | 16 px | window/page gutter, card padding |
| `space-5` | 20 px | |
| `space-6` | 24 px | section gap |
| `space-8` | 32 px | |
| `space-10` | 40 px | |
| `space-12` | 48 px | |
| `radius-sm` | 4 px | inputs, small buttons, chips |
| `radius-md` | 6 px | buttons, list items, pills use `radius-pill` |
| `radius-lg` | 8 px | cards, menus |
| `radius-xl` | 12 px | sheets, dialogs, incoming banner |
| `radius-pill` | 999 px | status pills, call buttons on mobile |
| `stroke-hairline` | 1 px (1 device px on high-DPI) | borders |
| `stroke-focus` | 2 px, offset 2 px | focus ring (colour `focus`) |
| `size-control-desktop` | 28 px tall (buttons), 32 px (text inputs) | compact desktop controls |
| `size-control-mobile` | 44 pt (iOS) / 48 dp (Android) minimum | touch targets |
| `size-row-desktop` / `-mobile` | 36 px / 56 px | list rows |
| `size-icon` | 16 px desktop, 20 px mobile (24 px for call controls) | icon glyph box |

## 3. Type scale

Sizes are logical px (desktop, Windows/Linux), pt (Apple), sp (Android). Numerals in timers, dial entry, ids and statistics use tabular figures.

| Role | Desktop size/line | Mobile size/line | Weight | Use |
|---|---|---|---|---|
| `caption` | 11 / 16 | 12 / 16 | 400 | metadata, hints |
| `label` | 12 / 16 | 13 / 18 | 500 | pill text, field labels |
| `body` | 13 / 20 | 16 / 22 | 400 | default text |
| `title` | 15 / 20 | 17 / 24 | 600 | card/section titles, remote name |
| `heading` | 20 / 28 | 22 / 28 | 600 | screen headings |
| `display` | 28 / 36 | 34 / 40 | 400, tabular | call timer, dial entry |

| Platform | Font (system, not bundled) | Notes |
|---|---|---|
| Windows | Segoe UI Variable (Text for ≤14 px, Display for ≥20 px) | weights 400/500(Semibold-light)/600; falls back to Segoe UI |
| macOS | SF Pro (Text/Display switched by the system) | use text styles, not fixed sizes, where a style matches |
| iOS | SF Pro | Dynamic Type styles: caption→`caption1`, body→`body`, title→`headline`, heading→`title2`, display→`largeTitle` |
| Android | Roboto / system font via Compose `FontFamily.Default` | sp units; Material type roles `labelMedium`, `bodyLarge`, `titleMedium`, `headlineSmall`, `displaySmall` |
| Linux | Qt system font (`QFontDatabase::systemFont(GeneralFont)`) | sizes expressed as multiples of the system base size (1.0 = body): caption 0.85, label 0.92, title 1.15, heading 1.5, display 2.15 |

On Linux the desktop sizes above assume a 13 px base; the multipliers are normative.

## 4. Elevation and motion tokens

| Token | Light | Dark | Use |
|---|---|---|---|
| `elev-0` | none | none | flat surfaces |
| `elev-1` | border `border-subtle` + shadow 0 1 2 rgba(0,0,0,0.08) | `surface-raised` + border `border-subtle` | cards |
| `elev-2` | shadow 0 4 12 rgba(0,0,0,0.16) | `surface-raised` + shadow 0 4 12 rgba(0,0,0,0.40) | menus, popovers, incoming banner |
| `elev-3` | shadow 0 8 24 rgba(0,0,0,0.24) | `surface-raised` + shadow 0 8 24 rgba(0,0,0,0.56) | dialogs, sheets |

| Motion token | Duration | Easing | Use |
|---|---|---|---|
| `motion-instant` | 0 ms | none | state changes under reduced motion |
| `motion-fast` | 100 ms | cubic-bezier(0.2, 0, 0, 1) | hover, press, pill colour change |
| `motion-base` | 160 ms | cubic-bezier(0.2, 0, 0, 1) enter / (0.4, 0, 1, 1) exit | panel/sheet transitions |
| `motion-slow` | 240 ms | cubic-bezier(0.2, 0, 0, 1) | incoming banner entry |
| `motion-ring` | 1200 ms loop | ease-in-out | ringing indicator pulse (opacity 100 % to 60 %) |

Reduced motion: all durations become `motion-instant` except opacity cross-fades ≤ 100 ms; `motion-ring` is replaced by a static indicator plus the text "Ringing".

## 5. Colour system

All values are exact and generated from `docs/design/tokens.json`; ratios are WCAG 2.x relative-luminance contrast computed against the stated surface (enforced in CI by `go run ./internal/tokens/gen --check`, NFR-051). Neutrals are warm stone in light mode and near-black in dark mode; the single accent is cobalt blue.

### 5.1 Surfaces and text

| Token | Light | Dark | Role |
|---|---|---|---|
| `bg` | `#F5F5F4` | `#121212` | window background |
| `surface` | `#FFFFFF` | `#121212` | cards, lists, inputs |
| `surface-raised` | `#FFFFFF` | `#1A1A1A` | menus, banner, dialogs |
| `surface-sunken` | `#F5F5F4` | `#242424` | wells, dial entry background, meters track |
| `border-subtle` | `#E7E5E4` | `#393939` | decorative dividers (no contrast requirement) |
| `border-strong` | `#8A847F` | `#737373` | input and control outlines (≥ 3:1) |
| `text` | `#0C0A09` | `#F5F5F5` | primary text |
| `text-secondary` | `#57534E` | `#D4D4D4` | secondary text |
| `text-tertiary` | `#635D57` | `#A3A3A3` | hints, disabled-adjacent metadata (not used on `surface-raised`) |
| `accent` | `#013DC4` | `#8DB4FF` | links, primary buttons, selection |
| `on-accent` | `#FFFFFF` | `#0A193D` | text/icon on accent fills |
| `accent-subtle` | `#EEF3FF` | `#1E2A44` | selected row, incoming highlight background |
| `focus` | `#013DC4` | `#6E9BFF` | focus ring |

### 5.2 Semantic state colours

| Token | Light | Dark | State(s) | Always paired with |
|---|---|---|---|---|
| `state-ok` | `#236E4E` | `#8DD7AE` | account registered; call active | check/phone icon + text |
| `state-warn` | `#8A601B` | `#EAC17C` | account registering; call on hold; connecting | spinner/pause icon + text |
| `state-error` | `#B22C40` | `#FFA1AD` | registration failed; media error; call failed | alert icon + text |
| `state-incoming` | `#013DC4` | `#8DB4FF` | incoming call (same hue as accent) | phone-in icon + text, motion-ring |
| `state-ended` | `#635D57` | `#A3A3A3` | call ended; account disabled | phone-down icon + text |
| `destructive` | `#B22C40` | `#FFA1AD` | hang up, reject, delete | label text; filled button text `#FFFFFF` / `#1A0505` |

### 5.3 Contrast (ratios)

| Foreground | Light on `surface` / `bg` / `surface-sunken` | Dark on `surface` / `bg` / `surface-sunken` |
|---|---|---|
| `text` | 19.76 / 18.11 / 18.11 | 17.18 / 17.18 / 14.24 |
| `text-secondary` | 7.63 / 6.99 / 6.99 | 12.64 / 12.64 / 10.47 |
| `text-tertiary` | 6.49 / 5.95 / 5.95 | 7.43 / 7.43 / 6.15 |
| `accent` | 8.52 / 7.81 / 7.81 | 9.01 / 9.01 / 7.47 |
| `state-ok` | 6.16 / 5.64 / 5.64 | 11.12 / 11.12 / 9.21 |
| `state-warn` | 5.57 / 5.11 / 5.11 | 11.08 / 11.08 / 9.18 |
| `state-error` / `destructive` | 6.31 / 5.79 / 5.79 | 9.77 / 9.77 / 8.10 |
| `state-ended` | 6.49 / 5.95 / 5.95 | 7.43 / 7.43 / 6.15 |
| `border-strong` (non-text, ≥ 3:1) | 3.69 / 3.38 / 3.38 | 3.95 / 3.95 / 3.27 |

On `surface-raised` (dark `#1A1A1A`): `text` 15.96, `text-secondary` 11.74, `accent` 8.37. Fills: `on-accent` on `accent` 8.52 (light) / 8.29 (dark); `#FFFFFF` on `destructive` 6.31 (light); `#1A0505` on dark `destructive` 10.26. All text pairs meet ≥ 4.5:1 and non-text borders/focus rings meet ≥ 3:1. `text-tertiary` on `surface-raised` is prohibited.

## 6. Iconography

| Platform | Icon set | Rule |
|---|---|---|
| Windows | Segoe Fluent Icons (font glyphs) | 16 px, regular weight; fall back to Segoe MDL2 Assets on older builds |
| macOS / iOS | SF Symbols | use hierarchical rendering, weight `regular`, built-in variants (`phone.fill`, `phone.down.fill`, `mic.slash.fill`, `pause.fill`, `lock.fill`) |
| Android | Material Symbols (Rounded, weight 400, optical size 20/24) | variable-font or vector assets bundled under Apache-2.0 |
| Linux | freedesktop Icon Naming Specification names resolved through the active Qt/desktop theme, with Breeze/Adwaita symbolic fallbacks bundled (set to be named: OQ-U02) | symbolic (monochrome) icons only, recoloured with `text` tokens |

Semantic icon list (every platform maps each to its native glyph): dial, call, answer, hang up, reject, mute, unmute, hold, resume, transfer, add call, merge/conference, dial pad, speaker, headset, bluetooth, history incoming/outgoing/missed, registered, registering, failed, lock (SRTP), unlock/warning (no SRTP), certificate warning, search, settings, delete, copy. No custom icon is drawn unless no native glyph exists; any custom icon is a single-colour SVG at 16/20/24 px.

## 7. Core components

| Component | Spec |
|---|---|
| Account status pill | Height 20 px (desktop) / 24 pt (mobile), `radius-pill`, `space-2` horizontal padding; 8 px dot in state colour + `label` text ("Registered", "Registering…", "Failed: 403"); tooltip/long-press shows SIP status and reason; dot animates only for Registering unless reduced motion. |
| Dial pad | 3×4 grid (1-9, `*`, 0, `#`), key 96×48 px desktop at 360 px width (flexible), ≥ 72×56 pt mobile; digit in `title`, letters in `caption`; long-press `0` yields `+`; press feedback `motion-fast`; each press also sends DTMF while a call is active. |
| Call card | `surface` + `elev-1`, `radius-lg`, `space-4` padding; row 1: remote name/URI (`title`), state pill; row 2: account name, codec (e.g. "Opus") and lock icon (`text-secondary`); duration (`display` on the primary card, `body` tabular on secondary); action row of icon buttons (mute, hold, transfer, dial pad, add call, hang up). States per §8. |
| Multi-call list | Vertical stack of call cards; the foreground call is expanded, others collapse to a 36/56 px row with name, state, duration and Resume/Hang up; at most 4 entries; call-waiting entries are marked `state-incoming`. |
| Incoming call banner | `surface-raised` + `elev-2`, `radius-xl`; caller name (`title`), URI (`caption`), account; Answer (`state-ok` fill) and Decline (`destructive` fill) buttons ≥ 32 px desktop / 48 dp mobile; initial focus is on the banner container so a stray key press cannot answer, and Answer is reachable with one Tab; stays until answered, rejected or caller cancels. |
| Transfer sheet | Modal sheet (`elev-3`): mode toggle Blind / Attended; target field with history autocomplete; Blind: "Transfer" button; Attended: starts consultation call, then "Complete transfer" and "Cancel"; progress line from NOTIFY (Trying/Ringing/Done/Failed). |
| Audio device picker | Three dropdowns (Microphone, Speaker, Ringer) listing devices with "System default" first; disconnected selected device shown struck-through with hint; change applies immediately mid-call. |
| Level meter | 4 px tall horizontal bar (desktop) in `surface-sunken` track; fill `state-ok` up to −12 dBFS, `state-warn` −12 to −3, `state-error` above −3; 10 updates/s minimum; exposes numeric dB as accessible value; two meters (mic, speaker). |
| History row | 36/56 px; direction icon (in/out/missed, missed uses `state-error`), name/URI (`body`), account and time (`caption`), duration right-aligned tabular; click/tap = call back; context menu: copy URI, delete, call via account. |
| Settings forms | Single column labels above inputs, `space-2` label gap, `space-4` between fields; inline validation message under the field in `state-error` with icon; secrets use masked field with show toggle; insecure opts (verify off) use a warning banner in `state-warn`; changes apply explicitly with Save, except toggles which apply immediately. |
| Buttons | Primary (accent fill), Secondary (`surface` + `border-strong`), Tertiary (text only), Destructive (`destructive` fill); disabled uses `text-tertiary`/`border-subtle` plus platform disabled semantics. |
| Banners / toasts | In-app, non-modal, `elev-2`; types ok/warn/error with icon; persistent for errors, 4 s for confirmations. |

## 8. Call card state table

| State | Source (`dg_*`) | Indicator (colour + icon + text) | Duration | SRTP/codec row | Enabled actions |
|---|---|---|---|---|---|
| Dialing | `DG_CALL_DIALING` | `state-warn`, spinner, "Calling…" | hidden | hidden | Hang up |
| Ringing (outgoing) | `DG_CALL_RINGING` | `state-warn`, ring pulse, "Ringing…" | hidden | codec shown if early media | Hang up |
| Incoming | `DG_CALL_INCOMING` | `state-incoming`, phone-in, "Incoming call" | hidden | hidden | Answer, Decline |
| Connecting | `DG_CALL_CONNECTING` | `state-warn`, spinner, "Connecting…" | 00:00 | hidden | Hang up |
| Active | `DG_CALL_ACTIVE` + `DG_MEDIA_ACTIVE` | `state-ok`, phone, "Connected" | running | codec; lock icon when `srtp_active=1`, warning icon "Not encrypted" when 0 | all |
| Active, muted | Active + local mute flag | adds `state-warn` mic-off badge, "Muted" | running | as Active | all (Unmute) |
| Local hold | `DG_MEDIA_LOCAL_HOLD` | `state-warn`, pause, "On hold" | frozen display style, timer continues | as Active | Resume, Transfer, Hang up |
| Remote hold | `DG_MEDIA_REMOTE_HOLD` | `state-warn`, pause, "Held by remote" | running | as Active | Hold, Transfer, Hang up |
| Media error | `DG_MEDIA_ERROR` | `state-error`, alert, "No audio" | running | reason in tooltip | Hang up, Hold |
| Ended, normal | `DG_CALL_ENDED`, 200/BYE | `state-ended`, phone-down, "Call ended" + final duration | frozen | hidden | Call back, Dismiss |
| Ended, busy/rejected | sip_status 486/600/603 | `state-ended`, "Busy" / "Declined" | none | hidden | Call back, Dismiss |
| Ended, failed | sip_status ≥ 400 other | `state-error`, alert, "Failed: <status> <reason>" | none | hidden | Retry, Dismiss |
| Ended, missed | incoming, unanswered | `state-error`, phone-missed, "Missed call" | none | hidden | Call back, Dismiss |

Ended cards persist 3 s (desktop) before collapsing into history unless focused; the app never hides a failure reason.

## 9. Screen inventory

| ID | Screen | Desktop | Mobile | Notes |
|---|---|---|---|---|
| U-01 | Dial (entry, dial pad, recent, account selector) | main tab | main tab | |
| U-02 | Active call(s) / multi-call list | replaces content, or two-pane at ≥ 640 px | full screen | |
| U-03 | Incoming call | banner + OS notification | CallKit/Telecom UI plus in-app screen | |
| U-04 | Transfer sheet | modal sheet | bottom sheet | |
| U-05 | Conference view | within U-02 | within U-02 | shown only when FR-CONF-004 holds |
| U-06 | History | tab | tab | |
| U-07 | Accounts list (status pills) | settings section | settings section | |
| U-08 | Account editor (General, Transport and NAT, Media, Advanced) | tabbed form | stacked form | |
| U-09 | Audio settings (devices, meters, codecs) | settings section | settings section | |
| U-10 | Security and network (TLS verify, SRTP, outbound proxy, ICE/STUN/TURN) | settings section | settings section | |
| U-11 | General (theme, notifications, start-up, history toggle, language) | settings section | settings section | |
| U-12 | Diagnostics (log level, redacted log export, version, licences) | settings section | settings section | |
| U-13 | First run (add account or continue with none; no sign-in) | single dialog | single screen | |
| U-14 | Permission explainers (microphone, notifications, battery) | macOS/Windows prompts | Android/iOS | |

## 10. Layout

| Aspect | Spec |
|---|---|
| Desktop default window | 360 × 600 px logical, resizable, minimum 320 × 480, remembers size and position; always-on-top is optional (OQ-U03). |
| Desktop structure | Top bar 40 px (account switcher with status pill, overflow menu); content area scrolls; bottom navigation 48 px (Dial, Calls, History, Settings). |
| Wide desktop | At width ≥ 640 px: two panes, left 280 px navigation/list, right detail (call, history item, settings); at ≥ 960 px content max width 640 px centred in the right pane. |
| Mobile | Single column, 16 px gutters, bottom tab bar (Dial, Calls, History, Settings), in-call screen full screen with controls in a 3×2 grid ≥ 56 dp, banner for call-waiting. |
| Tablet | Uses the wide-desktop two-pane layout at ≥ 600 dp / pt width. |
| Safe areas | Respect notches, system bars and keyboard insets on mobile; no fixed bottom bar behind the system gesture area. |

## 11. Keyboard shortcuts (desktop; proposed, conflicts to be checked per OS in M5-M7)

`Mod` = Ctrl on Windows/Linux, Cmd on macOS.

| Action | Shortcut |
|---|---|
| Focus dial field | `Mod+L` |
| Place call | `Enter` in dial field |
| Answer incoming | `Mod+Shift+A` |
| Hang up / decline | `Mod+Shift+H` |
| Mute / unmute | `Mod+Shift+M` |
| Hold / resume | `Mod+Shift+P` |
| Open transfer sheet | `Mod+Shift+T` |
| Send DTMF digit | `0-9`, `*`, `#` when focus is not in a text field |
| Switch to call 1-4 | `Alt+1..4` (Win/Linux), `Option+Mod+1..4` (macOS) |
| Go to Dial / Calls / History / Settings | `Mod+1..4` |
| Open settings | `Mod+,` |
| Redial | `Mod+R` |
| Copy remote URI | `Mod+Shift+C` |
| Close sheet/dialog | `Esc` |

Global (system-wide) hotkeys are out of scope (OQ-U04). Shortcuts are listed in menus on macOS/Linux and in tooltips on Windows.

## 12. Accessibility requirements

| Area | Requirement |
|---|---|
| Labels | Every interactive element has a localised accessible name; icon-only buttons name the action ("Mute"), toggles expose state ("Mute, on"). |
| Live announcements | Incoming call, call state transitions, registration failure and transfer outcome are announced (polite; incoming call assertive). |
| Focus order | Top bar, content in reading order, call actions left to right (mute, hold, transfer, dial pad, add, hang up last), bottom navigation. Focus never moves unprompted except to a newly opened modal; closing returns focus to the invoker. |
| Focus visibility | 2 px `focus` ring, offset 2 px, ≥ 3:1 against adjacent colours in both themes. |
| Targets | ≥ 44 pt iOS, ≥ 48 dp Android, ≥ 24 px desktop (NFR-055). |
| Text scaling | Layout reflows at 200 % text scale; no truncation of state text, ellipsis only for URIs with full text via accessible value. |
| Reduced motion | Per §4; no auto-playing animation. |
| Contrast | §5.3; high-contrast OS modes map to system colours without losing state icons. |
| Colour independence | Every state has an icon and text (§5.2, §8). |
| Dial pad | Keys announced as digit plus letters; hold feedback via haptic on mobile. |

## 13. Platform adaptation rules

| Must be identical on every platform | Allowed platform adaptations |
|---|---|
| Token names and values in §2, §4, §5 (colour hex values, spacing scale, radii, motion durations) | Use of native control chrome, title bars, scrollbars, menus and dialogs |
| The state vocabulary and its colour/icon/text mapping (§5.2, §8) | Font family and rendering per §3 and size following platform text styles |
| The set of screens and the information shown per call card | Navigation pattern: bottom tabs vs sidebar at wide widths; macOS menu bar items; Windows title-bar integration |
| Dial pad layout (3×4) and key order | Icon glyph shapes per §6 |
| Call action order in the call card | Keyboard modifiers (Mod mapping), shortcut display style |
| Wording of status texts (English source strings) | Platform-conventional wording for permission and OS prompts |
| Meaning of the SRTP lock and "Not encrypted" warning | Haptics, system sounds, ringtone defaults |
| Light and dark themes both provided | Material You dynamic colour on Android may be offered as an **optional** theme, never the default, and must keep state colours and contrast (OQ-U05) |
| Reduced-motion and accessibility behaviour | Window management (tray, menu-bar extra, mini window) |

## Open questions

| ID | Question |
|---|---|
| OQ-U01 | **Resolved**: Canonical tokens are authored in `docs/design/tokens.json` and emitted to Go, Kotlin, and Swift by `apps/desktop-mygo/internal/tokens/gen`. |
| OQ-U02 | Which freedesktop/Qt icon theme is the named Linux baseline (Breeze, Adwaita, bundled subset) and which licence-compatible subset ships? |
| OQ-U03 | Should the desktop window offer an always-on-top compact mode? |
| OQ-U04 | Are global system-wide answer/hang-up hotkeys wanted? |
| OQ-U05 | May Android offer Material You dynamic colour as an optional theme? |
| OQ-U06 | Are the proposed shortcuts accepted, and are Windows `Ctrl+Shift+*` combinations free of conflicts with WinUI, Narrator and common headsets? |
| OQ-U07 | **Resolved**: Unified cobalt blue accent (`#013DC4` light / `#8DB4FF` dark) paired with warm stone neutrals, contrast-verified in CI. |

## Amendment 2026-11-14 — desktop settings live in a dedicated window (owner decision)

Supersedes the desktop parts of the structure, settings-form and shortcut sections above where they conflict.

| Topic | Now |
|---|---|
| Settings location | A separate native settings window per platform (macOS: `Settings` scene, toolbar tabs; Windows: settings page/window; Linux: preferences dialog). Not a tab of the main window. |
| Panes | General (appearance System/Light/Dark, menu-bar/tray behaviour, notification status), Accounts (list + add/edit), Audio (devices, microphone access). More panes are added as features land; no placeholder panes. |
| Main window navigation | Dial, Calls (History when it exists) plus a trailing Settings icon button. No Accounts or Settings tab. |
| Empty state | With no accounts, the Dial screen shows a primary "Add account…" button that opens Settings ▸ Accounts. |
| Settings controls | Native platform form controls that apply immediately (no explicit Save) in the settings panes. The account add/edit form keeps labels-above-inputs and explicit Save. |
| Theme | User-selectable System / Light / Dark, applied to every window and menu of the app at once and before the first window appears. |
| Shortcuts (desktop) | Mod+1 Dial, Mod+2 Calls, Mod+, Settings. The former "go to Settings/Accounts tab" shortcuts are removed. |
| Mobile | Unchanged: settings remain a screen reached from the main navigation. |

## Amendment 2026-11-14 (2): platform density

On Windows and Linux every text role below `heading` is 1 px larger than the section 3 scale (body 14, title 16, label 13,
caption 12; line heights +2) and controls are one size up (standard controls medium instead of small, secondary in-row
controls small instead of extra small). macOS values are unchanged.

## Amendment 2026-12-09: canonical JSON cobalt tokens (supersedes Amendment 2026-11-14 (3))

Supersedes Amendment 2026-11-14 (3) (the interim violet refresh) and resolves `OQ-U01` and `OQ-U07`. Desktop, Android, and iOS now share one canonical token source at `docs/design/tokens.json` with identical warm-stone neutrals, cobalt blue primary accents (`#013DC4` light / `#8DB4FF` dark), semantic call states, spacing, motion durations, and 4 px control corner radii (`radius-sm: 4`, `radius-md: 6`, `radius-lg: 8`, `radius-xl: 12`, `radius-pill: 999`).

- **Single source of truth**: `docs/design/tokens.json`.
- **Code generation**: Run `go run ./internal/tokens/gen` from `apps/desktop-mygo` to regenerate:
  - `apps/desktop-mygo/internal/tokens/tokens_gen.go`
  - `apps/desktop-mygo/internal/core/present/design.go`
  - `apps/android/core-logic/src/main/kotlin/org/dringg/app/core/design/Tokens.kt`
  - `apps/apple-shared/Sources/DringgAppCore/DesignSystem/Colors.swift`
  - `apps/apple-shared/Sources/DringgAppCore/DesignSystem/Tokens.swift`
- **CI enforcement**: `.github/workflows/core.yml` runs `go run ./internal/tokens/gen --check`, rejecting any pull request where generated files are stale or any text/UI color pair fails WCAG 2.x contrast rules (≥ 4.5:1 text, ≥ 3:1 borders and focus rings).
- **Dial keys**: Crisp rounded-rectangle keys (`radius-sm` = 4 px/dp) across Desktop and Android instead of violet circular keys, preserving native touch-target minimums (48 dp Android, 44 pt iOS) and native typography (Geist on Desktop, Roboto on Android, SF Pro with Dynamic Type on iOS).
