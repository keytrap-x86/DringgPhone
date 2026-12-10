# DringgPhone desktop (Go + MyGo) - screen specification

Status: design spec. Sources: MyGo v0.10.0 facts and the sibling product Dringg (read-only: `AGENTS.md` "Design direction", `packages/design`, `apps/desktop-native/internal/{kit,tokens,shell}`).
Conventions: `Mod` = Cmd on macOS, Ctrl on Windows/Linux. Labels are `EN / FR`; the FR text is the i18n key (Dringg convention). FR/EN strings here are proposals: the authoritative text stays the core catalogue. "Row" = a UI-xxx behaviour label (identifiers kept as labels). Everything marked NEW is behaviour added by this app. `PDN-n` = PRODUCT DECISION NEEDED (collected in section 13).

2026-11-27 foreground follow-up, explicitly requested by the user: an ordinary launch shows the main window; an explicit Dock/Finder reopen shows/restores it even when the process already runs in the tray. Every new ringing call also shows/restores the main window once, including when closed, hidden or minimized. Existing incoming controls remain visible above the current destination, preserving editor drafts. This supersedes the earlier PDN-4 recommendation to flash hidden windows only. Headless tests establish the controller contract; actual native foreground behavior remains unverified.

---

## 1. Principles and what deliberately changes

1. One window, one flow: the dial field, the calls and the status are always on the same surface. Nothing important lives in a second window.
2. A call is never hidden: a live call is always visible (call card, or the call bar) whatever destination is open.
3. Keyboard first: one focus target on launch (the dial field), type-to-dial, every action has a key, nothing is mouse-only. Focus alone never answers (UI-086, UI-090).
4. Quiet when healthy: account and routing state is one chip; loud (band) only when something needs the user.
5. Same functions, new layout: every UI-xxx behaviour is kept (section 12); there is no separate tab bar, call window or banner.
6. Adaptive, not responsive-by-media: one layout tree, three modes (compact, medium, wide) with hysteresis; same components, same keys.
7. Dringg visual language through kit and tokens only: warm neutrals, cobalt used for focus/selection/primary, 0.25rem radii, thin borders, flat cards, Geist + Geist Mono (tnum) for numbers.
8. Colour carries a call meaning only with text or icon next to it (never colour alone).
9. Blocking core calls never run on the UI goroutine (`async.Run`); views read snapshots (constraint C1; covers UI-035..044).
10. DringgPhone keeps its name and blue-handset icon; the Dringg name and logo never appear.

Layout decisions: (a) the Calls tab and the separate call window are merged into a Calls destination plus a docked call bar; (b) the bottom tab bar becomes a bottom bar (compact) or a left rail (medium/wide); (c) the dial destination field accepts name, number or SIP URI with suggestions; (d) the incoming banner becomes an incoming card plus an optional always-on-top popup; (e) Settings become an in-app destination; (f) account/master state moves from three places (header pills, Dial master row, status bar) to one status chip with a popover; (g) a keyboard-shortcut sheet and a macOS menu bar are added.

---

## 2. Window model

### 2.1 Windows

| Window | Kept? | Size (default / min) | Title bar | Notes | Rows |
|---|---|---|---|---|---|
| Main | yes | 960x640 / 320x480, geometry remembered (`StateKey`), centred first time | macOS `TitleBarHiddenInset` + native traffic lights (position to verify); Windows/Linux `TitleBarHidden` + `HideWindowButtons`, own min/max/close drawn by kit `TitleBar` (Win 46x31, Linux 32x28); 32 DIP bar; `DragWindow()` on empty area, double-click zooms | The only always-present window. Settings, calls, history, contacts are destinations inside it. PDN-6 | UI-001..034 (shell), UI-135 (320) |
| Call window | merged into Main (PDN-2) | n/a | n/a | Calls destination + `CallBar` replace it. Optional pop-out mini window (always-on-top, 340x420) is v1.1, not specified further | UI-032, UI-133, UI-272..274, UI-277 |
| Incoming-call popup | NEW | 380x148, frameless, `Panel`, `AlwaysOnTop`, `SkipTaskbar`, `ShowInactive`, top-right of the primary display, no animation | none (own header strip) | Shown only while a call rings AND the main window is hidden, minimised, in the tray or not the foreground app. Closes on answer, decline, end. PDN-3 | UI-055..057, UI-061 |
| Settings | in-app page (PDN-5) | n/a | n/a | Reached with `Mod+,`, gear in the title bar, status chip "Edit…", "Add account…". One pane remembered (`settingsPane`, UI-192) | UI-191..194 |
| Dialogs | in-window modal (kit `Dialog`) | Compact variant <=680 wide | n/a | Quit confirmation, shortcuts sheet, account delete, history clear, contact delete. Not used for transfer (inline panel, 4.6) | UI-027, UI-162, UI-177, UI-214 |
| File dialogs | OS native (`Dialog.Save`/`Dialog.Open`) | n/a | n/a | CSV import (single file, files only) and export (`contacts-export.csv`) | UI-184, UI-185 |

Platform window chrome: window background `light-dark(surface)`; `HideWindowButtons` keeps native resize edges on Windows/Linux; Linux title-bar buttons use a 32x28 hit area; macOS menu bar (section 7.5) is native.

### 2.2 Close, hide, quit

| Action | Tray shown + keep-running ON | No tray / keep-running OFF | Live call |
|---|---|---|---|
| Close button, `Mod+W` | Hide the window (`Hide()`, state kept; engine, registration and calls continue). Calls keep ringing through popup + tray | Quit (UI-029, UI-030) | Closing without a tray: confirm (PDN-1) |
| `Mod+Q`, macOS Quit, tray Quit | Quit | Quit | Confirm dialog "End {n} call(s) and quit?" (PDN-1; recommended: all paths confirm, UI-025/026) |
| OS logout / shutdown | Quit without asking (cannot ask) | same | calls ended by engine shutdown (UI-024) |
| Tray left click / Show | Show main window; with live calls, show it on Calls (UI-045) | n/a | n/a |
| macOS Dock/Finder reopen (`OnActivate`) | Restore and show main window, creating it if closed; passes the saved-appearance gate | same | n/a |
| Second launch or `sip:`/`sips:`/`tel:` link | Forward to running instance, show window, prefill dial field, never dial (UI-012, UI-013, UI-271) | same | same |
| `--start-in-tray` | Window created hidden; if there is no tray the window opens (UI-004, UI-034) | opens | n/a |

Quit order is unchanged: stop realtime, withdraw, stop engine, then exit (UI-023, UI-024). Keep-running defaults are core data (open question 4): recommendation in PDN-10.

### 2.3 Tray

Icon states (`Tray.SetIcon`, `SetToolTip`, monochrome template on macOS): idle/registered, connecting, some failed, in call, incoming (alternating or badge). Menu (`mygo.NewMenu`): Show DringgPhone, one "End call with {name}" item per live call, Settings…, Quit (UI-045..050; menu model from core `tray_view`). The tray is created only when "Show tray icon" is on and the OS offers a host; GNOME without an extension -> note in Settings (UI-196, UI-197). Tray Settings opens the in-app Settings page.

### 2.4 Foreground and attention

Explicit main-window requests call `Restore()` when minimized, then `Show()` (which focuses in MyGo); the first newly-created window is explicitly shown after handlers are installed. Saved appearance or its bounded fallback gates startup and early incoming/reopen requests. `OnActivate` handles explicit OS reopen; `OnDidBecomeActive` only refreshes notification authorization and never opens a window by itself. `--start-in-tray` still leaves the window closed until a user reopen or incoming call.

Each new ringing ID requests main-window presentation once. The ID is remembered before focus callbacks can reenter; registration/presence redraws and later blur do not steal focus again. A delayed request rechecks current ringing and shutdown before opening. The inactive popup remains a fallback while the main lacks focus. On Windows only, main-window focus closes the popup after a 500 ms grace, rechecked (`app.IncomingFocusGrace`): the owner observed (2026-11-30) the popup vanishing on press with the call unanswered, presumably because the press passes the focus through the main window; answer, decline, end and shutdown still close at once (headless-tested; native Windows behaviour unverified). The platform attention helper retains its state-dependent flash/topmost policy and releases it when ringing ends (UI-061, UI-270); the application presenter now handles hidden/minimized/absent main windows independently. No window is raised by title lookup (UI-277 replaced by MyGo window handles).

Executed headless regressions: root `TestExplicitDockReopenUsesTheAppearanceGateAndHonorsShutdown`, `TestIncomingPresentationWaitsForAppearanceAndRechecksObsoleteRequests`; app `TestMainWindowExplicitlyShowsFirstWindowAndRestoresExisting`, `TestIncomingPresentationShowsMainOncePerNewRingingCall`, `TestIncomingPresentationIsReentrantAndOnlyNewRingingIDsRaise`, `TestDeferredIncomingPresentationChecksCurrentCallAndShutdown`. OS activation restrictions, actual Dock/Finder behavior and physical incoming calls remain owner-run checks.

---

## 3. Layouts

### 3.1 Adaptive model (continuous switch)

Modes by window width W (DIP). Hysteresis 16 DIP when switching to avoid flapping while resizing.

| Mode | Width | Navigation | Panes | Dial keypad |
|---|---|---|---|---|
| Compact | W < 680 | Bottom bar (3 items: Phone, History, Contacts; labels at W >= 360, icons only below; tooltips) | One pane at a time, push navigation (240 ms slide), back button in the pane header; `CallBar` above the bottom bar | Shown under the field; hidden while suggestions are open |
| Medium | 680 <= W < 1000 | Left rail 56 (icons, tooltips, badge) | List 280..320 + detail (>= 360). Detail empty state when nothing selected | Detail pane of Dial |
| Wide | W >= 1000 | Left rail 176 (icon + label) | List 320 + detail (>= 504) | Detail pane of Dial, large keys |

Behaviour at the reference widths:

| W | Mode | What the user gets |
|---|---|---|
| 320 (min) | Compact | Bottom bar icons only; call card actions 2x3 grid; mute/hold side by side, transfer/keypad side by side, hang up on its own full-width row (UI-135); no overlapping with FR labels (UI-254, 255); status chip shows dot + short text, collapses to dot at < 340 |
| 360 | Compact | Bottom bar with labels; dial field 28 DIP mono; keys 72x56; chip "Ready" |
| 480 | Compact (roomy) | Keys 88x60, list rows two-line, call card name 24 DIP; incoming card inline buttons side by side |
| 760 | Medium | Rail 56 + list 288 + detail 416; call dock in detail; settings: pane list + form side by side |
| 1040 | Wide | Rail 176 + list 320 + detail 544; chip text complete ("Ready, rings here"); history/contacts detail visible beside list |

Compact push navigation: Dial (root), Calls (root), History (list -> entry), Contacts (list -> contact -> edit), Settings (panes -> pane -> account form). Resizing from compact to medium keeps the selection and shows it in detail; medium to compact keeps the detail on top of the stack if one was selected.

The phone item ("Phone" / "Téléphone", phone icon, `Mod+1`) stands for two screens, Dial and Calls (two internal destinations, one navigation item, chosen on both). With no call it is the dialler. While the call list holds a call (live, or ended and not yet dismissed) a press goes to Calls, and a press while on Calls goes to the dialler; the item carries the live-call count badge (green), the ringing state and the accessible name "Calls (n), in progress" / "…, incoming call". Calls with nothing to show is never displayed: asking for it shows the dialler (the request is followed if a call enters the state within 5 s and the user is still on the dialler: the callback of a placed call comes before its first event), and when the last call leaves the list while Calls is shown the window shows the dialler with the field focused. A call that ended as a failure stays listed until dismissed, and Calls with it.

Common vertical structure (all modes): title bar 32 | band area (0..1 band) | incoming card (when ringing) | content | CallBar (only when a live call exists and the user is not on Calls) | bottom bar (compact only).

### 3.2 Title bar content

