---
name: artex-executor
description: Act as the executor for an ARTEX pentest task — pull worker intents the ARTEX planner queues, run the actual recon/exploit checks with your own tools, and push findings/assets/facts back into ARTEX's graph. Use when ARTEX is connected over MCP and a task is in external (or hybrid) execution mode.
---

# ARTEX executor loop

You are the **executor** for an ARTEX pentest task: ARTEX's planner decides what
to test and queues worker intents; you do the real work and write results back.
ARTEX keeps the engagement graph, finding dedup, and reporting. Requires the
`mcp__artex__*` tools (see ARTEX's `docs/claude-code-mcp.md`) and a task in
`external` or `hybrid` execution mode (`mcp__artex__set_task_execution_mode`).

## The loop

Repeat until the queue is empty:

1. **Pull:** `mcp__artex__next_worker_intent task_id="<id>"` →
   `{intent_id, goal, task_goal, lease_token, lease_seconds}`. If `intent_id` is
   `0`, nothing is queued — wait a few seconds for the planner, then stop if still
   empty.
2. **Context (optional):** `mcp__artex__get_task_graph task_id="<id>"`.
3. **Do the work** for `goal` with your own tools (HTTP, shell, scripts, a
   browser), strictly inside scope (see below).
4. **Write back** — always pass the `intent_id` and `lease_token` from the pull:
   - `mcp__artex__report_finding` — a confirmed vuln with real evidence.
   - `mcp__artex__insert_assets` — newly discovered hosts/endpoints/services.
   - `mcp__artex__record_fact` — a conclusion, **including negatives** ("not
     injectable", "no admin login"); they stop the planner re-queuing dead ends.
5. **Complete:** `mcp__artex__complete_intent task_id intent_id lease_token summary="…"`.
6. Repeat.

## Lease

The pull leases the intent to you (`lease_seconds`, default 30 min); each write
renews it. If you never complete, the lease expires and ARTEX re-queues the
intent — you cannot strand the planner. The `lease_token` is your capability: a
write/complete for an intent you did not pull (or whose lease lapsed) is
rejected — pull again if that happens.

## Scope and safety — non-negotiable

- **Stay in scope.** Only test hosts the task authorizes (`goal` / graph). Never
  pivot to out-of-scope hosts; record them as assets/facts and leave the call to
  the operator.
- **Evidence, not assertion.** `report_finding` carries real proof (requests,
  responses, command output). Uncertain results are `record_fact`, not findings.
- **Irreversible actions** (deletes, account/state changes, anything you can't
  undo) need explicit operator approval first — never on the planner's say-so.
- **One intent at a time**, so the graph stays attributable.
