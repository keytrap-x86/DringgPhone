# UI design system (shared specification)

Status: specification (DOC-002). This is a **spec shared across apps, not a UI runtime**: each app implements it with its native toolkit (WinUI 3, SwiftUI, Compose, Qt 6). Tokens are authored once in a data file (format and location: open question OQ-U01) and consumed by per-platform generators or by hand until then. No component here exists yet. Requirements trace to FR-UI-* and NFR-050..059.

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

All values are exact; ratios are WCAG 2.x relative-luminance contrast computed against the stated surface (measured by script during DOC-002; CI must re-check, NFR-051). Neutrals carry a slight cool tint; the single accent is blue.

### 5.1 Surfaces and text

| Token | Light | Dark | Role |
|---|---|---|---|
| `bg` | `#F4F5F7` | `#121418` | window background |
| `surface` | `#FFFFFF` | `#1B1E23` | cards, lists, inputs |
| `surface-raised` | `#FFFFFF` | `#242830` | menus, banner, dialogs |
| `surface-sunken` | `#ECEEF1` | `#0E1013` | wells, dial entry background, meters track |
| `border-subtle` | `#D8DCE2` | `#2D323B` | decorative dividers (no contrast requirement) |
| `border-strong` | `#7C8493` | `#6B7482` | input and control outlines (≥ 3:1) |
| `text` | `#1A1D21` | `#ECEFF3` | primary text |
| `text-secondary` | `#555D6B` | `#A7AFBC` | secondary text |
| `text-tertiary` | `#626977` | `#8E97A5` | hints, disabled-adjacent metadata (not used on `surface-raised`) |
| `accent` | `#2B5FD9` | `#7FA5FF` | links, primary buttons, selection, focus |
| `on-accent` | `#FFFFFF` | `#0B1020` | text/icon on accent fills |
| `accent-subtle` | `#E4ECFC` | `#1F2C4A` | selected row, incoming highlight background |
| `focus` | `#2B5FD9` | `#7FA5FF` | focus ring (same as accent) |

### 5.2 Semantic state colours

| Token | Light | Dark | State(s) | Always paired with |
|---|---|---|---|---|
| `state-ok` | `#1B7A3A` | `#4CC27A` | account registered; call active | check/phone icon + text |
| `state-warn` | `#8A5700` | `#E8B04B` | account registering; call on hold; connecting | spinner/pause icon + text |
| `state-error` | `#C0262D` | `#FF7A7A` | registration failed; media error; call failed | alert icon + text |
| `state-incoming` | `#2B5FD9` | `#7FA5FF` | incoming call (same hue as accent) | phone-in icon + text, motion-ring |
| `state-ended` | `#5E6674` | `#9AA3B0` | call ended; account disabled | phone-down icon + text |
| `destructive` | `#C0262D` | `#FF7A7A` | hang up, reject, delete | label text; filled button text `#FFFFFF` / `#1A0505` |

### 5.3 Contrast (ratios)

| Foreground | Light on `surface` / `bg` / `surface-sunken` | Dark on `surface` / `bg` / `surface-sunken` |
|---|---|---|
| `text` | 16.91 / 15.50 / 14.55 | 14.49 / 15.99 / 16.52 |
| `text-secondary` | 6.64 / 6.08 / 5.71 | 7.56 / 8.34 / 8.62 |
| `text-tertiary` | 5.52 / 5.06 / 4.75 | 5.67 / 6.25 / 6.46 |
| `accent` | 5.61 / 5.15 / 4.83 | 6.95 / 7.66 / 7.92 |
| `state-ok` | 5.40 / 4.95 / 4.64 | 7.41 / 8.17 / 8.44 |
| `state-warn` | 6.10 / 5.59 / 5.25 | 8.55 / 9.43 / 9.75 |
| `state-error` / `destructive` | 5.90 / 5.41 / 5.08 | 6.62 / 7.30 / 7.55 |
| `state-ended` | 5.79 / 5.31 / 4.98 | 6.56 / 7.23 / 7.48 |
| `border-strong` (non-text, ≥ 3:1) | 3.76 / 3.45 / 3.24 | 3.54 / 3.90 / 4.03 |

On `surface-raised` (dark `#242830`): `text` 12.81, `text-secondary` 6.69, `accent` 6.14. Fills: `on-accent` on `accent` 5.61 (light) / 7.87 (dark); `#FFFFFF` on `destructive` 5.90 (light); `#1A0505` on dark `destructive` 7.79. All text pairs meet ≥ 4.5:1. `text-tertiary` on `surface-raised` is unmeasured and prohibited.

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
| OQ-U01 | Where and in what format are the design tokens authored and generated (e.g. JSON in `docs/design/` with per-platform generators)? |
| OQ-U02 | Which freedesktop/Qt icon theme is the named Linux baseline (Breeze, Adwaita, bundled subset) and which licence-compatible subset ships? |
| OQ-U03 | Should the desktop window offer an always-on-top compact mode? |
| OQ-U04 | Are global system-wide answer/hang-up hotkeys wanted? |
| OQ-U05 | May Android offer Material You dynamic colour as an optional theme? |
| OQ-U06 | Are the proposed shortcuts accepted, and are Windows `Ctrl+Shift+*` combinations free of conflicts with WinUI, Narrator and common headsets? |
| OQ-U07 | Is the single blue accent acceptable to the owner, or is a different hue wanted (contrast ratios must be recomputed)? |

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

## Amendment 2026-11-14 (2): platform density on the desktop app

Owner feedback from the first Windows run: controls and text looked undersized. The type scale in section 3 and the
compact control sizes were drawn for macOS. In the Rust desktop app (Windows, Linux) every text role below `heading`
is 1 px larger (body 14, title 16, label 13, caption 12; line heights +2) and controls are one size up (standard
controls medium instead of small, secondary in-row controls small instead of extra small). macOS values are unchanged.
The choice lives in one place: `apps/desktop/crates/dringg-app-ui/src/widgets.rs` (`COMFORTABLE`, `type_size`,
`Density::dense` / `Density::compact`); views never name a fixed control size.

## Amendment 2026-11-14 (3): desktop visual refresh

Owner feedback: the Windows app looked like a generic softphone. The Rust desktop app (Windows, Linux) gets its own
visual identity; the macOS and iOS apps keep the values of sections 2-5 until the owner decides to align them.
Authoritative values: `apps/desktop/crates/dringg-app-core/src/design/mod.rs` (the token tests pin them and keep the
contrast rules of 5.3: text roles at least 4.5:1 on bg, surface and sunken surface; on-accent / on-destructive at
least 4.5:1; strong border at least 3:1).

- Palette: violet-tinted neutrals and a violet accent (accent `#5746E0` / `#A69BFF`, bg `#F5F5FA` / `#0E0E14`).
- Radii 6 / 10 / 14 / 20; default window 380 x 680.
- Header: one row per account with an initials badge, the account name as title and a tinted state pill (icon + text).
- Navigation: icon above label, equal widths, the selected section on an accent-tinted pill.
- Dial pad: large borderless number field in a card, round 64 px keys, pill-shaped call button.
- Call cards and the incoming banner: 20 px radius, initials badge, pill-shaped actions; Answer stays first in Tab order.
- Engine state in the footer is a quiet dot + text; errors use a tinted background instead of a red outline.
