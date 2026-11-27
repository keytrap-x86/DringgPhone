# DringgPhone design system

The Tauri interface uses UI SDK's Svelte components for behavior, Svelte 5 runes for state, strict TypeScript, Tailwind v4 and Lucide icons. Installed component documentation is the implementation reference. Components are imported from their individual package entries.

The 2026-11-27 Windows `build:desktop` repair concerns native archive freshness and offline Cargo execution. It adds no UI or design-system changes; visual and accessibility evidence below retains its stated scope.

The primary desktop window uses the user-selected compact size: 320 × 560 by default, with a 320 × 480 minimum. At widths up to 640px it uses a 30px titlebar, a 46px bottom navigation bar and a 20px status strip. The dialer is a single column, with the dialpad and call action directly reachable; other views scroll vertically. Settings, contact/account forms, history metadata and call actions reflow to the narrow width. At larger user-resized widths the 190px sidebar and wider workspace remain available. The compact profile uses the operating system font at 12px, 11–12px primary control labels and 16px page titles (13px body and 21px titles in the wider layout). Compact buttons and inputs are 28px high, page headers 44–46px, settings rows use 9px vertical padding, and form/section gaps are 10–12px. Dial keys are 44–46px high and the call action is 30px high. Wider-layout controls are 30–32px high, corners typically 6px, and borders 1px. There are no decorative image dependencies.

Typography, spacing, radii, shadows, motion duration and focus indicators use centralized tokens. Porcelain light and warm charcoal dark themes use semantic CSS variables in `apps/tauri/src/app.css`. Explicit `data-theme="light"` or `"dark"` on the document root overrides system preference. Teal identifies primary actions, selected navigation and active settings; red identifies destructive actions and errors. Status always includes readable text alongside color. Reduced-motion preference suppresses animation and transitions.

Reusable wrappers live under `apps/tauri/src/lib/ui`: Button (primary, secondary, ghost, danger; small and icon), TextField (UI SDK Input with FieldLabel), SelectField (Select), SwitchField (Switch) and Modal (Dialog). Controls retain UI SDK state attributes, accessible names, keyboard behavior and focus handling. Global styling targets component parts and semantic classes. Password consumers must set `data-agent-secret` and must never persist secrets in web storage.

`Showcase.svelte` demonstrates actual interactive buttons, input, select, switch, checkbox, tabs, menu, context menu, tooltip, modal and toast primitives. Preview actions are local and do not alter SIP settings. The showcase is a verification surface rather than a claim of native SIP parity.

`WindowChrome.svelte` guards native calls with `isTauri()`. macOS uses compact traffic-light controls on the left; other platforms use controls on the right. Native commands handle minimize, close, maximize/fullscreen and the drag region. Focus listeners are disposed on unmount and asynchronous failures produce a visible status message. Actual window behavior requires native platform validation.

Validation evidence (2026-11-16): `pnpm check` passed with zero errors/warnings; `pnpm test` passed fourteen integration tests covering UI SDK agent discovery and changes, preference keyboard wiring, contact form submission/cancellation and dialog focus return. Twelve Playwright tests passed in Chrome on the macOS host with a test-only Tauri mock. Axe WCAG 2 A/AA and 2.1 AA scans reported zero violations on the dial and general settings screens in light and dark themes. The 380 × 680 default and 320 × 480 minimum layouts passed light/dark browser regression checks: no horizontal or document-level vertical overflow, all dial keys and the call action fully visible, five navigation controls reachable, settings popup fitting, and contact/account dialogs fitting. Compact settings axe scans also reported zero violations. The 760 × 540 resized layout retains its passing regression. Browser screenshots were inspected for the compact dial and dark settings. These checks validate frontend behavior with mocked IPC; the native app was additionally opened on macOS and exercised for startup, audio enumeration, fullscreen/restore and clean quit. Screen-reader operation, physical audio and other operating systems remain unverified. Shared SIP adapter tests separately passed against Asterisk with null audio.


## Native Android background calling (2026-11-16)

