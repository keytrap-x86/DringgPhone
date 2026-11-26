// Package kit is the component library of the native app: the shadcn-style
// controls rebuilt on MyGo's ui primitives, from the shared tokens. Every
// component of every window comes from here. Reference component: Button
// (button.go, button_test.go); copy its shape.
//
// Conventions every component follows (details and tests: docs/conventions.md):
//
//  1. Signature. func Name(c *ui.Context, p NameProps) ui.Element. Props are a
//     struct with a zero value that means "the default look". The returned
//     element is the control: the caller reads .Clicked() / .Changed() on it.
//     A component never owns application state; the caller passes pointers
//     or booleans and handles the events. Sanctioned variant: a component
//     that is a set of controls rather than one (Segmented, NavBar, Keypad)
//     returns a result struct (SegmentedResult, NavBarResult, KeypadResult:
//     what the user did in this frame, and the Rect of the whole for
//     anchoring), because there is no single element to read the event on.
//     StatusChip returns a struct that embeds its element (so .Clicked() and
//     .Bounds() read as usual) and adds the Rect to anchor a popover to.
//  2. Theme. The first line is env := theme.Of(c). Colors, radius, durations
//     and type come from env.P (a *tokens.Palette) and package tokens, never
//     from literals and never from c.Theme(). No app-local palette.
//  3. State is drawn from the element itself, in this order: disabled,
//     pressed, hovered, focus-visible. A pure function look(env, props,
//     state) returns every color so it can be tested without a window.
//  4. Focus. MyGo's own ring is switched off (FocusRing(false)) and the
//     shadcn ring is drawn with focusRing: border and a 3 DIP ring of the
//     accent at 50 % (ui-spec 1.9). That ring is under 3:1 against a surface,
//     so a control that sits beside the call controls, or that has a solid fill
//     (the call variants: Success, Danger), draws instead the full-accent 2 DIP
//     outline kept 3 DIPs off its box (supportOutline; ButtonProps.StrongFocus
//     for the other variants), and a text input in a high-contrast palette adds
//     hcInputOutline. App-level controls that the spec gives a 2 DIP accent
//     outline keep MyGo's ring and set FocusRingOffset and FocusRingColor
//     instead. Keyboard focus only: FocusVisible(), never Focused() (except for
//     a text input, which has no ring of its own). Every focus stop of the
//     phone2 gallery is measured on rendered pixels in four palettes
//     (focus_audit_test.go): at least 3:1 against what it replaces.
//  5. Motion. Transitions use tokens (MotionFast, Ease) through fade and
//     pressScale, which honour env.ReduceMotion: under reduced motion colors
//     jump to their target and scales stay 1. MyGo keeps animating colors under
//     ReduceMotion by itself, so never call AnimateColor directly.
//  6. Disabled. Element.Disabled(true) (MyGo dims to 50 %, the shadcn value).
//     Bars and tool buttons use DimDisabled(false) and tokens.DisabledOpacityBar.
//  7. Text goes through typography.go (Text, Style) so family, weight, size,
//     line height and letter spacing come from tokens.TextStyle.
//  8. Strings are passed in already translated; a component never imports i18n.
//  9. Accessibility. Icon-only controls need Label (AccessLabel) and a
//     Tooltip where the original had a title attribute. A component does not
//     panic or refuse to render a control that lacks its name (a crash in a
//     view is worse, and a missing translation must not take the window
//     down); the omission is caught by the audit instead: every gallery calls
//     kittest.AssertAllNamed(t, tt), which fails on any pressable or
//     focusable element without an accessible name. Add the call to the test
//     of every screen. A control that is not a tab stop on purpose (the window
//     controls of the title bar, the keys of a Keypad but one) stays named and
//     focusable by assistive technology (TabStop(false), never AccessHidden).
//  10. Tests use package kittest: render both themes, hover, press, focus by
//     Tab, disabled, reduced motion; assert colors with pixels or look().
//     kittest.Pixel renders the whole image on every call: read a region with
//     img := kittest.ImageOf(tt) and kittest.PixelAt(img, x, y).
//  11. Call controls (callguard.go). Every control that answers, declines,
//     hangs up or completes a transfer, wherever it is drawn (IncomingCallCard,
//     CallRow actions, CallBar, CallCard, CallControlRow, ConsultPanel), goes
//     through ONE mechanism: it claims Enter and Space as element shortcuts (so
//     a key is never a click), ignores key auto-repeat, accepts a key only
//     600 ms after it gained the focus, and reports at most once per CallID (one
//     latch for Answer and Decline, one for Hang up, one for Complete) until the
//     application changes CallID or raises Rearm after a failed attempt. HangUpButton is the standalone
//     Hang up; a screen that can show a call action in more than one place shares one CallLatch (the latch a widget keeps itself is lost when the
//     widget is swapped or remounted) (a screen's pinned bar; CallCardProps.NoHangUp drops the card's own button). The
//     guard and the latch are keyed by the call identity the application passes
//     (CallID, comparable: the call's id, never a position), so a button armed
//     for one call is never armed for another that comes to the same place.
//     Pointer and assistive presses are not guarded but are latched. Other
//     call actions (Switch, Hold, Mute, Transfer, Return) only ignore
//     auto-repeat. Enter on a RowList row only activates the row. IncomingCallProps
//     has Rearm too: it clears the latch ONLY (the guard clock and the focus grab
//     belong to the call, not to the attempt).
//  12. Anchored panels. A panel that hangs from a control and leaves the page
//     usable is a Popover (popover.go: non-modal, role dialog with a required name,
//     below or above with a flip, start or end aligned, focus into it on open and
//     back to the anchor on Escape, closed by Escape, a press outside or the focus
//     leaving); a panel that needs the whole window's attention is a Dialog. A
//     window narrower than tokens.PopoverMinWindowWidth uses the Dialog (PopoverFits).
package kit
