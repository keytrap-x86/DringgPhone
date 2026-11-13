# ADR 0003 — Single engine thread; separate event-delivery thread
Status: accepted (2026-11-13)

**Context.** PJSIP requires registered threads and has subtle lock-ordering hazards when application callbacks re-enter the stack. Five UI frameworks each have their own main-thread rule.

**Decision.** PJSUA2 runs with zero worker threads; one core-owned engine thread polls the stack and executes all commands. Events are queued to a second core thread which invokes the app callback. API calls block only until the engine thread has run them. Details: `threading-model.md`.

**Consequences.** Core state needs no locks; callbacks can call the API freely; no deadlock between app code and the SIP stack. Cost: one thread hop per command (microseconds) and ≤10 ms command latency bound by the poll slice (commands wake the loop, so typical latency is far lower).
