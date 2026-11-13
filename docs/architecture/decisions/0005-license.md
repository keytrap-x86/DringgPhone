# ADR 0005 — GPL-3.0-or-later; App Store distribution unresolved
Status: accepted for the code; **open decision** for iOS/macOS App Store distribution

**Verified compatibility.** PJSIP: GPL-2.0-or-later (dual commercial) → combinable under GPLv3. OpenSSL 3: Apache-2.0 → compatible with GPLv3 (not with GPLv2-only). Opus, libsrtp, Speex resampler, SQLite (public domain), doctest (MIT): permissive. Qt 6: LGPL-3.0/GPL-3.0. Windows App SDK / WinUI 3: MIT. Jetpack Compose: Apache-2.0. WebRTC AEC bundled with PJSIP: BSD-3.

**Open issue (needs the owner's decision — not invented here).** Apple App Store terms have historically been held incompatible with the GPL (usage rules add restrictions the GPL forbids). Shipping a GPL PJSIP build on the iOS App Store therefore requires one of: (a) a commercial PJSIP licence from Teluu plus an App Store exception for our own code, (b) distribution outside the App Store (TestFlight does not avoid this; EU alternative marketplaces / sideloading might), (c) accepting the legal risk. Google Play and Microsoft Store do not have the same conflict. Recorded in the risk register as R-01; blocks M12 for iOS only.
