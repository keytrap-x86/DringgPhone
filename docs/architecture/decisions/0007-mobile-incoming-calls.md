# ADR 0007 — Mobile background incoming calls depend on push; the gateway is optional and external
Status: accepted (2026-11-13); infrastructure choice **open**

**Context.** iOS suspends apps and forbids long-lived background sockets for VoIP; incoming calls while backgrounded require a PushKit VoIP push, which only a server holding our APNs credentials can send. A generic SIP provider cannot do this. Android permits a foreground service holding a registration (battery/Doze cost) and optionally FCM.

**Decision.** The core exposes push-token/registration hooks (RFC 8599 `pn-*` Contact parameters) but contains no push infrastructure. Out of the box: iOS receives calls only while foregrounded; Android receives calls through an opt-in foreground service. Background delivery on iOS requires either a PBX that implements RFC 8599 with our app's APNs key or a self-hosted push gateway. Running any hosted gateway is paid infrastructure and needs owner approval.

**Consequences.** Honest, documented limitation for "universal SIP" on iOS. No proprietary cloud dependency.
