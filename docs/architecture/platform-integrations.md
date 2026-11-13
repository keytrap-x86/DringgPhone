# Platform integrations

Design document. API names are given from design-time knowledge and must be verified at implementation time.
Mobile specifics (CallKit, Telecom, push) live in `mobile-lifecycle.md`. Nothing here is implemented or tested.

## 1. Matrix

| Area | Windows | macOS | iOS | Android | Linux |
|---|---|---|---|---|---|
| Credential store (ADR 0004) | Windows Credential Locker (`PasswordVault`) | Keychain | Keychain | Android Keystore-backed storage (ADR 0004: "EncryptedSharedPreferences successor"; concrete API open) | libsecret (Secret Service) |
| Notifications | Toast (Windows App SDK `AppNotification`) | `UserNotifications` | `UserNotifications` + CallKit | `NotificationManager` channels; full-screen intent | `org.freedesktop.Notifications` (Qt/`QSystemTrayIcon`) |
| Audio device / route API | MMDevice/WASAPI enumeration (app lists; core opens) | CoreAudio `AudioObject` | `AVAudioSession` route | `AudioManager` / `AudioDeviceInfo`, communication device | ALSA / PulseAudio / PipeWire (see `media-engine.md`) |
| Network-change detection | `NetworkChange` / `INetworkListManager` | `NWPathMonitor` (Network.framework) | `NWPathMonitor` | `ConnectivityManager.NetworkCallback` | NetworkManager D-Bus or `QNetworkInformation`; netlink alternative open |
| Autostart | Registry Run key or Startup task (packaging-dependent) | Login Item (`SMAppService`) | n/a | Boot receiver only if foreground-service mode enabled | XDG autostart `.desktop` file |
| Tray / menu bar | Notification area icon | `NSStatusItem` menu-bar item | n/a | Ongoing notification | `QSystemTrayIcon` / StatusNotifierItem (not on every desktop) |
| URL handlers `sip:`, `tel:` | URI protocol registration (MSIX `uap:Protocol`) | `CFBundleURLTypes` | `CFBundleURLTypes`; `tel:` handling is limited for third-party apps | Intent filters `ACTION_VIEW` (`sip`, `tel`, `sips`) | `.desktop` `MimeType=x-scheme-handler/sip;x-scheme-handler/tel` |
| Packaging | MSIX (and/or installer; choice open) | `.app` in notarised `.dmg` | `.ipa` | AAB (Play) / APK | AppImage / Flatpak / distro packages (choice open) |
| Signing | Authenticode (code-signing cert; MSIX requires trusted signing) | Developer ID + notarisation + hardened runtime | Apple Developer provisioning (distribution: ADR 0005 R-01) | Play App Signing / upload key | Package-signing per channel (Flatpak/GPG); none mandatory for AppImage |

`sips:` support follows `sip:`. Whether `tel:` is handled by default on desktop is open (PI-1).

## 2. What the app does vs what it asks the core

| Concern | App does | Asks core via ABI | Core never does |
|---|---|---|---|
| Credentials | Read/write the secure store; pass password in `dg_account_config` at each launch | `dg_account_add` | Touch Keychain/Locker/Keystore/libsecret |
| Notifications | Post OS notification on `DG_EVENT_CALL_STATE` (INCOMING, missed from ENDED); handle actions | Answer/hangup via `dg_call_*` | Call any notification API |
| Audio devices | List devices in UI, store the user choice, apply it; route policy (speaker, Bluetooth) | Planned enumeration/selection/hot-plug APIs (not yet in header) | Open OS audio-session APIs |
| Network change | Detect interface/connectivity change; debounce | `dg_engine_handle_network_change` | Poll OS connectivity |
| Autostart / tray / menu bar | Entire behaviour; start minimised; keep process alive | Create engine; add accounts | Know about UI or process lifetime |
| URL handlers | Receive `sip:`/`tel:` URI from OS; pass the raw string to the core for validation; show the confirm UI before dialling | `dg_call_make` (validates `destination`) | Register OS schemes |
| History/settings | Display | Planned persistence queries (ADR 0004) | Render |
| Logging | Supply `on_log` sink, write to platform log, bound file size | Log level, redaction | Write log files itself (sink only; file policy open, PI-2) |
| Lifecycle | Create engine once per process (ADR 0009); destroy on exit, not from callback | `dg_engine_create/destroy` | Manage app lifecycle |
| Packaging / signing | Everything | none | n/a |