English/French native settings offer permanent background calling (off by default), battery settings, and optional
Hosted incoming calls. Notification permission is requested at explicit enable/enrollment. Hosted
invites use an unsaved secure native input; Compose state excludes credentials. Separate per-account consent discloses
provider credential upload/encrypted storage, gateway routing, preserved local data and linked-device removal effects.
The UI shows Registering this phone for push calls and disables upload until the current token is server-acknowledged;
rotation clears readiness. Current calls disable changes and confirmations. Unknown hosted state protects original
account edits/deletion. Gateway registration is distinguished from verified provider/call delivery; Force stop / Stop
still requires reopening. Android service, real Firebase registration and live zero-account cold-process FCM wake
passed; no call notice appeared from that push alone. Final synthetic SIPv8 produced a real incoming native SIP
notice after ordinary process death, then retracted it on caller cancellation and expired the wake lease. The
single-call lifetime had no transport recovery. Hosted visual/TalkBack and physical audio remain
unverified. Tauri controls are unchanged. See
[Android behavior and validation](ANDROID_BACKGROUND_CALLS.md).

The bounded hosted service is deployed. UI readiness labels continue to reflect client/server token acknowledgement
and gateway registration; the real FCM wake proof alone does not establish provider reachability or audible ringing.


## Audio device layout

Audio settings use vertically stacked, full-width device selectors with visible labels. Device names wrap instead of being forced into the 145px side-by-side preference column. The device panel has 12px padding and separation; the system-settings action sits outside the panel with a 12px gap. The denser compact profile retains the 320 × 560 default and 320 × 480 minimum window bounds. The refined profile passed14 frontend tests and12 browser tests, including audio label visibility, selection, action spacing and accessibility at both compact sizes/themes. The rebuilt native app was visually checked with the real MacBook microphone and speakers; complete French device names are visible.

### Bounded modal surfaces (2026-11-16)

`Modal.svelte` accepts an optional `footer` snippet. Its header and footer remain outside `.modal-body`, whose `min-height: 0` and vertical scrolling keep long forms within the viewport. The dialog uses a 12px viewport inset and a maximum height of the viewport minus 24px. Footer submit controls associate with the body form using the native `form` attribute, preserving form validation and submission. Account editing, call transfer and macOS import use the dedicated footer. Existing UI SDK focus management, Escape handling and busy dismissal guards remain in place.

Eight executed Chrome tests cover account dialogs at 320 × 480/560 in both languages and themes. The French 320 × 560 screenshot was inspected with the complete header and footer visible; native verification of this correction is pending. No window enlargement or additional typography reduction was needed.

## Availability and contact presence

The compact footer exposes a 24px availability selector with a separate SIP connection label. Its selected Available/Busy/Away/Do Not Disturb value is persistent; a neutral dot while disconnected avoids implying reachability. The menu uses UI SDK Select behavior, keyboard navigation, focus return and a pending state. Contact rows show localized text alongside dots so presence is understandable without color. Unknown remains distinct from offline. The footer fits the 320×480 minimum without hiding dial actions or navigation.

## Windows chrome verification

The release uses the Windows GUI subsystem, so launching it does not create a console window. Four Chrome checks with a Win32 navigator and mocked Tauri IPC cover 320×480 and 320×560 in both themes: all three Windows chrome controls, dial keys, Call, navigation and availability footer fit without document overflow. Minimize/maximize issue the expected native commands and no Mac traffic lights appear. This is browser evidence; native Windows/WebView2 rendering, scaling and window-manager behavior remain unverified.

## Native Android incoming screen and sound update (2026-11-16)

Implemented CallStyle Answer/Decline, a non-exported secure call-only Activity, optional full-screen-access settings, and a visible microphone foreground-service handoff shared with the existing in-app Answer controls. Android owns the service’s actual incoming ringtone on a versioned channel; the process MediaPlayer is suppressed before posting and uses subscriber-ordered state when ownership is released. Foreground operation without the service keeps its single player. Fake/null-audio alerts remain silent, channel/user sound choices are respected, and no volume/DND override is introduced. Stale sessions/calls are rejected and failed native Answer restores a still-ringing call’s alert state.