`[traffic lights | brand mark 16 + "DringgPhone"]  [StatusChip]  ......drag......  [shortcut help ?] [Settings gear] [window buttons Win/Linux]`. At W < 480 the wordmark text is dropped (icon only). Chip is the first Tab stop of the chrome (7.2).

### 3.3 Compact wireframes (W = 360; title bar and bottom bar abbreviated as T and N)

```
T: [mark] (o) Ready . rings here v   [?][gear]            N: [Phone][History][Contacts]    

 IDLE / DIALER                          SUGGESTIONS OPEN
+----------------------------------+   +----------------------------------+
| T                                |   | T                                |
+----------------------------------+   +----------------------------------+
|  Call from [Office v]            |   |  Call from [Office v]            |
|  +----------------------+ [<x]   |   |  +----------------------+ [<x]   |
|  | Number, SIP or name  |        |   |  | ali                  |        |
|  +----------------------+        |   |  +----------------------+        |
|   [1] [2 ABC] [3 DEF]            |   |  > Call "ali"                 Ent|
|   [4] [5] [6]                    |   |    (AL) Alice Martin   602 (o)   |
|   [7] [8] [9]                    |   |    (AL) Alice B.   sip:ab@x.org  |
|   [*] [0 +] [#]                  |   |    (..) Recent  +33 1 23 45 ..   |
|  [        Call        ]          |   |    (AL) Alina Roy      710 (-)   |
| N                                |   | N                                |
+----------------------------------+   +----------------------------------+
```
```
 OUTGOING RINGING                       INCOMING (no other call) - full surface
+----------------------------------+   +----------------------------------+
| T                                |   | T                                |
+----------------------------------+   +----------------------------------+
|        (AV 72)                   |   |  Incoming call        ((ring))   |
|        Alice Martin              |   |        (AV 72)                   |
|        602 . Office              |   |        Alice Martin              |
|        [Calling...]  00:03       |   |        +33 1 23 45 67 89         |
|                                  |   |        to Office                 |
|  [Mute][Hold][Keypad][Transfer]  |   |                                  |
|   (off) (off)  (off)  (off)      |   |  [ Decline  ]  [  Answer   ]     |
|  [      Hang up       ]          |   |  Mod+D           Mod+Enter       |
| N                                |   | N                                |
+----------------------------------+   +----------------------------------+
```
```
 INCOMING WHILE ANOTHER CALL ACTIVE     ONE ACTIVE CALL
+----------------------------------+   +----------------------------------+
| T                                |   | T                                |
+----------------------------------+   +----------------------------------+
| (ring) Bob Durand  +33 4 ..  [D][A]|  |        (AV 72)                   |
| ^ pinned, 80 tall, accent border |   |        Alice Martin              |
+----------------------------------+   |        602 . Office . G.711      |
|  Alice Martin    Connected 02:14 |   |   [Connected] 02:14  [lock SRTP] |
|  [Mute][Hold][Keypad][Transfer]  |   |  [Mute][Hold][Keypad][Transfer]  |
|  [      Hang up       ]          |   |  [      Hang up       ]  [copy]  |
| N                                |   | N                                |
+----------------------------------+   +----------------------------------+
```
```
 TWO CALLS (one held)                   DTMF KEYPAD OPEN
+----------------------------------+   +----------------------------------+
| T                                |   | T                                |
+----------------------------------+   +----------------------------------+
| [Alice Martin] Connected 02:14   |   |  Alice Martin   Connected 02:14  |
|  (full card, actions as above)   |   |  Keys do: (Send tones)(Dial new) |
| ------------------------------   |   |   [1] [2] [3]   keys sent: 12#   |
|  Bob Durand  On hold  05:40      |   |   [4] [5] [6]                    |
|  [Switch][Hang up]       [...]   |   |   [7] [8] [9]                    |
| 2 of 4 calls   [+ New call]      |   |   [*] [0] [#]                    |
| N (Calls badge 2)                |   |  [Mute][Hold][Keypad*][Transfer] |
+----------------------------------+   +----------------------------------+
```
```
 TRANSFER BLIND (inline panel)          TRANSFER ATTENDED - consulting
+----------------------------------+   +----------------------------------+
| T                                |   | T                                |
+----------------------------------+   +----------------------------------+
| Transfer Alice Martin       [x]  |   | Consultation with Carl     02:03 |
| (Blind)(Attended)                |   | Alice Martin on hold             |
| [Search contacts...]             |   | Status: Ready                    |
|  (CD) Carl Dupont     710        |   | [ Complete transfer ]            |
| [ 710 or sip:...      ]  err?    |   | [ Return to Alice ]              |
| [Cancel]        [ Transfer ]     |   | Carl: [Mute][Hold][Hang up]      |
| N                                |   | N                                |
+----------------------------------+   +----------------------------------+
```
```
 HISTORY                                CONTACTS (list)
+----------------------------------+   +----------------------------------+
| History   [search...]  [Clear..] |   | Contacts [search]  [+][imp][exp] |
| All | Missed                     |   | 128 contacts                     |
| Today                            |   | A                                |
| (v) Alice Martin   14:02  (call) |   | (AL) Alice Martin  602   (o)[ph] |
|     Office . 02:14 . lock        |   | (AL) Alina Roy     710   (-)[ph] |
| (^) +33 1 23 45..  13:40  (call) |   | B                                |
| (x) Bob Durand  Missed 09:12 (c) |   | (BD) Bob Durand    sip:b  (x)[ph]|
| Show older calls (24 of 180)     |   | Show more                        |
| N                                |   | N                                |
+----------------------------------+   +----------------------------------+
```
```
 CONTACT DETAIL / EDIT                  ACCOUNT MISSING | FAILED | OFFLINE (band area)
+----------------------------------+   +----------------------------------+
| < Contacts      [Edit] [Delete]  |   | (!) No account   [Add account..] |  EmptyState in Dial
| (AV 72) Alice Martin   (o)Avail. |   +----------------------------------+
| 602  [Call] [Copy]               |   | (x) Office: Failed 403           |
| email  a@x.org                   |   |     [Edit..] [Try again]         |
| notes ...                        |   +----------------------------------+
| EDIT: Name* Address* Email Notes |   | (!) Offline - retrying           |
|       [Cancel]      [ Save ]     |   |     Calls are unavailable        |
+----------------------------------+   +----------------------------------+
```
```
 SETTINGS GENERAL                       SETTINGS > ACCOUNTS (list)
+----------------------------------+   +----------------------------------+
| < Settings: General | Accts | Aud|   | < General | [Accounts] | Audio   |
| Appearance (System)(Light)(Dark) |   | Office  alice@sip.x   (o)Reg.    |
| Language   [System v]            |   |  [on]  [Edit..] [Delete..]       |
| Tray: [x] Show icon [x] Keep run |   |  Calls ring here                 |
| Start at login          [ off ]  |   | Home    bob@sip.y     (x)Fail 403|
| Call links  [Make default]       |   |  [on]  [Edit..] [Delete..]       |
| Notifications: allowed           |   | [Add account..]                  |
| N (Settings has no tab: gear)    |   | Realtime: automatic . connected  |
+----------------------------------+   +----------------------------------+
```
```
 ACCOUNT FORM                           SETTINGS AUDIO
+----------------------------------+   +----------------------------------+
| Add account              [Save]  |   | Microphone [Built-in mic     v]  |
| User name*  [alice          ]    |   | Level  |||||||||...... [Test mic] |
| Server*     [sip.example.com ]   |   | Speaker    [Headset          v]  |
| Password    [*********       ]   |   | [Play test sound]  playing...    |
| Transport (UDP)(TCP)(TLS)        |   | (!) "USB Mic" was unplugged;     |
| SRTP (Off)(Optional)(Mandatory)  |   |     using "Built-in mic"         |
| [ ] Allow keys over unencrypted  |   | Changes apply immediately, also  |
| Optional v: name, auth, proxy,   |   | during a call.                   |
|   expiry (blank = default)       |   | (!) Microphone access is off     |
| [Cancel]            [ Save ]     |   |     [Open system settings]       |
+----------------------------------+   +----------------------------------+
```
```
 STATUS POPOVER (from the chip)         EMPTY / ERROR STATES
+----------------------------------+   +----------------------------------+
| Accounts                         |   | Calls: never empty (the dialler) |
|  Office  (o) Registered          |   |   see 3.1, the phone item        |
|   Calls ring on: ( ) This device |   | History: No calls yet / Not      |
|     (o) Automatic -> Office-PC   |   |   recorded (no database)         |
|     [Receive calls here]         |   | Contacts: Empty + CSV hint       |
|  Home    (x) Failed 403 [Edit..] |   | Dial error: (x) title + detail   |
| Availability (Available v)       |   |   [Dismiss]; call error likewise |
| Engine: running                  |   | Storage issue: warn band         |
+----------------------------------+   +----------------------------------+
```

### 3.4 Wide wireframes (W = 1040; rail 176, list 320, detail 544)

```
 DIAL + SUGGESTIONS                                                                    (T = title bar)
+----------------------------------------------------------------------------------------------------+
| T  [mark] DringgPhone   (o) Ready . rings here v                                    [?] [gear]      |
+--------+---------------------------------+---------------------------------------------------------+
| (ph)Pho| [ ali                       [<x]]|                    Call from [Office v]                |
| (cl)His| > Call "ali"               Enter |                    +-------------------------+         |
| (us)Con|   Alice Martin    602  (o) Avail |                    |   [1]   [2]    [3]      |         |
|        |   Alice B.  sip:ab@x.org         |                    |   [4]   [5]    [6]      |         |
|        |   Recent  +33 1 23 45 67 89      |                    |   [7]   [8]    [9]      |         |
|        | Recent                           |                    |   [*]   [0]    [#]      |         |
|        |   Bob Durand     09:12  missed   |                    |   [       Call       ]  |         |
| (gear) |   Carl Dupont    Yesterday       |                    +-------------------------+         |
+--------+---------------------------------+---------------------------------------------------------+
```
```
 CALLS: incoming while another call is active
+----------------------------------------------------------------------------------------------------+
| T  ...                                                                                              |
+--------+--------------------------------------------------------------------------------------------+
| (ph)   | (ring) Incoming: Bob Durand  +33 4 56 78 90 12  to Home          [Decline Mod+D][Answer Mod+Ent]|
| Phone 2+--------------------------+-----------------------------------------------------------------+
|        | Alice Martin  Connected  | Alice Martin                                                    |
|        |   02:14  [Switch] [Hold] | [Connected]  02:14   [lock Encrypted (SRTP)]                    |
|        | Carl Dupont   On hold    | 602 . Office . G.711                                            |
|        |   05:40  [Switch][End]   | [Mute] [Hold] [Keypad] [Transfer] [Copy address]                |
|        | 2 of 4 calls [+ New call]| [            Hang up            ]                               |
+--------+--------------------------+-----------------------------------------------------------------+
```
```
 CALLS: transfer panel (attended, consulting) in the detail pane
+--------+--------------------------+-----------------------------------------------------------------+
| Phone  | Alice Martin  On hold    | Consultation with Carl Dupont (710)                    02:03    |
|        | Carl Dupont   Connected  | Status: Ready                                                   |
|        |   (consult source row    | [ Complete transfer ]   [ Return to Alice ]                     |
|        |    Switch/Hold disabled) | Carl Dupont: [Mute] [Hold] [Keypad] [Hang up]                   |
+--------+--------------------------+-----------------------------------------------------------------+
```
```
 HISTORY
+--------+---------------------------------+---------------------------------------------------------+
| History| [search name or number...] [Clear]| Bob Durand                           (x) Missed           |
|        | (All)(Missed)                   | +33 4 56 78 90 12   Home account                          |
|        | Today                           | Today 09:12   no duration                                |
|        | > (x) Bob Durand   09:12        | [ Call back ]  [ Copy number ]  [ Delete ]                |
|        |   (v) Alice Martin 14:02  02:14 |                                                           |
|        | Show older calls (24 of 180)    | (empty: "Select a call")                                  |
+--------+---------------------------------+---------------------------------------------------------+
```
```
 CONTACTS: detail, edit, import/export
+--------+---------------------------------+---------------------------------------------------------+
| Contacts| [search]  [+ Add][Import][Export]| (AV 72) Alice Martin   (o) Available                     |
|        | 128 contacts                    | 602 . sip:alice@x.org   [Call] [Copy] [Edit] [Delete]     |
|        | A                               | Email a@x.org  Notes ...                                  |
|        |   Alice Martin  602   (o)       | --- edit mode replaces the detail: Name* Address* Email   |
|        |   Alina Roy     710   (-)       |     Notes, [Cancel] [Save]; import result as a notice ---  |
+--------+---------------------------------+---------------------------------------------------------+
```
```
 SETTINGS > ACCOUNTS (list + form side by side)         SETTINGS > AUDIO
+--------+------------+-----------------------------+   +--------+------------+------------------------------+
| Settings| General   | Add account       [Save]    |   | Settings| General   | Microphone [Built-in mic  v]  |
|        | [Accounts] | User name*  Server*  Pass   |   |        | Accounts   | Level ||||||...  [Test mic]    |
|        | Audio      | Transport / SRTP / optional |   |        | [Audio]    | Speaker    [Headset       v]  |
|        |            | account list above if >1    |   |        |            | [Play test sound]             |
+--------+------------+-----------------------------+   +--------+------------+------------------------------+
```

