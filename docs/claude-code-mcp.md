# Operating ARTEX from Claude Code (MCP)

ARTEX exposes its orchestration tools over MCP so a user-run Claude Code session
can drive the platform with your own Claude plan. This is the ToS-compliant way
to put Claude on the operator layer: Claude Code runs on your machine under your
account; ARTEX never holds or uses your plan credentials.

## Endpoint

- **URL:** `http(s)://<your-artex-host>/api/mcp/serve` (e.g. `http://localhost:8787/api/mcp/serve`)
- **Transport:** MCP over HTTP, JSON-RPC 2.0 (`initialize`, `tools/list`, `tools/call`).
- **Auth:** the same bearer token as the ARTEX console API. Send
  `Authorization: Bearer <token>`.

### Getting a token

The MCP endpoint uses ARTEX's normal session auth (a JWT). Obtain one by logging
in to the console API:

```bash
TOKEN=$(curl -s http://localhost:8787/api/auth/login \
  -H 'content-type: application/json' \
  -d '{"username":"ARTEX","password":"<your-console-password>"}' | jq -r .token)
```

The token expires like any console session; re-run the login to mint a new one
when Claude Code starts reporting auth failures. (A dedicated long-lived
connector token is a possible future addition; for now this reuses the console
session so no new credential path is introduced.)

## Connect Claude Code

```bash
claude mcp add --transport http artex \
  http://localhost:8787/api/mcp/serve \
  --header "Authorization: Bearer $TOKEN"
```

Then in a Claude Code session the ARTEX tools appear as `mcp__artex__*`:
`spawn_task`, `list_tasks`, `get_task_graph`, `list_task_findings`,
`add_task_hint`, `set_goals`/`set_constraints` (via the task tools),
`get_task_node_detail`, worker-trace readers, and the finding-report tools.

## Example operator session

> **You:** Scan `https://staging.example.com` for auth and access-control bugs, in scope only.

Claude Code calls `spawn_task` with the target and goal; ARTEX starts the task,
its planner begins generating intents, and workers execute them. You then steer
and read progress from Claude Code:

- `list_tasks` — see the task and its state.
- `get_task_graph` — the exploration overview (assets, frontier, findings).
- `list_task_findings` — confirmed vulnerabilities with evidence.
- `add_task_hint` — nudge the planner ("focus the upload endpoint next round").

This gives Claude Code the **operator** role. To have Claude Code also perform
the actual checks (the hybrid "Groq plans, Claude executes" setup), see
`docs/claude-code-executor.md` once the external-executor mode (Part D) is
enabled on the task.