Executed validation passed 7 ringtone ownership tests, 3 incoming-session policy tests and 66 core Store tests; native FCM debug/app-test assembly and lint passed with zero warnings/errors. A separate disposable Android 17/API37 arm64 AVD passed all 9 focused instrumented checks: 6 incoming-screen cases, 2 CallStyle/service lifecycle cases and 1 visible Answer with notification permission denied. These cover real OS permission-grant continuation, stale sessions, queued caller cancellation, long caller layout, microphone-type promotion, call-owned lifetime and ending cleanup using a silent fake engine. Foreground Answer remains available without notification permission; background waiting/push still requires it. Earlier SIPv8 validates cold SIP/notification lifecycle. Audible playback, automatic locked-screen delivery, secure-PIN permission flow, actual microphone/media and physical hardware remain unverified for this update. The user’s real-account AVD is preserved; injected tests run only on a separate disposable AVD. No Tauri verification changes. See [the Android record](ANDROID_BACKGROUND_CALLS.md).


### User-reported emulator confirmation, 2026-11-16

After the incoming-call UI update, the existing real-account emulator was closed normally from Recents with its display asleep and audio enabled. The user then reported that it works. This is user-reported confirmation of incoming ringing/call-screen behavior on that emulator; it is not independent evidence of physical-device behavior, answered microphone/media, secure-PIN handling, or hosted FCM delivery for that real SIP account. That historical build used an operator invitation; the newer saved-account setup revision below removes invitation entry from the user flow.

## Native Android saved-account setup and Offline update (2026-11-16)

Current source removes invitation entry and extra signup from the user flow: explicit consent for an existing saved SIP account establishes installation-key-bound access automatically, acknowledges the current FCM token, then uploads only that account’s provider credentials. A bounded/cancellable in-memory request handles asynchronous tokens and rejects changed account settings; no secret enters UI state.

Direct/Hosted routing is independent of On/Off. Hosted Off persists an encrypted desired intent, unregisters/persists locally before requesting the cloud pause, and retains its route with pending/unknown remote state on failure. Cold restoration and native binding forwarding prevent paused re-registration. Resume restores current push parameters. Use direct SIP instead preserves On/Off; Disconnect hosted calling and go offline disables affected profiles before confirmed remote cleanup. Separate phone/gateway and timestamped provider status replace the ambiguous bare Registered badge.

Final native FCM Android validation passed all 113 app JVM tests across 18 suites with zero failures/errors/skips, debug assembly and zero-warning/error lint. The final upload-race regressions also verify pending-setup edit/delete/availability guards and rejection of stale returned credentials without auto-deleting remote accounts. This includes automatic enrollment, pending-token consent continuation/cancellation, Offline/retry/status handling, native paused forwarding and late-Incoming terminal cleanup. Actual Android Keystore enrollment instrumentation passed 1/1 on disposable emulator-5556, with four frozen-Python and four independent Java P256 proof verifications, lost-reply recovery, key/bearer reconstruction and revoke→fresh-bearer enrollment using the same key. Two fixture revocations and cleanup completed; it used zero SIP accounts. The schema5 gateway image is deployed; all 9 public HTTPS automatic-enrollment smoke checks passed with exact ephemeral cleanup and no SIP accounts. The final debug APK was installed with -r on the real-account emulator with unchanged UID, no cleared data and no private-value reads. At that rollout checkpoint the gateway had zero provider accounts; it did not verify real-provider hosted routing/media. Backend source passed 134 tests and actual isolated Asterisk REGISTER→Expires:0/200→registration-object removal→Disabled→resume proof; this is synthetic evidence. Earlier incoming-screen release Kotlin/R8 passed without release packaging/signing. Real external-provider/new-client deployment, actual media and physical-device gates remain separate. Tauri verification is unchanged. See [the Android record](ANDROID_BACKGROUND_CALLS.md).

The new incoming-availability guard rejects late/new Incoming events for Off or retired accounts before ringtone/notification projection and queues native rejection off the event thread. Existing calls are preserved. Real terminal events still retire any preceding media-only placeholder so rejected calls cannot leave a ghost live call. This closes the asynchronous unregister/pending-network window without claiming the external PBX has already acknowledged a pause.

