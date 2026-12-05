# Operating ARTEX from Claude Code (MCP)

ARTEX exposes its orchestration tools over MCP so a user-run Claude Code session
can drive the platform with your own Claude plan. This is the ToS-compliant way
to put Claude on the operator layer: Claude Code runs on your machine under your
account; ARTEX never holds or uses your plan credentials.

## Endpoint

- **URL:** `http(s)://<your-artex-host>/api/mcp/serve` (e.g. `http://localhost:8787/api/mcp/serve`)
- **Transport:** MCP over HTTP, JSON-RPC 2.0 (`initialize`, `tools/list`, `tools/call`).
- **Auth:** a bearer token. Send `Authorization: Bearer <token>`. The endpoint
  accepts either a long-lived **API token** (recommended) or a console session
  JWT.

### Getting a token (recommended: a long-lived API token)

Create a connector token once in the console — **System → Connector tokens →
Create token** — give it a name, and copy the `artex_pat_…` secret it shows.
It is displayed only once (ARTEX stores only a hash), never expires on its own,
and is accepted **only** on the MCP endpoint, so it cannot drive the rest of the
console API. Revoke it anytime from the same page.

```bash
TOKEN=artex_pat_…   # the secret you copied from the console
```

That's it — no re-minting. Skip to **Connect Claude Code** below.

### Alternative: a console session JWT

If you'd rather not create an API token, you can reuse a console session. This
token **expires with the login**, so you must re-mint it whenever Claude Code
starts reporting auth failures:

```bash
TOKEN=$(curl -s http://localhost:8787/api/auth/login \
  -H 'content-type: application/json' \
  -d '{"username":"ARTEX","password":"<your-console-password>"}' | jq -r .token)
```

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