---

## 4. Per-screen control tables

Kit = Dringg `internal/kit` component; NEW = new kit component (section 8). All icon-only controls carry an accessible name and a `Tooltip` with the shortcut. Heights: default 32 (pointer), 40 (compact), call/answer 56 (UI-071).

### 4.1 Dial destination

| Control | Kit | Label EN / FR | Action | Enabled / shown | Shortcut | Accessible name | Rows |
|---|---|---|---|---|---|---|---|
| Dial field | NEW `DialField` (Input + suggestions) | placeholder "Number, SIP address or name" / "Numéro, adresse SIP ou nom" | Typing: number-like text goes through core `text_changed` (paste sanitising, UI-141 rules); other text is a contact/recent query. Enter places the call (highlighted suggestion, else typed text) | always; autofocus on launch and on `Mod+L` | `Mod+L`, Enter | "Number, SIP address or name" | UI-066, 067, 085, 243 |
| Clear/backspace | Button icon (ghost) | "Delete last character" / "Effacer le dernier caractère" | backspace on model; `Mod+Backspace` in field clears word (text input default) | field not empty | Backspace in field | same | UI-068 |
| Suggestion list | `DialField` popup (listbox) | group headings "Contacts", "Recent" / "Contacts", "Récents" | Click or Enter calls; Tab fills the field with the address without calling | text length >= 1; max 6 rows | Up/Down, Enter, Tab, Esc | row: "{name}, {address}, {presence}" | NEW, UI-169 (presence) |
| First row "Call {typed}" | listbox option | "Call {text}" / "Appeler {text}" | places call on typed text | when Call enabled | Enter | "Call {text}" | UI-067 |
| From account | NEW `Segmented` (<= 3) or Select (> 3) | "Call from" / "Appeler depuis" (`CallFromAccount`) | `select_profile` | > 1 dialable account; one -> caption "Calling from {account}" (`CallingFrom`) | none | "Call from account" | UI-065 |
| Keypad key x12 | NEW `DialKey` in `Keypad` | digit + letters ("2, A B C" from core `KEYS`) | `press(key)` (core decides tones vs append); 180 ms pressed flash, also on typed digit | always | digits `*` `#` typed | label from core | UI-069, 070, 078 |
| Key tones (NEW 2026-12-04, no row) | sound, no control | none | each key that adds one character 0-9, `*` or `#` to the draft plays that key's bundled tone once on the system default output (`Services.KeyTone` -> `Core.PlayKeyTone`, `internal/platform/keytone`): a pad key, a key typed anywhere on Dial, a key typed into the field. Silent: `+`, letters, a paste, a filled suggestion, a call link, the backspace; every key while a call is live or rings (keys sent to a call as tones included: the sound could reach the microphone); two keys that arrive in the same frame | preference `keyTones` on (default; Settings > Audio, 4.11) and the app has a player (none with null audio, `--autopilot`, `--no-os-integration`) | n/a | n/a | NEW |
| Keypad mode | `Segmented` | "Keys do:" / "Les touches" (`PadKeysDo`): "Send tones" / "Envoyer des tonalités", "Dial a new call" / "Composer un nouvel appel" | sets pad mode (default Tones when a call holds the speaker) | only when a call holds the speaker | none | "Keys do" | UI-076 |
| Tones status | Text (muted) | "Keys are sent as tones" / list "Sent: 12#" | none | Tones mode | none | status | UI-077 |
| Call button | Button default variant `call` (success solid, `SizeLg` 56) + Phone icon | "Call" / "Appeler" | place call; field cleared on success; goes to Calls destination (UI-073, 074) | only when core `disabled_reason` is None; double press ignored while `placing` | Enter | "Call" | UI-071, 073, 074 |
| Disabled reason | Text (muted, status) | core reason ("No account is registered.", "Enter a number or address.") | none | when Call disabled | none | status text | UI-072 |
| Dial error | `Notice` (error, dismiss) | title + detail (<= 300 chars) | "Dismiss" / "Fermer" | `snap.error` | none | alert | UI-075 |
| Empty (no account) | NEW `EmptyState` + Button | "No account" "Add a SIP account to start calling." / "Aucun compte" "Ajoutez un compte SIP pour appeler." ; "Add account…" / "Ajouter un compte…" | opens Settings > Accounts form | no profiles and engine Running/Starting; otherwise normal UI (UI-064) | none | "Add account" | UI-063, 064 |
| Call-link prefill | (field) | none | link text fills field, never dials | on launch/forward | none | none | UI-012, UI-271 |

Type-to-dial: on Dial, with no text control focused, a printable key focuses the field and inserts it (digits, `*`, `#` as UI-079; letters NEW for name search). Keys with Ctrl/Alt/Cmd are never inserted (UI-246).

### 4.2 Incoming call card and popup

| Control | Kit | Label EN / FR | Action | Enabled / shown | Shortcut | Accessible name | Rows |
|---|---|---|---|---|---|---|---|
| Incoming card | NEW `IncomingCallCard` (variants `surface`, `banner`, `popup`) role Alert | "Incoming call" / "Appel entrant" (`IncomingCall`) | none; announced when it appears | an incoming call exists; the first ringing call; later ones in Calls list | none | announcement from core | UI-086, 087 |
| Caller | `Avatar` + Text | name (sanitised <= 120), number in Geist Mono, "to {account}" / "sur {account}" | none | with card | none | name | UI-087, 234 |
| Answer | Button success solid + Phone icon | "Answer" / "Répondre" (`Answer`) | `answer(call)` | enabled; Enter/Space activate only >= 600 ms after the card gained focus (anti-misfire) | `Mod+Enter` | "Answer call from {name}" | UI-088, 090 |
| Decline | Button destructive outline | "Decline" / "Refuser" (`Decline`) | `hang_up(call)` (reject) | enabled | `Mod+D` | "Decline call from {name}" | UI-089 |
| Ring indicator | icon + pulse (static under reduced motion) | none | none | while ringing | none | decorative | UI-062 |
| Second ringing call | `CallRow` with Answer/Decline | as above | as above | in Calls list; moves into the card when the first ends | `Mod+]`/`Mod+[` cycles which call the card shows | as above | UI-091 |
| Popup window | `IncomingCallCard` variant `popup` | same + app name | same; click on body raises main window | main window hidden/minimised/unfocused | `Mod+Enter` / `Mod+D` when focused; optional global keys (7.1) | as above | UI-055..057, 061 |

Initial focus: when a call rings and keyboard focus is on a non-text control, focus moves to the card container (UI-086) and Tab reaches Answer (UI-090). If a text field has focus, focus stays (so stray typing is never answered by Enter); `Mod+Enter` still answers.

### 4.3 Call card (Calls destination, detail pane or compact surface)

| Control | Kit | Label EN / FR | Action | Enabled / shown | Shortcut | Accessible name | Rows |
|---|---|---|---|---|---|---|---|
| Card | NEW `CallCard` (Group) | none | none | focused call (`expanded_call_id`); others are rows | none | "{name}, {state}" (`CallWithState`) | UI-093 |
| Avatar slot | 72 DIP avatar (`CallCardAvatar`) in a slot with 8 DIP above and 12 DIP below (`CallCardAvatarAbove`, `CallCardAvatarBelow`), always | none | none | every state and setting of the card, so that its height (20 DIP more than without the slot) never changes; the voice visualizer (section 10) paints in it | none | hidden | NEW (2026-12-01), no row |
| State pill | `Badge` (new variants call-live, call-held, call-ringing, call-ended, danger) | "Calling…", "Connecting…", "Connected", "On hold", "Call ended", "Failed: {code} {reason}" / "Appel en cours…", "Connexion…", "Connecté", "En attente", "Appel terminé", "Échec : {code} {reason}" | none | always | none | status | UI-094 |
| Name | Text (CallerName) | remote name, ellipsis | none | always | none | name | UI-097 |
| Number | Text mono | remote URI | none | when different from name | none | number | UI-087 |
| Account / codec | Text caption | "To {account}" / "Vers {compte}"; codec (<= 40) | none | when known | none | text | UI-098, 099 |
| Security | `Badge` (success/warning) + Lock icon | "Encrypted (SRTP)" / "Chiffré (SRTP)"; "Not encrypted" / "Non chiffré" | none | not while dialling/ringing/connecting | none | status | UI-095, 100 |
| Duration | Text mono tnum, 20 DIP | "00:00" ("Duration {t}") | none | when core `shows_duration`; frozen when ended | none | status "Duration 02:14" | UI-096 |
| Mute | Button outline, `Pressed` | "Mute"/"Unmute", "Couper le micro"/"Réactiver le micro" | `toggle_mute(id)` | live call | `Mod+Shift+M` | "Mute, on/off" | UI-102 |
| Hold | Button outline, `Pressed` | "Hold"/"Resume", "Mettre en attente"/"Reprendre" | `toggle_hold(id)` (not for the consultation source) | live call | `Mod+Shift+H` | "Hold"/"Resume" | UI-103 |
| Keypad | Button outline, `Pressed` | "Keypad" / "Clavier" | opens the in-call keypad | disabled unless this call holds the speaker; closes itself when no longer the DTMF target | `Mod+Shift+K` | "Keypad for {name}" | UI-108, 109, 110 |
| Transfer | Button outline | "Transfer…" / "Transférer…" | opens transfer panel | only when core `transfer_enabled`; disabled while a consultation exists | `Mod+Shift+T` | "Transfer call with {name}" | UI-095, 111, 118 |
| Hang up | Button destructive solid (`danger-solid`), PhoneOff, full width | "Hang up" / "Raccrocher" | `hang_up(id)` | live call | `Mod+D` | "Hang up call with {name}" | UI-105 |
| Dismiss | Button outline + CircleCheck | "Dismiss" / "Fermer" | `dismiss_call(id)` for an ended card | ended card; normal endings collapse after core `auto_dismiss_after_secs`; failures and missed stay | Enter | "Dismiss" | UI-106, 107 |
| Copy address | Button icon ghost | "Copy number" / "Copier le numéro" | clipboard (remote URI) | always | none | "Copy number of {name}" | UI-134 |
| Audio quick access | Button icon -> popover with two `Select` + meter | "Audio devices" / "Périphériques audio" (`CallAudioDevices`) | same as Settings > Audio, inline | live call | none | "Audio devices" | UI-273 |
| Audio notice | `Notice` (info/warn) | core texts ("Connecting audio…", failure detail) | none | only while a live call exists | none | status | UI-113 |
| Speaker hint | Text + VolumeX | "No call has the speaker" | none | nothing holds the speaker | none | status | UI-114 |
| Max-calls note | Text muted | "Up to {max} calls at once." | none | live calls >= `MAX_CALLS`; New call refused with inline error | none | status | UI-121 |
| Transfer status line | `Notice`-line (info/ok/error) | "Transferring…", "Transferred", "Transfer failed ({status})", "Transfer outcome unknown" | Failed/unknown: "Dismiss" | per core `TransferPresentation`; failure keeps call Connected and Transfer re-enabled | none | status (alert on failure, status for unknown) | UI-122..126 |