Saved-account/Offline checkpoint: **113/113 app JVM tests**, zero-warning/error lint and debug build passed. Native FCM debug APK
SHA256 `aa6db40e8dc7b7a19e9a81b14436fbcd25d21fbd64555a722cab01e322ebc313`; backend image
`3839918f94165a9e543169a0409a4dff3b99864e8ab0b5570db3fd9404dbf07a` is deployed. Nine public automatic-enrollment/
revocation smoke checks passed with exact cleanup. The final APK was installed with `-r` on emulator-5554 with
unchanged UID and preserved data, then launched. Real-provider hosted routing/media and physical-hardware behavior
were not verified by that checkpoint; credential upload requires explicit account consent.

## Native Android Settings hierarchy and copy (2026-11-16)

Accounts remain first, with one compact provider-status summary in each hosted account card. Calling follows with initially collapsed Hosted calling and Call permissions cards. Account-specific Connection details, About hosted calling and How background calls work keep secondary text available on demand. About discloses version information and diagnostics. Appearance remains a direct control.

Disclosure headers use a minimum 64dp height, a chevron, button semantics and localized Expanded/Collapsed state descriptions; action rows use a minimum 56dp height. Expansion survives Compose state restoration. The page remains vertically scrollable. English and French wording is shorter, including demo diagnostics, without removing upload/password-storage consent, preserved local settings, linked-device effects or pending remote-change explanations. On/Off and Direct/Hosted remain separate concepts.

The combined Settings/status source passed all 120 app JVM tests, native FCM debug/app-test assembly, zero-warning/error lint and all-bundle translation parity. The final APK passed four synthetic English/French × font-scale 1/1.5 Settings-content cases, producing 20 screenshots. Representative main/details/large-text consent views were inspected without clipping or localization issues. The tests render Settings content with safe-drawing padding, not production bottom tabs; font scaling is local to the Compose fixture. The same APK was installed in place on the real-account emulator without resetting data. Earlier incoming-screen and desktop visual evidence retains its original scope.

Hosted contact availability uses Unknown because the gateway does not relay presence. Phone Connected describes only the phone-to-gateway leg. The provider label uses a separate safe observation, refreshes every 15 seconds while Settings is STARTED and becomes Unknown when its observation is older than 60 seconds. Pending Off remains visible independently of observation expiry. A failed upstream registration is reported as failure; Asterisk's “Rejected” enum must not be presented as proof that a password was rejected. The user-confirmed WeAccess restriction on non-French source IPs blocks the previous Amsterdam gateway. The user selected their own French server; the completed French cutover is recorded below. See [the Android record](ANDROID_BACKGROUND_CALLS.md).

The French migration is complete for server configuration/data/public readiness. Native and stored provider
registration are now Registered at generation 46/applied 46, so the provider observation can report that result
independently of the phone leg. No phone TLS contacts were present at verification; no call-screen or media success
is inferred. The initial DNS bootstrap failure is resolved, temporary migration access is removed and the user’s
DDNS alias is preserved. Source 141/141 and deployment proofs are in
[the deployment record](../infrastructure/hosted-push-gateway/DEPLOYMENT.md). This migration adds no layout,
physical-device or Tauri verification; earlier Android 120/four Settings cases retain their scope.


## Hosted caller-name encoding correction (2026-11-16)

Caller text remains the SIP-authoritative identity. The backend correction preserves accents without a display-layer substitution for U+FFFD; valid Unicode and withheld/anonymous identities remain unchanged. The caller number, presentation, layouts and Android ringtone ownership are unchanged. The full backend suite passed 150/150 tests. Four isolated network-none Asterisk 20.6 cases under the 96-PID/384 MiB/0.75-CPU limits reproduced the pre-fix loss and verified repaired Latin-1/CP1252 smart quotes plus unchanged valid UTF-8 on the actual TLS phone From header; cancellation left zero channels. The worker-only French image `10dad1631db620ac10adfbcf4d9de714fde0362da961edca43871ca51aedc430` is deployed. Remote 4/4 image validation passed under the same limits; public health 200, anonymous-account 401 and hostname-trusted SIP TLS 5061 passed. Provider registration is Registered with zero channels, and the gateway/renewal timer are active. Database/secret mounts, runtime isolation, DNS/network and all 26 other containers were preserved. Real-provider repeat calls, Android notification display after this fix and answered media remain separate field checks. Earlier Android visual/accessibility and Tauri evidence retains its scope.
