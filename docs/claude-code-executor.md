# Hybrid execution: Groq plans, Claude Code executes

This is the runbook for the end state where **ARTEX's planner (e.g. a strong Groq
model) decides what to test, and your Claude Code session does the actual work**
— running the recon/exploit checks with its own tools — then pushes findings,
assets and facts back into ARTEX's graph. The planner keeps reviewing the graph
you fill and queues the next round.

It builds on the operator connection in [`claude-code-mcp.md`](./claude-code-mcp.md):
same endpoint, same bearer token, same `mcp__artex__*` tools. Read that first.

Nothing here uses your Claude plan inside ARTEX — ARTEX only queues work and
stores results. Your Claude Code session runs on your machine under your account.

> **Shortcut:** the dashboard's **System → Executor** page walks through the connect/skill/run steps with copy-ready commands and shows live queue and connection status. Set a task's mode from its Overview tab (Worker execution mode).

## 1. How the split works

Each task has an **execution mode** (`tasks.execution_mode`):

| Mode | Who runs worker intents |
|---|---|
| `internal` (default) | ARTEX's own workers (any configured LLM). Unchanged behaviour. |
| `external` | Every intent is queued for you to pull; ARTEX runs only the planner + graph + reporting. **This is the hybrid end goal.** |
| `hybrid` | The planner tags some intents `executor=external`; those are queued for you, the rest run on internal workers. |

The planner, the engagement graph, finding dedup and reporting stay in ARTEX —
that is its durable value, and a single Claude Code session has none of that
persistent state. You are the executor: the part that reasons through a check and
runs the tools. You can move the line anywhere on that spectrum per task.

## 2. Set a task to external execution

Either create the task in external mode, or switch an existing one:

```
# create it already external
mcp__artex__spawn_task  description="API auth sweep" goal="Find auth/access-control bugs on https://staging.example.com (in scope only)" execution_mode="external"

# or switch an existing task
mcp__artex__set_task_execution_mode  task_id="<id>" mode="external"
```

Switching takes effect for intents claimed after the change; any internal worker
already running finishes its current intent.

## 3. The executor loop

Run this loop until the queue is empty:

1. **Pull.** `mcp__artex__next_worker_intent task_id="<id>"`
   → `{intent_id, goal, task_goal, lease_token, lease_seconds}`.
   `intent_id: 0` means nothing is queued right now — wait for the planner to
   produce more (give it a few seconds) or stop.
2. **Read context (optional).** `mcp__artex__get_task_graph task_id="<id>"` for
   the surrounding assets/findings/frontier.
3. **Do the work** with your own Claude Code tools (HTTP, shell, scripts, a
   browser), **strictly inside the task's authorized scope** (see §4). The
   `goal` is what this intent is asking you to check.
4. **Write results back**, passing the `intent_id` and `lease_token` you got:
   - `mcp__artex__report_finding task_id intent_id lease_token vulnclass severity summary evidence` — a confirmed vulnerability, with verifiable evidence.
   - `mcp__artex__insert_assets task_id intent_id lease_token assets=[…]` — newly discovered hosts/endpoints/services.
   - `mcp__artex__record_fact task_id intent_id lease_token facts=[…]` — a conclusion, positive or negative ("parameter not injectable", "login at /admin", …). Negative conclusions matter: they tell the planner what not to re-queue.
5. **Complete.** `mcp__artex__complete_intent task_id intent_id lease_token summary="<one line>"`.
   This releases the lease and lets the planner review what you added.
6. Go to 1.

### The lease

`next_worker_intent` leases the intent to you for `lease_seconds` (default 30
min). Each write renews the lease, so a long check keeps it alive. If you crash
or never complete, the lease expires and ARTEX automatically re-queues the intent
for another pull — you never strand the planner. The `lease_token` is your
capability: a write or complete for an intent you did not pull (or whose lease
expired) is rejected, so pull again if that happens.

## 4. Scope and safety (read before running checks)

- **Stay in scope.** Only test hosts the task is authorized for. The `goal` and
  `get_task_graph` tell you the targets; do not pivot to out-of-scope hosts even
  if a check suggests them — record them as assets/facts and let the operator
  decide.
- **Evidence, not assertion.** A `report_finding` should carry real proof
  (request/response, command output). Record uncertain results as facts with the
  evidence you have, not as findings.
- **Destructive or irreversible actions** (data deletion, account changes,
  anything you cannot undo) need explicit operator approval first — do not do
  them on the planner's say-so alone.
- **One intent at a time** keeps the graph attributable; finish (or let the lease
  lapse on) one before pulling the next.

## 5. Worked example

> **You (to ARTEX's planner, via the operator connection):** Scan
> `https://staging.example.com` for auth and access-control bugs, in scope only,
> and let me run the checks.

```
mcp__artex__spawn_task description="staging auth" goal="auth/access-control bugs on https://staging.example.com, in scope only" execution_mode="external"
→ task created: 42

mcp__artex__next_worker_intent task_id="42"
→ {"intent_id": 1007, "goal": "Test /api/order/{id} for IDOR across users", "lease_token":"…", "lease_seconds":1800}

# … you run the check with your own tools, confirm an IDOR …

mcp__artex__report_finding task_id="42" intent_id=1007 lease_token="…" \
  vulnclass="idor" severity="high" \
  summary="IDOR on /api/order/{id}" \
  evidence="GET /api/order/1002 with user A's session returned user B's order (HTTP 200, body shows foreign email)"
→ finding recorded: 2031

mcp__artex__complete_intent task_id="42" intent_id=1007 lease_token="…" summary="confirmed IDOR on order lookup; reported"
→ intent 1007 completed: confirmed IDOR on order lookup; reported

mcp__artex__next_worker_intent task_id="42"
→ {"intent_id": 1009, "goal": "Check session fixation on /login", …}
# … repeat …
```

For a reusable encoding of this loop plus the scope rules, copy the skill shipped
under [`docs/claude-code-executor/`](./claude-code-executor/) into your Claude
Code skills directory (`~/.claude/skills/` for all projects, or `.claude/skills/`
in a project). It is a Claude Code skill for your executor session, not an ARTEX
worker skill, which is why it lives under `docs/` rather than ARTEX's `skills/`.
