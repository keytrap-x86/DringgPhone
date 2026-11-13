# ADR 0009 — One engine per process
Status: accepted (2026-11-13)

**Context.** PJSUA is a process-wide singleton. **Decision.** `dg_engine_create` returns `DG_ERR_ALREADY_EXISTS` while an engine is alive; create→destroy→create is supported and tested. **Consequences.** Tests needing two user agents use the SIP server's own applications (echo, originate) or SIPp, or two processes.