## 3. Platform notes

| Platform | Notes |
|---|---|
| Windows | Packaged vs unpackaged WinUI 3 affects toast activation and protocol registration (open, PI-3). Callbacks via `DispatcherQueue.TryEnqueue`. Core DLL built with `DRINGG_BUILD_SHARED` (`DG_API`/`DG_CALL` in header). |
| macOS | Hardened runtime needs microphone entitlement (`com.apple.security.device.audio-input`) and a usage string; sandbox/network-client entitlements if sandboxed (App Store path is ADR 0005 R-01). |
| iOS | `NSMicrophoneUsageDescription`; background modes `audio` and `voip` (PushKit); CallKit provider configuration. |
| Android | `RECORD_AUDIO`, `POST_NOTIFICATIONS`, foreground-service permissions (see `mobile-lifecycle.md`); native libs per ABI (arm64-v8a, x86_64 minimum; set open, PI-4). |
| Linux | Qt 6 desktop; tray availability varies under GNOME (needs extension); Wayland has no global hotkeys or reliable tray without portals. Sandboxed Flatpak needs `org.freedesktop.portal` access to audio and secret service. |

## 4. Permissions at first use

| Permission | Platforms | When requested |
|---|---|---|
| Microphone | all | Before first call or on first answer (app decides), never by the core |
| Notifications | iOS, macOS, Android 13+, Windows (implicit) | App onboarding |
| Local network (iOS 14+) | iOS | Only if the registrar is on the LAN; behaviour needs validation |
| Bluetooth (Android 12+ `BLUETOOTH_CONNECT`) | Android | When routing audio to BT |

## 5. Event-to-OS mapping (app layer)

| Core event | Desktop app reaction | Mobile app reaction |
|---|---|---|
| `DG_EVENT_REG_STATE` FAILED | Status indicator in tray/menu bar and account list; flag if TLS verification is off | Banner in app; no OS notification by default |
| `DG_EVENT_CALL_STATE` INCOMING | Toast with answer/decline; ring via app-played sound | CallKit / Telecom incoming UI |
| `DG_EVENT_CALL_STATE` ENDED without ACTIVE (incoming) | Missed-call notification | Missed-call notification |
| `DG_EVENT_CALL_MEDIA` `srtp_active` | Lock/unlock indicator on call screen | Same |
| `DG_EVENT_DTMF` | Optional local tone | Same |

## 6. Marshalling per toolkit

| Platform | Event thread to UI thread | Teardown |
|---|---|---|
| Windows | `DispatcherQueue.TryEnqueue` | Destroy engine, then free `GCHandle` |
| macOS/iOS | `AsyncStream` consumed on `@MainActor` | Destroy engine, then release retained `user_data` |
| Android | `SharedFlow` on `Dispatchers.Main` | Destroy engine, then delete JNI global ref |
| Linux | `Qt::QueuedConnection` | RAII wrapper destroys engine |

## Open questions

| ID | Question |
|---|---|
| PI-1 | Whether the desktop apps register as default handlers for `tel:`, or only `sip:`/`sips:`. |
| PI-2 | Log file location, rotation and retention policy per platform. |
| PI-3 | Windows: MSIX packaged vs unpackaged distribution. |
| PI-4 | Android ABIs shipped; Linux packaging format(s); signing key custody. |
| PI-5 | Linux network-change source (NetworkManager D-Bus vs `QNetworkInformation` vs netlink). |
| PI-6 | Android secure-storage API choice (ADR 0004 names it only as "Keystore-backed ... successor"). |
