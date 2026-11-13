# Cost strategy

Goal: minimise **cost per accepted task** (total spend including retries, escalations and review, divided by tasks that passed acceptance), not cost per attempt.

## ESTIMATION CONVENTION (not a measurement)

Real per-token prices and token counts are not available to the orchestrator. All figures below are **relative cost units** chosen as a planning convention:

| Tier | Model class | Cost units per agent-task of typical size |
|---|---|---|
| 0 | script / no agent | 0 (host CPU time only) |
| 1a | haiku | 1 |
| 1b | sonnet | 4 |
| 2 | opus | 20 |
| orchestrator | top-tier | not counted in task units; reported separately as `orchestrator_overhead_units` if the owner supplies a figure |

"Typical size" = a 15–60 min backlog task with a minimal context pack. A task with a much larger context is scaled by (context pack size / typical size) when estimating; any actual numbers the harness later exposes replace these conventions, and the record keeps both so the convention can be calibrated. Independent verification (tier 3) is priced as opus (20).

## Model selection by task type

| Task type | Default model | Escalate to | Examples |
|---|---|---|---|
| Scripted/mechanical (build scripts that only wrap known commands, file layout, formatting) | tier 0 script or haiku | sonnet | BUILD-001, BUILD-039, packaging stagings |
| Boilerplate UI with a written spec (screens, view models, theme tokens, lists) | haiku if `estimated_complexity: low`, else sonnet | opus after 2 failed attempts | MAC-002, MAC-005, LNX-002 |
| Tests from a clear spec (pytest integration, doctest tables, UI tests) | sonnet | opus | IT-*, MAC-015 |
| Docs/specs/backlogs | sonnet | opus for architecture-sensitive text | DOC-* |
| CI/workflow YAML | sonnet | opus | CI-*, BUILD-021 |
| Concurrency, lifetime, ABI, lifecycle-heavy platform glue | opus | stop, file blocker | CORE-001/003, BIND-002/011/022, IOS-008/009, AND-009/010, WIN-012 |
| Independent security/architecture review | opus (different instance, no author context) | — | SEC-001/002, REVIEW-001, REL-009 |
| Decisions needing owner input | no agent; file in risk register | owner | D-01..D-13 |

Rules: never use a higher tier because "it might be faster"; tier follows the task's `agent_tier` field unless a failure triggers escalation. Reviews are done by a model of equal or higher tier than the author and never share its context.

## Context minimisation

1. Give each agent a **context pack**: the task YAML, the files in `allowed_paths`, the header/ADR sections it names, and at most one example file. Do not forward conversation history or full docs.
2. Reference by path and section, not by pasting whole documents; point at `native-interop.md` rules rather than restating them.
3. Ask for structured results only (the JSON deliverable: changed files, tests run, blockers); no prose retellings.
4. Read-only exploration questions go to the cheapest tier that can do file search; their answers are summarised to the requester, not forwarded verbatim.
5. Never include secrets, large logs or build output; attach only the failing excerpt (≤ 50 lines).
6. One task per agent; do not keep an agent alive "for follow-ups" unless the follow-up is a corrected spec of the same task.
7. Reuse results: pinned versions, `config_site.h`, the cache of `third_party/install` and generated artifacts are built once and referenced.

## Retry and escalation policy

1. **Attempt 1–2 on the same tier**: the second attempt must carry a *corrected spec* (what failed, the failing test output excerpt, the clarified acceptance criterion). Re-running the identical prompt is forbidden.
2. After 2 failed attempts: **escalate one tier** (haiku → sonnet → opus), again with the corrected spec; maximum 2 attempts on that tier as well.
3. After the escalated tier fails (or the task is already at opus after 2 attempts): **stop and file a blocker** (id, task, attempts, tiers, evidence, suspected cause). The orchestrator decides: re-scope into smaller tasks, change the spec, or ask the owner. No further retries without a changed spec.
4. A failure of environment (missing tool, no Windows host, no remote) is a **blocker immediately**, not a retry.
5. Tasks whose validation says NOT VALIDATABLE ON DEV HOST close as `built-unverified`; they are not retried to make them pass.
6. Failed-attempt cost is booked to the task (not hidden); a task with ≥2 failures is flagged for spec review (the spec, not the model, is the first suspect).

## Parallelism limits