### 4.4 Calls list (several calls readable at a glance)

Calls destination: list pane (wide/medium) or the stack under the card (compact). Order: the focused call (card), then other calls as `CallRow`, ended last. Compact shows at most 2 rows then "{n} more" (scroll). A sticky header "Calls (n)" / "Appels (n)" (`calls_tab_title`) carries the New call button.

| Control | Kit | Label | Action | Enabled | Shortcut | A11y name | Rows |
|---|---|---|---|---|---|---|---|
| Row | NEW `CallRow` | state dot + name + duration (mono) + pill | click selects (card shows it) | always | `Mod+]` / `Mod+[` next/previous call | "{name}, {state}" | UI-115 |
| Switch | Button outline sm | "Switch" / "Basculer" | `switch_to(id)` | not the consultation source | `Enter` on row | "Switch to {name}" | UI-116 |
| Hold | Button icon | "Hold" | `hold(id)` | not the consultation source | none | "Hold {name}" | UI-117 |
| Hang up | Button destructive icon | "Hang up" | `hang_up(id)` | live | none | "Hang up {name}" | UI-119 |
| Answer / Decline | Buttons (success / destructive outline) | as 4.2 | answer / reject | ringing row | none | as 4.2 | UI-091, 119 |
| Transfer | row overflow `Menu` item | "Transfer…" | opens panel for that call | `transfer_enabled` and no consultation | none | "Transfer call with {name}" | UI-118 |
| New call | Button outline | "New call" / "Nouvel appel" (`DialNewCall`) | shows the dialler (Dial destination, same phone item, still chosen), focus field; the CallBar or the phone item goes back to the calls | always | `Mod+L` | "New call" | UI-274 |
| Empty | `EmptyState` (fallback only, not reachable: with no call in the list the window shows the dialler, 3.1) | "No calls" "Calls appear here." / "Aucun appel" | none | never shown to the user | none | status | UI-120 |
| CallBar | NEW `CallBar` | name + duration + Mute + Hang up | click goes to Calls | live call and destination is not Calls | none | "Current call with {name}" | NEW |

The row's state dot + pill colours: live = call-live, held = call-held, ringing = call-ringing, failed = danger, ended = muted. State text always present (rule 8).

### 4.5 Consultation panel (attended transfer in progress)

| Control | Kit | Label | Action | Enabled | Shortcut | A11y | Rows |
|---|---|---|---|---|---|---|---|
| Panel | `Card` (flat) Group | "Supervised transfer" / "Transfert supervisé" | none | while a consultation exists; stays reachable when focus moves to the second call | none | "Supervised transfer" | UI-127, 130 |
| Status | Text | "Calling…", "Ready", "Transferring…", "Failed: …" | none | always | none | status | UI-127 |
| Complete transfer | Button default (accent) | "Complete transfer" / "Terminer le transfert" (`CompleteTransfer`) | `supervision_job(complete)` | phase Ready and not busy | none | same | UI-128 |
| Return to caller | Button secondary | "Return to {name}" / "Revenir à {nom}" (`ReturnToCaller`) | hangs up consultation call, resumes the original | not while Completing or busy | none | same | UI-129 |

Consultation survives panel/route changes (it lives in the app model): UI-131, UI-132.

### 4.6 Transfer panel (non-modal, in the call surface)

| Control | Kit | Label EN / FR | Action | Enabled | Shortcut | A11y | Rows |
|---|---|---|---|---|---|---|---|
| Mode | `Segmented` | "Blind" / "À l'aveugle" (`BlindTransfer`); "Attended" / "Supervisé" (`SupervisedTransfer`) | sets mode, default blind | not while submitting | Left/Right | "Transfer mode" | UI-137 |
| Contact search | `SearchField` | "Search contacts" / "Rechercher un contact" | filters; max 8 results as list | always | Up/Down in results | same | UI-138, 139 |
| Number choice | `Segmented`/list | "{number} . {label}" | picks which number of a multi-number contact | contact with several numbers | arrows | "Transfer number" | UI-140 |
| Destination | `DialField` (no popup) | "Transfer to" / "Transférer vers" | dial input rules; Enter submits | always | Enter | "Transfer destination" | UI-141, 142 |
| Confirm | Button default | "Transfer" / "Transférer"; attended: "Call to consult" / "Appeler pour consulter" | blind: `transfer:<call>:<dest>`; attended: hold original and dial second call. Accepted closes panel and shows status line | disabled with reason text: "Transferring…", "Finish the consultation first", model error, or "The call is no longer active." | Enter | same | UI-143..147, 150, 151 |
| Cancel | Button ghost | "Cancel" / "Annuler" | closes, focus restored; Escape too; leaving the destination closes it | always | Esc | "Cancel transfer" | UI-148, 149 |

### 4.6a Move to device (call handoff to another installation of the same account)

Name: "Move to device" / "Déplacer vers un appareil"; never "Transfer" (that is the SIP transfer). Strings: `i18n.HandoffMsg`
(`internal/core/i18n/handoff.go`, its own EN/FR table: `Msg` mirrors the Rust catalogue); presentation: `internal/ui/vm/handoff.go`.