| Limit | Value | Reason |
|---|---|---|
| Concurrent agents total | ≤ 4 (≤ 2 at opus) | review and merge capacity; avoids burst spend |
| Per lane | 1 task per lane when `allowed_paths` could overlap; otherwise tasks with disjoint paths | lanes defined in `dependency-graph.md` |
| Core lane | serialised on `call_manager.*`, `account_manager.*`, `dringg.h` | file conflicts |
| Docker/Android emulator/Xcode builds | ≤ 1 heavy build at a time on the dev host | one machine |
| Independent reviewers | 1 per review task | |
| Cheap read-only searches | may exceed the limit if on haiku | |

## Tracking scheme (`.agent/cost-tracking.json`)

The authoritative schema is `.agent/cost-tracking.json`. Actuals are recorded as subagent token totals reported by the harness (prices are unknown, so no currency figures); the unit convention below is used for estimates only.

```
{
  "convention": { "haiku": 1, "sonnet": 4, "opus": 20, "kind": "estimation-convention" },
  "milestones": { "M5": { "estimated_units": 0, "actual_units": 0, "tasks_accepted": 0, "tasks_failed": 0 } },
  "tasks": { "WIN-001": {
      "milestone": "M5", "tier": 1, "model": "sonnet",
      "estimated_units": 4, "actual_units": 0,
      "attempts": [ { "n": 1, "model": "sonnet", "units": 4, "outcome": "failed|accepted|blocked", "reason": "" } ],
      "retry_units": 0, "escalations": 0, "status": "pending|accepted|blocked" } },
  "failed_task_units": 0, "retry_units": 0,
  "model_utilisation": { "haiku": { "tasks": 0, "units": 0 }, "sonnet": {}, "opus": {} },
  "cost_per_accepted_task": 0
}
```

Rules: record `estimated_units` at planning time and `actual_units` after each attempt using the convention (or real numbers if later available, with `"source": "measured"`); `retry_units` = sum of units of attempts after the first; `cost_per_accepted_task` = (sum of all actual units) / accepted tasks, per milestone and overall; `model_utilisation` shows the share of units per model so over-use of opus is visible; review tasks count as separate tasks.

## Per-milestone estimate (ESTIMATES in convention units — not measurements)

Method: unit per task by tier/complexity (tier 0 = 0; tier 1 low = 1, otherwise 4; tier 2 and tier 3 = 20) summed from `task-backlog.md` and `task-backlog-platforms.md`; M0 and M1 are rough (docs, build and engine foundation); then ×1.35 for retries, escalations and review overhead. Orchestrator cost excluded.

| M | Name | Tasks (backlog) | Base units | Estimate with overhead |
|---|---|---|---|---|
| M0 | Architecture and dev environment | DOC-001..003, BUILD-001, INFRA-001, CI-001 | 25 | 34 |
| M1 | Core foundation | CORE-001 | 30 | 41 |
| M2 | Registration and accounts | CORE-002/010/011/012/020/021, IT-001 | 41 | 55 |
| M3 | Basic audio calls | CORE-003, TOOL-001, IT-002..004, CI-002, REVIEW-001 | 54 | 73 |
| M4 | Advanced call management | CORE-022, 030..037, INFRA-002, IT-013 | 118 | 159 |
| M5 | Windows app | 19 tasks (BUILD-020/021/061, BIND-010/011, WIN-001..014) | 137 | 185 |
| M6 | macOS app | 18 tasks | 105 | 142 |
| M7 | Linux app | 18 tasks | 108 | 146 |
| M8 | Android app | 23 tasks | 181 | 244 |
| M9 | iOS app | 18 tasks | 181 | 244 |
| M10 | Integration and interop | 7 tasks | 25 | 34 |
| M11 | Security, performance, accessibility | 17 tasks (2 tier-3 reviews) | 107 | 144 |
| M12 | Packaging and release | 10 tasks | 85 | 115 |
| | **Total** | | **1197** | **1616** |

Observations (from the estimate, not measurements): M4, M8 and M9 dominate because of opus-tier lifecycle/concurrency work; roughly 60% of total units are opus-priced (tier 2 and 3). Cost levers: keep tier-2 tasks small and well specified, push mechanical work to tier 0/haiku, avoid re-running full-platform builds, cache PJSIP builds, and run macOS/Windows CI sparingly (CI runner minutes are a separate real-money cost, see R-11 and D-06).

Estimates are to be recalibrated at the end of M3 and M6 against recorded attempts; if actual > 1.5× estimate for a milestone, the orchestrator re-plans before starting the next.