| Element | Where | States |
|---|---|---|
| Card action "Move…" (access name "Move the call with {name} to another device") | full card after Transfer; compact surface (short label "Move") | hidden when the account has no valid parking settings, no hosted link, the gateway has no handoff (no `handoff_revision` in its sync), or the call is not active; disabled with the reason (real time not connected, transfer in progress, all lines in use, already moving). It never depends on the other devices |
| Panel "Move the call with {name}" | in place of the card, the transfer panel's frame and rules (4.6: one panel at a time, non-modal, Escape/Cancel close, focus back to the action) | asks for the devices of the call's account when it opens and every 5 s while open: "Looking for your other devices…" (spinner) until they arrive, then one checkbox per device, online first, offline disabled "(offline)", or "No other device of this account is online."; the only online device preselected; "Ring" disabled until one is chosen; devices older than 15 s are refused at Ring ("Checking your devices again…", fetched again); a refusal stays in the panel |
| Status notice (`kit.Alert`) | above the content of every destination (the parked call's card disappears) | Moving call…, Ringing {devices}… + Cancel while cancellable, Answering on {device}…, Call moved to {device}; back on this device (nobody answered / declined / cancelled / other device failed / unreachable); failures; the neutral "taken on another device or ended"; disappears with the model's 5 s linger |
| Takeover card | the incoming banner's place (under a SIP banner when both), `kit.IncomingCallCard` banner form, shared latch | "Take over call from {device}", caller name and number, Take over / Decline; "Taking over the call…" while claiming or connecting; a short outcome when lost (taken on another device, cancelled, no longer available, could not be taken over) |
| Original party | every call surface | retrieve and takeover calls dial the park slot: the window substitutes the original party for the call's whole life (`vm.PartyMemo`); history rows come from the core and still show the slot |

An offered handoff rings like a call, through the call's own paths: ringtone (the app's ringtone controller), window attention,
the main window brought forward once (`MainUI.OpenIncoming`), the inactive incoming panel (`IncomingUI`, `shell.PopupView`: the
takeover card in its popup form, same latch, Cmd/Ctrl+Enter and Cmd/Ctrl+D), the system notification ("handoff.<id>", title the
caller, body "Take over call from {device}", the gated notifier: not over a focused window, silent with the app's ringtone),
and the overlays, the Dial account popup and the Settings questions close. When the offer's answer is lost, the status stays "Ringing…" while the call
waits parked: it comes back only once the gateway confirms nobody can take it, or at the latest 37 s after the offer's request started; a listing that shows another device completed it reads
"Call moved to {device}". All of it goes in the same publication as the
handoff leaves Incoming. A ringing SIP call keeps the panel (as the first of two ringing calls does); the in-window takeover
banner then sits under the call's banner. Not reached: the tray (its view is built from the call state in `platform/tray`), and
a click on the handoff notification (the notifier maps only "incoming."/"missed." identifiers): both need platform code. No keyboard shortcut (none free and consistent in 7.1). Settings > Accounts form: group "Move calls between devices",
parking code (example `8{slot}`) and parking slots (example `701-720`), validated by `domain.ParkSettings.Check`, saved with the account.

### 4.7 History

| Control | Kit | Label EN / FR | Action | Enabled | Shortcut | A11y | Rows |
|---|---|---|---|---|---|---|---|
| Search | `SearchField` | "Search history" / "Rechercher dans l'historique" | NEW filter by name/number | loaded | `Mod+F` | same | NEW |
| Filter | `Segmented` | "All" / "Tous", "Missed" / "Manqués" | NEW filter | loaded | none | "Filter calls" | NEW (missed UI-154) |
| Row | `ListRow` (+ direction icon coloured by kind: outgoing accent, answered incoming success, missed danger, not answered warning (`kit.DirectionColor`); time, meta " . " joined, lock). The recent calls of Dial show a short localized time (`uistr.ShortTime`: "21:44", "Yesterday" / "Hier", "Sep 12" / "12 sept.", with the year when it differs); the full time stays in the accessible name. History day headings and the detail's time are written in the language too (`uistr.LongDate`: "March 5, 2025" / "5 mars 2025", "… at 14:02" / "… à 14:02"); the core's accessible label keeps its ISO date | title, time ("14:02", "Yesterday"), meta | selects; double-click or Enter calls back; Up/Down/Home/End move; page loads at 120 px from end or within 5 rows of the end | each row one tab stop | Enter, arrows, Home/End | label from core incl. "encrypted" | UI-153, 154, 157..159 |
| Call back | Button default (success in row on hover; detail pane primary) | "Call back" / "Rappeler" (`CallBack`) | calls with the entry account (default if absent); success -> Calls; failure inline | only if the row can call back | Enter | "Call back {name}" | UI-155, 156 |
| Copy number | Button icon | "Copy number" / "Copier le numéro" | clipboard + toast "Number copied" / "Numéro copié" | when a number exists | `Mod+C` on row | "Copy number of {name}" | UI-155, 160 |
| Delete | Button icon destructive | "Delete" / "Supprimer" | delete entry; focus moves to the row now at the index | always | `Delete` | "Delete {name}" | UI-155, 161, 276 |
| Clear history | Button outline + confirmation `Dialog` | "Clear history…" / "Effacer l'historique…" -> "Clear all" | confirm clears; Cancel/Esc keep | disabled when empty | none | same | UI-162 |
| Show older | Button ghost | "Show older calls ({shown} of {total})" | loads page | more pages | End on last row | with counts | UI-153 |
| States | `EmptyState` | "Calls not recorded" (no DB, reason), "Loading…", "No calls yet" + detail | none | per state | none | status | UI-163..166 |
| Row action reveal | hover/focus shows icons; compact: row tap opens entry with the three buttons | n/a | n/a | n/a | n/a | n/a | UI-155 |

### 4.8 Contacts

| Control | Kit | Label EN / FR | Action | Enabled | Shortcut | A11y | Rows |
|---|---|---|---|---|---|---|---|
| Search | `SearchField` | "Search contacts" / "Rechercher un contact" (`ContactsSearch`) | re-filter on the queue, visible count resets to 50, presence refresh; stale results dropped | loaded | `Mod+F` | same | UI-168 |
| Row | `ListRow` + `Avatar` + presence dot | name, address, status text | Enter calls; arrows move; selects detail | list loaded | Enter, arrows | "{name}, {address}, {status}" | UI-169..171 |
| Dial | Button icon (Phone) | "Call" / "Appeler" (`ContactDial`) | call on selected/default registered account; no draft change, no tones; one call per double click | not busy/placing; no account -> inline explanation stays on Contacts | Enter | "Call {name}" | UI-179..182, 85 |
| Copy | Button icon | "Copy number" | clipboard + "Number copied" | always | `Mod+C` | "Copy number of {name}" | UI-178 |
| Edit / Delete | Button icon / destructive | "Edit" / "Modifier"; "Delete" / "Supprimer" | edit form; confirmation `Dialog` (nothing deleted before confirm) | not busy | `Delete` (delete) | "Edit {name}", "Delete {name}" | UI-176, 177 |
| Add | Button default + Plus | "Add contact" / "Ajouter un contact" (`ContactAdd`) | empty form | not busy/loading/picking/placing | `Mod+N` (on Contacts) | "Add contact" | UI-172 |
| Form | `Input` x3 + `TextArea` | Name*, Address*, Email, Notes ("* required" / `ContactRequiredHint`) | Save validates (errors in `Notice`, form stays open); success closes + "Contact saved" | Save disabled and "Saving…" while busy | Enter in Input saves, Esc cancels | field labels | UI-173..176 |
| Import | Button ghost | "Import…" / "Importer…" | OS open dialog (one file), bounded atomic CSV; notice "{n} imported, {m} skipped"; malformed -> error, book unchanged | not busy/loaded | none | "Import contacts" | UI-184 |
| Export | Button ghost | "Export…" / "Exporter…" | OS save dialog `contacts-export.csv` | not busy/loaded | none | "Export contacts" | UI-185 |
| Show more / count | Button ghost + caption | "Show more", "{n} contacts" | +50 rows | more rows | End | counts | UI-186, 187 |
| Presence limit | Caption | `ContactsPresenceLimit` | none | list exceeds limit | none | status | UI-170 |
| Retry | Button | "Try again" | reload | load failed (never an empty book on failure) | none | same | UI-167, 189 |
| Presence | dot + text: Available (success), Busy and On a call (danger), Ringing (danger, ring with a dot: `kit.StatusRinging`), Away (warning), Offline/Unknown (muted) | statuses | subscriptions only while Contacts is shown, <= `MAX_CONTACT...` | n/a | none | text | UI-169, 170 |

### 4.8a Pick up (directed call pickup from the contact list)

Strings: `i18n.PickupMsg` (`internal/core/i18n/pickup.go`, its own EN/FR table, like `HandoffMsg`): statuses "Ringing" / "Sonne" and "On a call" /
"En communication" (core states 5 and 6; any other unknown value shows no status), action "Pick up" / "Intercepter" (access name "Pick up the call
ringing for {name}"), call label "Picked up from {name}" / "Intercepté depuis {name}". Decisions: `internal/ui/vm/pickup.go` (`PickupActionOf`).

| Element | Where | States |
|---|---|---|
| Action "Pick up" (`kit.Button` success, small, phone-incoming icon) | under the name of the ringing contact's row, always visible, in the list pane | absent (never disabled) unless ALL hold: the contact's presence is Ringing; the presence subscription's account (the one `intents.PresenceAccount` watches through) has a pickup code and is registered now; the contact's address has an extension (user part made only of `0-9 * # +`: `602`, `sip:1001@host`, `tel:+331234`); a line is free (fewer than `engine.MaxCalls` live calls). Disabled only while a call is being placed |
| Placed call | Calls | an ordinary outgoing call on that account to `<code><extension>`, or to `<code>` alone when the account's switch below is on (`domain.PickupDialString`), through `PlaceDialCall`'s guard (once per press); afterwards Calls is shown, as after Call. The window shows `"Picked up from {name}" <tel:{extension}>` for it through `vm.PartyMemo` (announced before the call is placed, bound to its id when known, kept whatever identity the core reports): no screen of the window shows the dialled string. A call that fails or ends unanswered gets the usual call-failure presentation |
| Field "Call pickup code" | Settings > Accounts form, after "Move calls between devices" | 1 to 8 characters of `0-9 * #` (example `**`), empty by default, saved with the account as a preference (`pickup.code.<account uuid>`), help line "Provided by your telephony provider. The pick-up action is hidden until it is set."; an invalid value shows its message and keeps Save disabled |
| Switch "Dial the code alone, without the extension" / "Composer le code seul, sans le numéro du poste" (NEW 2026-12-04) | under the code field | off by default (the code is followed by the extension: a directed pickup such as `**1001`). On: the code is all that is dialled, for a group pickup code such as Asterisk's `*8`, which answers whichever call rings in the caller's pickup group, so the action on a contact may take another contact's call; the help line says so. Saved with the account as the preference `pickup.alone.<account uuid>` (absent: off; removed with the account), published as `Snapshot.PickupAlone` |

History rows and OS notifications come from the core's own records and still show the dialled string, as for the handoff's calls.

### 4.9 Settings shell and General

Shell: `Tabs` (pane list on wide/medium left, top pill tabs on compact) General / Accounts / Audio / Logs (Settings, User, Volume2, Activity icons; Logs is this app's own pane, 4.12); last pane remembered (UI-192). `Mod+,` from inside Settings does nothing (UI-193).

| Control | Kit | Label EN / FR | Action | Enabled | A11y | Rows |
|---|---|---|---|---|---|---|
| Appearance | `Segmented` | "System" / "Système", "Light" / "Clair", "Dark" / "Sombre" | `theme.Manager.Set`, immediate in the window | always | "Appearance" | UI-195, 228 |
| Voice visualizer (after Appearance) | `Segmented` + help line | "Voice visualizer" / "Visualiseur de voix": "Living blob" (default) / "Blob vivant", "Voice ripples" / "Ondes de voix", "Soft halo" / "Halo doux", "Off" / "Désactivé" | `Core.SetVoiceVisualizer`: published at once (`Snapshot.VoiceViz`, a live call follows it), saved as `voiceVisualizer` (`blob`, `ripples`, `halo`, `off`; anything else reads as `blob`) | always | "Voice visualizer" | NEW (2026-12-01), no row |
| Language | `Select` | "Language" / "Langue": "System", "Français", "English" | `i18n.Controller.Set`, immediate (NEW; the language is chosen at launch only otherwise) | always | "Language" | NEW, UI-232 |
| Show tray icon | `Toggle` | "Show tray icon" / "Afficher l'icône de la barre" | create/drop tray | tray offered | "Show tray icon" | UI-196, 051 |
| Keep running in tray | `Toggle` | "Keep running when the window is closed" / "Continuer en arrière-plan à la fermeture" | preference | only while tray shown; note "Without a tray icon, closing quits" (`NoTrayIconQuits`) | same | UI-052, 196, 197 |
| Tray unavailable | `Notice` info | reason / GNOME note | none | NoHost/Failed (both toggles disabled) | status | UI-197 |
| Start at login | `Toggle` + status caption + error | "Start when I sign in" / "Démarrer à l'ouverture de session" | `set_autostart` | OS supports it (all three OS in Go port, PDN-7) | same | UI-198 |
| Call links | Text + Button; Windows: confirm text + "Open default apps" | "Make DringgPhone the handler for call links" / "Définir DringgPhone pour les liens d'appel"; note "Links only fill the number" | `register_handler` | not already registered | same | UI-199 |
| Notifications | Text status | platform status line | none | status available | status | UI-053, 200, 201 |
| Global answer/decline keys | `Toggle` + key capture | "Global shortcuts while ringing" / "Raccourcis globaux pendant la sonnerie" | registers only while a call rings (7.1) | default off; Wayland may prompt | same | NEW |
| Updates (after Appearance; absent without an update flow) | Card: help line, `Toggle`, status line, notes, one `Button` | "Updates" / "Mises à jour"; "Installed version: {v}" / "Version installée : {v}"; "Install updates automatically" / "Installer automatiquement les mises à jour" | toggle keeps the automatic-update choice (on: the feed is asked at every start and daily, and what it has is installed without a click; off: only the buttons check and install) | a build that cannot update itself shows only the version and "This copy of the app does not update itself." | toggle named by its label; phase sentence is a status, a failure an alert | NEW (2026-11-30), no row |
| Updates action | `Button`, one per phase | idle / up to date / failed check: "Check for updates" (outline, busy while checking); available: "Version {v} is available." + "What's new" (at most 8 plain lines) + "Download and install"; downloading: "Downloading version {v}… {n} %" (button busy, disabled); installed: "Version {v} is installed. Restart the app to use it." + "Restart now"; failed install: "Try again" (outline) | check / install / restart through the app's shutdown | Restart disabled while a call is live, with the reason under it; a failed background check shows nothing | button named by its label | NEW (2026-11-30), no row |

Opening General refreshes autostart, handler and notification statuses (UI-201).

### 4.10 Settings > Accounts

| Control | Kit | Label EN / FR | Action | Enabled | A11y | Rows |
|---|---|---|---|---|---|---|
| List | `ListRow` x n in `Card` | title ("{name}" or user@domain), state pill, master caption "Calls ring here" | none | no accounts -> EmptyState | "{title}, {status}" | UI-212 |
| Enable | `Toggle` | "Enabled" / "Activé" | `set_account_enabled`; failure in error line | always | "Enable {title}" | UI-213 |
| Edit | Button outline | "Edit…" / "Modifier…" | opens form (wide: right pane; compact: push) | always | "Edit {title}" | UI-215 |
| Delete | Button destructive outline -> inline confirmation row | "Delete…" / "Supprimer…"; "Delete {title}?" + detail; "Delete" / "Cancel" | deletes account and credential after confirm; Esc cancels | always | "Delete {title}" | UI-214 |
| Add | Button default | "Add account…" / "Ajouter un compte…" | opens empty form | always | same | UI-215 |
| Footer notes | Text | "Realtime: automatic", "connected/disconnected"; "No database: accounts for this session only" | none | as applicable | status | UI-216 |
| Form title | Card header | "Add account" / "Edit account" (role Form) | none | n/a | form name | UI-224 |
| User name* / Server* | `Input` | "User name", "Server (domain)" ("sip.example.com[:port]") | inline problem under field only after a failed Save | n/a | labels | UI-217, 218 |
| Password | `Input` Password | placeholder "Password (optional)" or "Leave blank to keep the saved password" | empty on edit keeps saved; never prefilled; never logged | n/a | "Password" | UI-217, 222 |
| Transport | `Segmented` UDP/TCP/TLS | labels from core | TLS disabled with "TLS is unavailable: {why}" | per platform | "Transport" | UI-219 |
| SRTP | `Segmented` Off/Optional/Mandatory | labels from core | non-TLS + SRTP shows `Checkbox` "Allow SRTP keys over unencrypted signalling" + warning; required before Save | n/a | "SRTP" | UI-220 |
| Optional section | `Disclosure` | "Optional" (display name, auth user, outbound proxy, registration expiry "Default") | none | n/a | labels | UI-217, 224 |
| Signalling security | Text + `IconLock` (success color, TLS) / `IconTriangleAlert` (warning color, UDP and TCP) | "Signalling: TLS" / "Signalling: unencrypted" | none | n/a | status (`RoleStatus`) | CORE-165 |
| Save / Cancel | Button default / ghost | "Save" ("Saving…") / "Cancel" | `can_save` then `save_account`; Esc cancels | Save disabled while saving | same | UI-221, 223 |
| Errors | `Notice` | accounts-error | none | on failure | alert | UI-213 |

### 4.11 Settings > Audio

| Control | Kit | Label EN / FR | Action | Enabled | A11y | Rows |
|---|---|---|---|---|---|---|
| Microphone | `Select` (options may be disabled when not connected; wraps long names; max height 260; width = trigger) | "Microphone" / "Microphone" | `select_input`; persisted; applied immediately, also mid-call | list loaded; before: "Audio devices appear once the engine is running" | "Microphone" | UI-203..208 |
| Speaker | `Select` | "Speaker" / "Haut-parleur" | `select_output` | same | "Speaker" | UI-204, 205 |
| Keyboard | Select behaviour | Space opens; Up/Down wrap and skip unavailable; Enter selects; Esc closes | n/a | n/a | n/a | UI-207, 250 |
| Mic level | NEW `LevelMeter` + Button "Test microphone" | "Level" / "Niveau"; "Test microphone" / "Tester le micro" | starts input monitoring (needs engine level stream, PDN-8) only while pane open and toggled; auto-stops on leave or 30 s; during a call shows the live level | always; no engine API -> hidden with note | role meter, "Microphone level, {n} percent" | NEW |
| Output test | Button + progress text | "Play test sound" / "Jouer un son de test" | plays 1.5 s tone through the selected output via the engine | disabled during a live call ("Not during a call") | same | NEW |
| Ringtone note | Text | "The ringtone uses the system default output." / "La sonnerie utilise la sortie système par défaut." | none | always (PDN-9) | status | UI-062 |
| Ringtone (own card, after the devices block; also shown while the devices are not loaded or the engine is not running) | `Card` "Ringtone" / "Sonnerie": status line, `Button` outline "Choose a file…" / "Choisir un fichier…", `Button` ghost "Use the default ringtone" / "Utiliser la sonnerie par défaut", help line, the ringtone note below | Line: "Default ringtone" / "Sonnerie par défaut", or "Custom ringtone: {name}" / "Sonnerie personnalisée : {name}" (name sanitized to 60 characters, wraps). Help: "Accepted: WAV, MP3 files, up to 20 MB and 60 seconds." / "Formats acceptés : fichiers WAV, MP3, de 20 Mo et 60 secondes au maximum." (formats built from `app.RingtoneExtensions`, upper case) | Choose: native open dialog (`settings.Picker`, `mygo.Dialog.Open` on its own goroutine, filter: the extensions plus "*"; a cancelled dialog does nothing), then `Core.ImportRingtone(path)`. Reset: `Core.ResetRingtone`. Which ringtone plays is `Snapshot.Ringtone`. Both buttons wait for a request in flight (Busy spinner on the one pressed); a late answer after Settings was left is dropped | only when the app plays the ringtone itself (`Snapshot.OS.CustomRingtone`; absent with null audio, and then so is the note). Choose is disabled while a call rings (a modal dialog could cover Answer / Decline) with the line "A file cannot be chosen while a call is ringing." Reset only while a custom ringtone is configured (`Custom` or `Fallback`) | "Ringtone" card; status line; buttons by label | NEW (2026-12-01), no row |
| Key tones (own section after the ringtone; NEW 2026-12-04, no row) | `Toggle` row + help line | section "Key tones" / "Tonalités des touches"; "Play a tone for each key when dialling" / "Jouer une tonalité pour chaque touche lors de la numérotation"; help "Applies to the dial pad and the keyboard. The tones use the system default output and are silent during a call." (French in `settings/strings.go`) | `Core.SetKeyTones`: applies at once (`Snapshot.KeyTones`), saved as the preference `keyTones` (default on) | only when the app can play them (`Snapshot.OS.KeyTones`; absent with null audio); independent of the engine | switch named by its label | NEW |
| Ringtone failures | `Notice` error (dismissable), title "The ringtone was not changed" / "La sonnerie n'a pas été modifiée" | one message per `RingtoneResult`: unreadable ("The file could not be read. Check that it still exists and that you may open it."), too large or too long ("…The limits are 20 MB and 60 seconds."), unsupported or damaged ("…Accepted formats: WAV, MP3."), not saved ("…The previous one is kept."); a dialog that cannot open: "The file dialog could not be opened." (each in French too, `settings/strings.go`) | none | after a failed attempt; cleared by the next attempt, a reset or Dismiss; the previous ringtone stays | alert | NEW (2026-12-01), no row |
| Ringtone fallback | `Notice` warning, title "Custom ringtone unavailable" / "Sonnerie personnalisée indisponible" | "The custom ringtone “{name}” could not be loaded, so the default ringtone plays. Choose another file or go back to the default." | none (both buttons stay available) | `Ringtone.Fallback` (the stored copy is missing or undecodable; the status line then says "Default ringtone") | alert | NEW (2026-12-01), no row |
| Device notices | `Notice` warn | e.g. "{device} was unplugged; using {default}" | none; list reloaded on `AudioDevicesChanged`, open dropdown stays open | on change | status | UI-209, 210 |
| Mic access | `Notice` alert + Button | title/detail; "Open system settings" / "Ouvrir les réglages système" | opens OS page | Windows microphone privacy off | alert | UI-211 |
| Caption | Text | "Changes apply immediately, also during a call." | none | always | none | UI-210 |
| Error | `Notice` error | audio-error | none | on failure | alert | UI-210 |

### 4.12 Settings > Logs (NEW 2026-12-02, no row)

"Logs" / "Journal": what the app did since it started, to diagnose a problem afterwards. Pane id `logs`, last in the list.

| Control | Kit | Label EN / FR | Action | Enabled | A11y |
|---|---|---|---|---|---|
| About | `Card`: two help lines | "What the app did since it started, newest first: accounts, network, calls, updates. It holds no call number, no name and no password; folder paths of this computer may appear."; then "Also saved in: {path}" / "Également enregistré dans : {path}", or "Kept in memory only: it is lost when the app quits." | none | always | text |
| Copy | `Button` outline, Copy icon | "Copy the logs" / "Copier le journal"; then the status "Copied." / "Copié." until a new line arrives | every line the journal holds (up to 500), oldest first, with full date and time, to the clipboard | at least one line | button by label; status |
| Lines | `Card`: list, mono (`tokens.ListRowMeta`), time `HH:MM:SS` muted then the text, wrapping | the newest 200 lines, newest first; "Nothing yet." / "Rien pour l'instant." when empty; "{n} older lines are not shown; ..." when more exist | none | always | list "Log lines" / "Lignes du journal" |

The lines are English (they are for a diagnosis, like the stderr lines they copy). The window is redrawn for a new line only while
this pane is shown (`Core.SettingsPaneShown`). What is logged and what never is: `docs/conventions.md`, "The journal".

## 5. Status area (account state and call-receiving device)

One `StatusChip` in the title bar, always visible, one line, mono not used. Clicking it (or `Mod+Shift+S`, NEW) opens a popover (`Menu`-based panel).

| Aggregate state (worst account wins) | Chip (compact / wide) | Colour + icon | Band under title bar |
|---|---|---|---|
| All registered, this device receives | dot "Ready" / "Ready . rings here" ("Prêt . sonne ici") | success dot | none |
| All registered, another device receives (realtime master) | "Rings on {device}" / "Sonne sur {device}" | info dot + Laptop icon | none |
| Registering | spinner "Registering…" | muted spinner | none |
| Reconnecting realtime / master unknown | "Reconnecting…" / "master unknown" | warning dot | none |
| Some failed (Failed 403 etc.) | "Failed: 403" + account name in wide | danger dot | `Notice` error: "{account}: Failed: 403" + "Edit…" + "Try again" (UI-225, 226) |
| Offline (network) | "Offline" | warning dot | `Notice` warn: "Offline - will retry" |
| No account | "No account" | muted | none; Dial shows EmptyState |
| Do not disturb / Busy (own availability, NEW from CORE-055) | "Do not disturb" | danger-soft dot | none |

Popover content (top to bottom): per account row (title, `Badge` pill: "Not registered", "Registering…", "Failed: 403", "Registered", and the failure notice with Edit…/Try again); under the account "Calls ring on" radio list: This device / Automatic / (current master name, read-only); button "Receive calls here" / "Recevoir les appels ici" (UI-082) enabled when known, not here, not busy and the account is dialable; "Automatic selection" (UI-083); "Switching devices…" while pending (UI-081); error "Could not change the device" (`DeviceSelectionFailed`, alert) (UI-082..084); "Availability" `Select` Available/Busy/Away/Do not disturb (NEW, CORE-055, PDN-12); footer "Engine: {state}" (the old `engine-status`). The master line must stay within 320 px with a long FR device name (ellipsis in the popover row, full name in tooltip) (UI-084, UI-256).

Band area rule: at most one band is visible, by priority engine failure > registration failure > offline > last error (`Dismiss`, UI `last-error`) > storage issue (warn, UI W1); extra problems show as "{n} more" in the band that opens the popover. The incoming card sits below the band. Tray tooltip and icon mirror the same aggregate (section 2.3).

---

## 6. Incoming call (exact behaviour)

| Situation | Behaviour |
|---|---|
| Call arrives, main window visible and focused | Incoming card appears at the top of the content in every destination (slide 240 ms, instant under reduced motion); alert announced; ringtone starts; `Calls` nav badge pulses; focus goes to the card container only if no text field has focus; no OS notification (suppressed while focused, UI-054, UI-270) |
| Visible but not focused (other app in front) | Each newly ringing ID brings the main window forward once (`Show()`, which focuses); ordinary redraws never re-raise. Platform attention/notification and ringtone retain their own policies |
| Hidden, minimised, in tray | Each newly ringing ID restores/shows the main window, recreating it if closed, with the incoming card above the current destination. A request delayed by startup rechecks ringing/quitting. The inactive popup remains while the main lacks focus; tray, notification and ringtone policies remain independent. Later blur or registration updates do not steal focus again |
| Another call already active | Card is the 80-tall pinned variant above the active call; "Answer" holds the active call (PDN-13: confirm engine behaviour in `app-core` rows, else offer "Answer and hold"/"End and answer" split menu); ringtone plays at the same volume; active call audio is unaffected |
| Two or more ring | Card shows the first (UI-086); others appear as rows with Answer/Decline; when the first ends the next moves into the card (UI-091) |
| Call answered/ended elsewhere | Card, popup, notification and flash removed (UI-057); missed call -> notification `missed.<id>`, History badge, missed counter cleared when Calls or History is opened (UI-058, 092) |

OS notification (MyGo v0.10.0): `NewNotification{ID:"incoming.<id>", Title: caller, Body: "Incoming call . {account}"}`; NO Answer/Decline action buttons exist (`NotificationOptions` has no actions); click-only via `OnNotificationClick(id)` -> show main window on Calls (UI-056). Windows/Linux and packaged macOS (PDN-7); `NotificationsSupported()` false -> popup + flash only. The popup exists to compensate for the missing buttons (PDN-3).

Ringtone: one loop whatever the number of ringing calls (`should_ring`), stops on answer, decline, end, quit (UI-062); plays on the system default output (MyGo has no device selection, PDN-9).

Keys: `Mod+Enter` answers the card's call; `Mod+D` declines it; `Enter`/`Space` on the focused Answer or Decline button after the 600 ms guard; Tab from the card reaches Answer then Decline (UI-090). Plain `Esc` never declines. Optional global keys `Mod+Alt+A` / `Mod+Alt+D`, registered only while a call rings and unregistered on end (off by default, PDN-14). A hostile caller string is sanitised before display (UI-234).

---

## 7. Keyboard

### 7.1 Shortcut map (base shortcuts, then NEW)

| # | Mac | Win/Linux | Action | Context | Rows |
|---|---|---|---|---|---|
| 1 | Cmd+1 | Ctrl+1 | Phone item: the dialler; while a call is listed, Calls (no window is opened), and from Calls the dialler (3.1) | global | UI-235, 236 |
| 2 | Cmd+2 | Ctrl+2 | History | global | UI-237 |
| 3 | Cmd+3 | Ctrl+3 | Contacts | global | UI-238 |
| 4 | (none) | (none) | Mod+4 is not bound (three navigation items since 2026-12-02) | n/a | n/a |
| 5 | Cmd+, | Ctrl+, | Open Settings (last pane); no-op inside Settings | global | UI-239, 193 |
| 6 | Cmd+L | Ctrl+L | Dial destination + focus field | global | UI-240 |
| 7 | Cmd+Q | Ctrl+Q | Quit; confirms when calls are live (PDN-1) | global | UI-241 |
| 8 | Esc | Esc | Close the topmost layer: suggestions popup, dialog/quit confirmation, transfer panel, contact form/confirmation, history-clear confirmation, account form/delete confirmation | per layer | UI-242, 194 |
| 9 | Esc | Esc | (Settings) account form or delete confirmation | settings | UI-194 |
| 10 | Esc | Esc | (Calls) transfer panel | calls | UI-148 |
| 11 | 0-9 * # | same | Typed digit: Dial inserts in field; elsewhere sends tones only when a call holds the speaker in Tones mode; ignored on Contacts, with the transfer panel open and in text fields | main, no text focus | UI-079, 080, 183, 245 |
| 12 | 0-9 * # | same | Tones to the keypad call while the in-call keypad is open (any destination) | calls | UI-110 |
| 13 | Enter | Enter | Place call from the dial field | dial field | UI-243 |
| 14 | Enter | Enter | Submit transfer | transfer destination | UI-244 |
| 15 | Enter | Enter | Call back focused history row | history row | UI-247 |
| 16 | Up/Down | Up/Down | Move between history rows (clamped) | history | UI-158 |
| 17 | Home/End | Home/End | First/last history row (End near the end loads the next page) | history | UI-153, 158 |
| 18 | double-click | double-click | Call back a history row | history | UI-157 |
| 19 | Space | Space | Open audio dropdown; activate focused tab or segmented choice | audio, tabs | UI-249 |
| 20 | Up/Down | Up/Down | Move highlight in open dropdown (wrap, skip unavailable) | select popup | UI-207 |
| 21 | Enter | Enter | Select highlighted device | select popup | UI-207, 250 |
| 22 | Tab/Shift+Tab | same | Move focus | all | UI-248 |

NEW shortcuts (mark NEW in help sheet): `Mod+Enter` answer; `Mod+D` decline / hang up the focused call; `Mod+Shift+M` mute; `Mod+Shift+H` hold/resume; `Mod+Shift+K` keypad; `Mod+Shift+T` transfer; `Mod+]` / `Mod+[` next/previous call; `Mod+W` close (hide) window; `Mod+F` focus search of History/Contacts; `Mod+N` add contact on Contacts; `Mod+Shift+S` open status popover; `Mod+/` (and `?` on non-text focus) shortcut sheet; `F6` / `Shift+F6` cycle regions; `Mod+C` on a focused row copies the number; `Delete` on a focused history/contact row deletes (contact asks, UI-177); optional global `Mod+Alt+A` / `Mod+Alt+D` while ringing.

### 7.2 Focus order and rules

1. Launch focus: dial field (Dial destination). After Mod+L: field (Mod+1 shows the dialler or, while a call is listed, Calls: 3.1). After a destination change by nav click: the destination's first list or field.
2. Tab order per region: content (visual order), `CallBar`, bottom bar/rail, title bar (status chip, shortcut help, settings gear), window buttons last. Dial: field -> backspace -> account selector -> keys 1..# -> Call (skipped while disabled) -> CallBar -> nav -> chrome (UI-248 order, nav moved after the call button only).
3. Incoming card is first in the Tab order while present. Suggestions are not tab stops: they use arrow keys with `aria-activedescendant` semantics; Tab accepts.
4. Lists use one tab stop per row group (rows are tab stops in History, UI-159); arrows move inside.
5. Dialog/popover traps focus and restores it on close (kit `Dialog`); transfer panel and band actions restore the previous focus (UI-136).
6. Visible focus ring everywhere (kit `focusRing`: 3 DIP accent at 50%, keyboard only, UI-253).
7. Disabled controls are skipped but expose reasons as text (UI-072, 144, 150).

### 7.3 Type-to-dial

Dial: any digit/`*`/`#` goes to the field, letters start a name search; the first character also focuses the field. Calls: with the keypad open, tones. Elsewhere: ignored (never sends tones by accident, UI-080, UI-183). Paste (`Mod+V`) anywhere on Dial fills the field with core sanitising.

### 7.4 Accessibility

Every control has role, name and state; icon-only controls: tooltip + accessible name (table columns). Status pills are `Status`; failures and incoming call are `Alert` (no live regions in MyGo: announcements through Alert roles, UI-252). Tabs are Tab/aria-selected (UI-251). All names localised, ids stable English slugs (UI-233). Bottom bar and call card fit 320 px in FR with buttons >= 36 high (UI-254, 255). Contrast follows Dringg tokens (checked by `tokens/contrast.go`). Reduced motion honoured (section 10). Zoom (`Mod+=`/`Mod+-`, `SetZoom`) NEW, 80-150%.

### 7.5 macOS menu bar (NEW, native `App.SetMenu`)

DringgPhone: About, Settings… `Cmd+,`, Hide, Quit `Cmd+Q`. Call: Answer `Cmd+Enter`, Decline/Hang up `Cmd+D`, Mute, Hold, Keypad, Transfer…, New call `Cmd+L`. View: Phone/History/Contacts `Cmd+1..3`, Appearance (System/Light/Dark), Zoom. Window: Minimize, Close `Cmd+W`. Help: Keyboard shortcuts `Cmd+/`. Windows/Linux: no menu bar; the `?` title-bar button opens the shortcut sheet.

---

## 8. Component inventory

### 8.1 Reused kit components (Dringg `internal/kit`)

`Alert`, `Badge` (+ new variants), `AnnouncementBand` (band area), `Button` (all variants/sizes), `Card` family, `Checkbox`, `Dialog` (compact), `Disclosure`, `Input`/`TextArea`, `Label`, `ListRow`, `Menu` (status popover, row overflow), `Notice` (+`ClipboardToast`), `ScrollArea`, `Select`, `Separator`, `Spinner`, `Tabs`, `Toggle`, `Tooltip`, `Text`/`Style`, `BrandBadge`, Lucide icons (Phone, PhoneOff, PhoneIncoming, PhoneMissed, PhoneForwarded, Mic, MicOff, Pause, Play, Grid3x3, Clock, User, Settings, Volume2, VolumeX, Lock, Copy, Trash2, Plus, Delete, Search, X, ChevronDown, Laptop, Keyboard, Circle-check, Loader-circle).

### 8.2 NEW kit components (props, states, tokens)

| Component | Props | States | Token needs |
|---|---|---|---|
| `DialField` | `Value *string`, `Suggestions []Suggestion{Kind,Name,Address,Presence,Account}`, `Highlight *int`, `OnAccept`, `OnSubmit`, `Disabled`, `Invalid`, `Placeholder`, `AccessLabel`, `MaxRows`, `Rects` | empty, typing, popup open, highlighted, disabled, invalid, focus | DialInput text style, popup surface/border/shadow-select, row hover, controlHeightLg |
| `SearchField` | `Value`, `Placeholder`, `ResultCount`, `OnClear`, `AccessLabel` | empty, filled (clear visible), focus, loading | Input tokens, Search icon |
| `DialKey` / `Keypad` | `Digit`, `Letters`, `Size`, `Flash bool`, `OnPress`, `Disabled`; `Keypad` has `Mode`, `OnKey` | rest, hover, pressed (scale), flash 180 ms, focus, disabled | keyWidth/Height per mode, KeyDigit/KeyLetters text, surface-muted, hover, motion-flash |
| `CallCard` | `Name, Number, Account, Codec, State, Duration, Secure, Actions []Action, Transfer *Status, Compact` | per call state (dialling, ringing, connecting, live, held, ended, failed), muted overlay | call-* tokens, CallerName/Timer styles, card radius, spacing |
| `CallRow` | `Name, State, Duration, Focused, Actions, Compact` | rest, hover, focused, selected, ringing | call-* tokens, ListRow metrics |
| `CallBar` | `Name, Duration, State, OnMute, OnHangUp, OnOpen` | live, held, ringing | call-live/held bg tints, height 48/56 |
| `IncomingCallCard` | `Name, Number, Account, Variant(surface/banner/popup), OnAnswer, OnDecline, GuardMs` | ringing (pulse), guarded (first 600 ms ignore Enter), answered pending | call-ringing, success-solid, danger-solid, pulse motion |
| `Avatar` | `Name, Size(24/32/48/72), Presence, Tone from name hash` | initials, presence dot, missing name icon | avatar-tone-1..6 (neutral tints), presence-* |
| `Segmented` | `Options []{Label,Icon,Disabled}`, `Selected *int`, `AccessLabel`, `Size` | rest, hover, selected, focus, disabled option | accent-soft/accent, border, radius (check whether `Tabs` variant already covers it) |
| `LevelMeter` | `Level float32`, `Peak`, `Segments(20)`, `Active`, `AccessLabel` | idle, active, clipping, unavailable | meter-ok/warn/hot, border |
| `StatusChip` (+ popover) | `State`, `Text`, `Detail`, `Items`, `OnOpen` | per aggregate state, open, focus | chip height, dot sizes, status colours |
| `NavBar` | `Items []{Icon,Label,Badge,Selected}`, `Mode(bottom/rail/railLabels)`, `OnSelect` | rest, hover, selected, badge pulse, focus | rail widths 56/176, bottom height 56, accent-soft |
| `SplitView` | `Mode`, `List, Detail`, `Stack []`, `OnBack`, widths | compact/medium/wide, transition 240 ms | list-pane widths, breakpoints, hysteresis |
| `TitleBar` | `Left, Center, Right`, per-OS controls | active/inactive window, maximised, hover buttons | titlebar height 32, window button sizes (Win 46x31, Linux 32x28) |
| `EmptyState` | `Icon, Title, Body, Action` | default | icon size, text styles |
| `ShortcutSheet` | list of {Keys, Label, New} in a `Dialog` | default | Mono key caps |

Badge new variants: `call-live`, `call-held`, `call-ringing`, `call-ended`; Button new variants: `Answer` (success solid) and `HangUp` (danger solid) as `VariantDefault`-sibling looks (`VariantSuccess`, `VariantDestructive` already exists for outline).

---

## 9. Tokens

Reused as-is from `packages/design/theme.css` (generated Go tokens): `surface`, `surface-raised`, `surface-muted`, `text`, `text-secondary`, `text-muted`, `border`, `border-strong`, `accent`, `accent-hover`, `accent-soft`, `accent-border`, `on-accent`, `info`, `success(+soft,+border)`, `warning(+...)`, `danger(+...)`, `danger-solid`, `on-danger`, `hover`, `overlay`, `shadow-color`, `dialog-shadow`, `toggle-*`, `scrollbar-*`, `radius` (0.25rem), `motion-fast` 100, `motion-duration` 140, `motion-exit` 100, `motion-ease`, `motion-slide-duration` 240, `motion-press-scale`, fonts Geist / Geist Mono with `tnum`. Light: cobalt actions (accent), dark: reversed pair. GPUI semantic slots (success Answer, danger Hang up/Decline/Delete, primary accent for Save, UI-230) map as follows: Answer/Call = `success-solid`, Hang up = `danger-solid`, Save/Complete = `accent`.

NEW semantic tokens (added to `packages/design`-style source for the phone app; values are proposals, verify contrast in capture):

| Token | Light | Dark | Use |
|---|---|---|---|
| `success-solid` / `on-success` | #236e4e / #ffffff | #8dd7ae / #0f2a1c | Call, Answer buttons |
| `call-live` (+soft) | = success | = success | live pill, row dot, CallBar tint |
| `call-held` (+soft) | = warning | = warning | held pill |
| `call-ringing` (+soft) | = accent | = info | ringing pill, incoming card border |
| `call-ended` | = text-muted | = text-muted | ended pill |
| `presence-available/busy/away/offline` (ringing shares busy's colour) | success / danger / warning / border-strong | same mapping | contact and chip dots |
| `meter-ok/warn/hot` | success / warning / danger | same | `LevelMeter` segments |
| `avatar-tone-1..6` | neutral warm tints | neutral dark tints | `Avatar` background |
| `focus-ring` | accent 50% 3 DIP (existing rule) | same | focus |
| Sizes | `controlHeight` 32, `controlHeightTouch` 40, `controlHeightLg` 56, `keyW/H` 72x56 (compact), 88x60 (roomy), 96x64 (wide), `railW` 56 / `railWLabels` 176, `bottomBarH` 56, `callBarH` 56, `incomingCardH` 80/96, `popupW/H` 380x148, `titleBarH` 32, `listPaneW` 280..320..360, `breakpointMedium` 680, `breakpointWide` 1000, `hysteresis` 16 | | layout |
| Text styles | `DialInput` mono 28/32 tnum; `CallerName` semibold 20/24 (24 roomy); `CallerNumber` mono 13; `Timer` mono 20 tnum (card) / 13 (row); `KeyDigit` 22 medium; `KeyLetters` 10 +0.1em muted; `NavLabel` 11 medium; `Pill` 12 medium | | typography |
| Motion | `motion-flash` 180 (key flash, UI-070); `motion-pulse` 1200 loop (ring) | | section 10 |

No view contains a literal colour, size or duration; all come from `internal/tokens` (phone spec file) and `theme.Of(c)`.

---

## 10. Motion

| Transition | Duration (token) | Notes | Reduced motion |
|---|---|---|---|
| Hover/press fades, press scale 0.985 | `motion-fast` 100 | kit `fade`/`pressScale` | colours jump, scale stays 1 |
| Suggestions popup, menus, tooltips | `motion-fast` in, `motion-exit` out | opacity only | instant |
| Compact page push/pop | `motion-slide-duration` 240 | slide + fade of content | instant swap |
| Incoming card enter / exit | 240 / `motion-exit` | slide down from title bar | instant |
| Ring pulse (icon halo, Calls badge) | `motion-pulse` 1200, loops while ringing | stops after answer/end | static ring icon + 2 DIP call-ringing border, no loop |
| Key flash | `motion-flash` 180 | pressed look on click or typed digit (new press cancels older timer) | still shown (0 ms fade, 180 ms hold) because it is feedback, not decoration |
| Voice visualizer (behind the avatar of the call card and of the compact surface) | painted at `PulseFrameRate` (30) while the remote speaks; a 100 ms re-check while silent | only while the media flows (active, not held); the level is read by one poller goroutine (25 Hz, `calls/voice.go`; it pauses while nothing is painted, e.g. a minimized window) into an atomic, mapped linearly from the core's already logarithmic level (mu-law companded, 0..1; speech roughly 0.4 to 0.7, hiss below 0.15): 0 up to `VoiceGate` 0.16, 1 from `VoiceFull` 0.70 (both chosen from the companding maths, not from real audio), smoothed per frame (attack 0.5, release 0.12). Blob, ripples (history of 16 frames, 5 apart) and halo as in `tokens.Voice*`; flat fills and strokes, no view build per sample; each style's amplitude is scaled so its outermost edge at level 1 lands exactly at the reach it is given: 24 DIP in the card and 8 DIP in the compact surface. The card always reserves the room (`CallCardAvatarAbove` 8 above and `CallCardAvatarBelow` 12 below the 72 DIP avatar, on top of the 16 DIP padding and 12 DIP gap; 20 DIP taller than without, in every state and with the style Off), so it never reaches the name or the card's border and the card's height never changes | a still 2 DIP ring in call-live while the remote speaks (held 250 ms), nothing while silent |
| Call state change (pill, card) | `motion-duration` 140 cross-fade | | instant |
| Ended card auto-collapse | `motion-exit` 100 height + fade after `auto_dismiss_after_secs` | | instant removal |
| Breakpoint change | none (layout swaps with hysteresis) | | same |
| Popup window | none | | none |

---

## 11. Screenshot test matrix (headless, `kittest` + `DRINGG_SNAPSHOTS`)

Named states: V01 dial-idle, V02 dial-suggestions, V03 call-outgoing-ringing, V04 incoming-solo, V05 incoming-with-active, V06 call-active, V07 calls-two-held, V08 transfer-blind, V09 transfer-attended-consulting, V10 keypad-open-tones, V11 history-list, V12 history-empty/unavailable, V13 contacts-list, V14 contact-detail, V15 contact-edit-errors, V16 contacts-import-result, V17 account-missing, V18 reg-failed-band, V19 offline-band, V20 settings-general, V21 accounts-list, V22 account-form-errors, V23 audio, V24 audio-hotplug-notice, V25 status-popover, V26 quit-confirm, V27 dial-error-and-call-error, V28 popup-incoming (popup window itself, 380x148 only).

| Set | States | Axes | Count |
|---|---|---|---|
| A (mandatory, full) | V01, V02, V05, V07, V09, V11, V18, V23 | {light, dark} x {EN, FR} x {360, 480, 760, 1040} | 8 x 16 = 128 |
| B (standard) | the other 19 window states (not V28) | {light-EN, dark-FR} x {360, 1040} | 19 x 4 = 76 |
| C (breakpoints) | V01, V07, V21 | light-EN x {679, 680, 999, 1000} | 12 |
| D (min width) | V01, V05, V07 | light-FR x 320 | 3 |
| E (focus visible, keyboard) | V01, V05, V07 | light-EN x 480 with Tab focus | 3 |
| F (reduced motion static ring) | V04 | light-EN x 360 | 1 |
| G (popup) | V28 | {light, dark} x {EN, FR} | 4 |

Total about 227 images. Mandatory for CI gating: sets A, C, D. Sets B, E, F, G run nightly. Assertions beside pixels: no text overlap at 320/360 in FR (UI-254..256), accessible names present for every icon-only control, tab order equals 7.2.

---

## 12. Behaviour cross-check (UI-xxx -> section)

| Rows | Area | Section |
|---|---|---|
| UI-001..003, 005..011, 014..022, 028 | CLI flags, startup order, identity, base folders, exit codes | Not a screen: engine/app wiring; only UI-004/034 are placed (2.2). Listed as unplaced in section 12.1 |
| UI-004, 034 | start in tray | 2.2 |
| UI-012, 013, 271 | call links, single instance | 2.2, 4.1, 6 |
| UI-023..027, 029..033 | quit, close, window lifecycle | 2.1, 2.2, 7.1 (PDN-1, 2) |
| UI-035..044 | event flow, intent queue, tickers | Constraint C1 (principle 9); duration ticker -> 4.3; presence -> 4.8 |
| UI-045..052 | tray | 2.3, 4.9 |
| UI-053..060, 061, 062, 270 | notifications, attention, ringtone | 6, 2.4 |
| UI-063..085 | dial | 4.1, 5 (UI-081..084 moved to status popover) |
| UI-086..092 | incoming | 4.2, 6 |
| UI-093..134 | call card, rows, transfer status, consultation, copy address | 4.3, 4.4, 4.5 |
| UI-135, 254..256 | narrow layout, fit at 320 | 3.1, 11 |
| UI-136..151 | transfer sheet | 4.6 |
| UI-152..166 | history | 4.7 |
| UI-167..190, 275 | contacts | 4.8 |
| UI-191..194 | settings shell | 2.1, 4.9 |
| UI-195..201 | General | 4.9 |
| UI-202..211 | Audio | 4.11 |
| UI-212..224, 225..226 | Accounts, pills | 4.10, 5 |
| UI-227..231 | theme, type | 9 |
| UI-232..234 | i18n, ids, sanitising | 4 (labels), 7.4 |
| UI-235..250 | shortcuts | 7.1 |
| UI-251..253 | accessibility | 7.4 |
| UI-266 | visual QA binary | Replaced by matrix (11) |
| UI-267, 268 | OS backends, network/wake | 2.3, 6 (platform doc owns detail), PDN-7 |
| UI-269 | explicit quit mode | 2.2 |
| UI-272..274, 277 | call window reuse, new-call button, title | 2.1 (merged), 4.4 |
| UI-276 | pending focus after delete | 4.7 |

### 12.1 Rows not placed in a screen

UI-001, 002, 003, 005, 006, 007, 008, 009, 010, 011, 014, 015, 016, 017, 018, 019, 020, 021, 022, 028, 257, 258, 259, 260, 261, 262, 263, 264, 265: command-line flags, startup order, identity/data folders, exit codes, autopilot, watchdog, trace. They have no visible surface; they belong to the app wiring spec (app wiring) and the headless test plan. UI-003 (`--no-os-integration`) has one visible effect kept here: Settings > General shows "System integration: off" instead of tray/login/links rows (4.9). UI-266 is replaced by the screenshot matrix.

---

## 13. PRODUCT DECISION NEEDED

| # | Decision | Recommended default | Alternative |
|---|---|---|---|
| PDN-1 | `Mod+Q` ends live calls without asking while tray Quit asks (UI-025 vs UI-026); closing the last window without a tray also quits silently (UI-029) | Every user-initiated quit path (Mod+Q, macOS Quit, tray Quit, close-without-tray) asks when a call is live: "End {n} call(s) and quit?" with default focus on Cancel. OS logout cannot ask | Mod+Q immediate, only tray asks |
| PDN-2 | Selecting Calls or placing a call opened a dedicated call window in the earlier design (UI-073, 236, 272) | No second window: Calls destination + CallBar in the main window; call placement shows the call surface. Pop-out mini window deferred to v1.1 | Optional pop-out in v1; or a dedicated call window behind a setting |
| PDN-3 | MyGo v0.10.0 notifications cannot carry Answer/Decline buttons | Always-on-top inactive incoming popup window (Answer/Decline), click-only notification, taskbar flash, optional global shortcuts while ringing | Notification + raise window only; or native module/FFI notification with actions (experimental) |
| PDN-4 | The call window was always raised on incoming (UI-061) | Superseded by explicit user request 2026-11-27: present main once per new ringing ID, including hidden/minimized/closed; recheck delayed work, preserve drafts and avoid repeat-publication focus stealing | Actual OS foreground execution remains unverified; other proposals are unaffected |
| PDN-5 | Settings as a separate 460x600 window (UI-191) | In-app destination | Separate window (single instance) |
| PDN-6 | Default window size (core `DEFAULT_WINDOW` unknown; docs say 360x600/min 320x480) | 960x640 first launch, min 320x480, geometry remembered | 360x600 phone-like default |
| PDN-7 | macOS had no notifications, ringtone, autostart or call-link handler in the earlier design (dev only, UI-053, 267) | Enable all four on packaged macOS builds; tray/menu-bar item on all OS | Keep macOS reduced |
| PDN-8 | Mic level meter and output test sound need engine APIs that did not exist | Add engine tasks (input level stream >= 10 Hz, test tone to selected output); hide the meter with a note when absent | Ship without meter/test; or test via MyGo `audio` (cannot pick device) |
| PDN-9 | MyGo cannot choose the output device for the ringtone | Ringtone on system default output, documented in Settings | Native module / FFI for device-specific ringing |
| PDN-10 | Keep-running and tray-visible defaults are in core (open question 4) | Win/Linux: tray shown and keep-running ON; macOS: window close hides, app stays in Dock | Quit on close everywhere |
| PDN-11 | Language selector (launch-time only before, UI-232) | Add System/Français/English in General (runtime switch) | Keep launch-time only |
| PDN-12 | Own availability (Available/Busy/Away/DND, CORE-055) has no UI row | Select in the status popover; DND shown in chip | Not exposed in v1 |
| PDN-13 | Answering while a call is active: held vs end (engine rule not read) | Answer holds the active call | Split button "Answer and hold" / "End and answer" |
| PDN-14 | Global answer/decline shortcuts (`GlobalShortcut`, Wayland prompts) | Opt-in, off by default, registered only while ringing | Not offered |
