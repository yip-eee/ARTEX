package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Autumn-27/artex/agent"
	"github.com/Autumn-27/artex/db"
	actool "github.com/Autumn-27/norma/tool"
)

// Part D — hybrid execution. These are the MCP-only tools a user-run Claude Code
// session uses to EXECUTE queued worker intents: pull the next external intent,
// write its findings/assets/facts back into the task's graph, and complete it.
// They are exposed only over the inbound MCP server (mcpExposedTools), never
// seeded into the agent tools table, so no internal agent sees them.
//
// Capability model: next_worker_intent claims the intent (open→running) and hands
// back a lease_token — the unclaim-token fence the internal worker path already
// uses. Every subsequent write/complete requires that token, and the server
// validates it against the running intent (RenewExternalLease / SettleIntentClaim),
// so a session can only write to or complete an intent it actually pulled, and a
// write for an intent it does not hold is rejected. The lease also bounds
// abandonment: if the session never completes, the intent's lease expires and the
// ordinary stale-claim sweep reopens it (see db/external_intent.go).

// mcpExecutorTools returns the external-executor tool set for the MCP endpoint.
func (s *Server) mcpExecutorTools() []actool.CoreTool {
	return []actool.CoreTool{
		s.toolNextWorkerIntent(),
		s.toolExecutorReportFinding(),
		s.toolExecutorInsertAssets(),
		s.toolExecutorRecordFact(),
		s.toolCompleteIntent(),
		s.toolSetExecutionMode(),
	}
}

// resolveExternalTask looks up a task and confirms it runs intents externally
// (external or hybrid mode). Returns a tool error result when not.
func (s *Server) resolveExternalTask(taskID string) (*Task, *actool.Result) {
	t, ok := s.m.Task(strings.TrimSpace(taskID))
	if !ok {
		r := actool.Errorf("task not found: " + taskID)
		return nil, &r
	}
	if mode := t.ExecMode(); mode != db.ExecutionModeExternal && mode != db.ExecutionModeHybrid {
		r := actool.Errorf(fmt.Sprintf("task %s is in %q execution mode; the external executor runs only tasks in external or hybrid mode (set it with set_task_execution_mode or spawn the task with execution_mode=external)", taskID, mode))
		return nil, &r
	}
	return t, nil
}

// holdExternalIntent validates that token still holds the running external claim
// on intentID and renews the lease. Returns a tool error result when the session
// does not hold the intent.
func (s *Server) holdExternalIntent(t *Task, intentID int64, token string) *actool.Result {
	if strings.TrimSpace(token) == "" {
		r := actool.Errorf("lease_token is required (the token next_worker_intent returned for this intent)")
		return &r
	}
	if intentID <= 0 {
		r := actool.Errorf("intent_id is required")
		return &r
	}
	if err := t.Store.RenewExternalLease(intentID, token, db.DefaultExternalLeaseTTL); err != nil {
		if errors.Is(err, db.ErrIntentClaimLost) {
			r := actool.Errorf(fmt.Sprintf("intent %d is not held by this session (its lease expired or it was never pulled); pull it again with next_worker_intent", intentID))
			return &r
		}
		r := actool.Errorf(err.Error())
		return &r
	}
	return nil
}

// executorDelegate builds a ToolSet bound to the task's store, anchored to the
// pulled intent, and Calls the chosen write tool. When injectIntent is set, the
// intent_id argument is forced to the held intent (overriding any client value),
// so the write is bound to the intent the session leased.
func (s *Server) executorDelegate(ctx context.Context, t *Task, intentID int64, in json.RawMessage, pick func(*agent.ToolSet) actool.CoreTool, injectIntent bool) (actool.Result, error) {
	taskIDInt, _ := strconv.ParseInt(t.ID, 10, 64)
	tsx := agent.NewToolSet(t.Store, "external-executor")
	if s.m.Assets() != nil {
		tsx.SetAssetStore(s.m.Assets(), s.m.Assets().Companies())
	}
	tsx.SetTaskID(taskIDInt)
	tsx.SetOwnerNode(intentID) // anchor inserted assets/writes to the pulled intent
	tsx.SetNotify(t.Notify)    // wake the planner on the new graph writes
	if injectIntent {
		var m map[string]json.RawMessage
		if len(in) > 0 {
			_ = json.Unmarshal(in, &m)
		}
		if m == nil {
			m = map[string]json.RawMessage{}
		}
		m["intent_id"], _ = json.Marshal(intentID)
		in, _ = json.Marshal(m)
	}
	return pick(tsx).Call(ctx, in, nil)
}

// stripExecutorHeader removes the executor-routing fields (task_id / intent_id /
// lease_token) from a tool's arguments before they are handed to the underlying
// per-task write tool, which does not expect them.
func stripExecutorHeader(in json.RawMessage) json.RawMessage {
	var m map[string]json.RawMessage
	if len(in) == 0 || json.Unmarshal(in, &m) != nil {
		return json.RawMessage("{}")
	}
	delete(m, "task_id")
	delete(m, "intent_id")
	delete(m, "lease_token")
	out, _ := json.Marshal(m)
	return out
}

func (s *Server) toolNextWorkerIntent() actool.CoreTool {
	return wrTool("next_worker_intent",
		"Pull the next worker intent queued for the external executor on the given task (external/hybrid execution mode). Claims the intent (so no other executor or internal worker takes it) and returns {intent_id, goal, task_goal, lease_token, lease_seconds}. Do the actual recon/exploit work for the intent with your own tools, then write results back with report_finding/insert_assets/record_fact (pass this intent_id and lease_token) and finish with complete_intent. If nothing is queued, intent_id is 0. Call get_task_graph(task_id) for the surrounding graph context.",
		objSchema(map[string]any{"task_id": strParam("the task to pull a worker intent from")}, "task_id"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				TaskID string `json:"task_id"`
			}
			_ = json.Unmarshal(in, &a)
			t, errRes := s.resolveExternalTask(a.TaskID)
			if errRes != nil {
				return *errRes, nil
			}
			pending, err := s.engine.pendingExternalIntents(t, 10)
			if err != nil {
				return actool.Errorf(err.Error()), nil
			}
			for _, intent := range pending {
				token, err := t.Store.ClaimExternalIntentToken(intent.ID, "claude-code-executor", db.DefaultExternalLeaseTTL)
				if err != nil {
					return actool.Errorf(err.Error()), nil
				}
				if token == "" {
					continue // raced with another pull; try the next
				}
				return jsonResult(map[string]any{
					"intent_id":     intent.ID,
					"goal":          intentGoalText(intent),
					"payload":       json.RawMessage(intent.Payload),
					"task_goal":     t.Goal,
					"lease_token":   token,
					"lease_seconds": int64(db.DefaultExternalLeaseTTL.Seconds()),
					"note":          "do the work, then report_finding/insert_assets/record_fact with this intent_id + lease_token, and complete_intent when done. Call get_task_graph(task_id) for context.",
				})
			}
			return jsonResult(map[string]any{"intent_id": 0, "message": "no worker intents are queued for the external executor on this task right now"})
		})
}

func (s *Server) toolExecutorReportFinding() actool.CoreTool {
	base := agent.NewToolSet(nil, "external-executor").ReportFindingTool()
	return wrTool("report_finding", base.Description()+"\n\n[external executor] pass task_id and the lease_token from next_worker_intent; the finding is bound to the intent you pulled.",
		withExecutorHeader(base.InputSchema()),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			t, intentID, token, errRes := s.executorHeader(in)
			if errRes != nil {
				return *errRes, nil
			}
			if held := s.holdExternalIntent(t, intentID, token); held != nil {
				return *held, nil
			}
			return s.executorDelegate(ctx, t, intentID, stripExecutorHeader(in), (*agent.ToolSet).ReportFindingTool, true)
		})
}

func (s *Server) toolExecutorInsertAssets() actool.CoreTool {
	base := agent.NewToolSet(nil, "external-executor").InsertAssetsTool()
	return wrTool("insert_assets", base.Description()+"\n\n[external executor] pass task_id and the lease_token from next_worker_intent; assets are anchored to the intent you pulled.",
		withExecutorHeader(base.InputSchema()),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			t, intentID, token, errRes := s.executorHeader(in)
			if errRes != nil {
				return *errRes, nil
			}
			if held := s.holdExternalIntent(t, intentID, token); held != nil {
				return *held, nil
			}
			// insert_assets has no intent_id arg (anchoring is via SetOwnerNode).
			return s.executorDelegate(ctx, t, intentID, stripExecutorHeader(in), (*agent.ToolSet).InsertAssetsTool, false)
		})
}

func (s *Server) toolExecutorRecordFact() actool.CoreTool {
	base := agent.NewToolSet(nil, "external-executor").RecordFactTool()
	return wrTool("record_fact", base.Description()+"\n\n[external executor] pass task_id and the lease_token from next_worker_intent; facts are linked to the intent you pulled.",
		withExecutorHeader(base.InputSchema()),
		func(ctx context.Context, in json.RawMessage) (actool.Result, error) {
			t, intentID, token, errRes := s.executorHeader(in)
			if errRes != nil {
				return *errRes, nil
			}
			if held := s.holdExternalIntent(t, intentID, token); held != nil {
				return *held, nil
			}
			return s.executorDelegate(ctx, t, intentID, stripExecutorHeader(in), (*agent.ToolSet).RecordFactTool, true)
		})
}

func (s *Server) toolCompleteIntent() actool.CoreTool {
	return wrTool("complete_intent",
		"Mark a pulled worker intent done after you have written its results (report_finding/insert_assets/record_fact). Releases the lease and lets the planner review the graph you filled. Pass task_id, intent_id, and the lease_token from next_worker_intent.",
		objSchema(map[string]any{
			"task_id":     strParam("the task the intent belongs to"),
			"intent_id":   map[string]any{"type": "integer", "description": "the intent id returned by next_worker_intent"},
			"lease_token": strParam("the lease_token returned by next_worker_intent"),
			"summary":     strParam("optional: a one-line summary of what you did / concluded"),
		}, "task_id", "intent_id", "lease_token"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			t, intentID, token, errRes := s.executorHeader(in)
			if errRes != nil {
				return *errRes, nil
			}
			if err := t.Store.SettleIntentClaim(intentID, token, "done"); err != nil {
				if errors.Is(err, db.ErrIntentClaimLost) {
					return actool.Errorf(fmt.Sprintf("intent %d is not held by this session (its lease expired or it was never pulled)", intentID)), nil
				}
				return actool.Errorf(err.Error()), nil
			}
			t.Notify() // wake the planner to review the completed intent's graph writes
			var a struct {
				Summary string `json:"summary"`
			}
			_ = json.Unmarshal(in, &a)
			msg := fmt.Sprintf("intent %d completed", intentID)
			if strings.TrimSpace(a.Summary) != "" {
				msg += ": " + a.Summary
			}
			return actool.Text(msg), nil
		})
}

func (s *Server) toolSetExecutionMode() actool.CoreTool {
	return wrTool("set_task_execution_mode",
		"Set who runs a task's worker intents: internal (ARTEX's own workers), external (you, via next_worker_intent/complete_intent), or hybrid (only intents the planner tags for the external executor; the rest run internally). Takes effect for intents claimed after the change; in-flight internal workers finish. Use external to run a task's checks yourself end to end.",
		objSchema(map[string]any{
			"task_id": strParam("the task to change"),
			"mode":    map[string]any{"type": "string", "enum": []string{"internal", "external", "hybrid"}, "description": "internal | external | hybrid"},
		}, "task_id", "mode"),
		func(_ context.Context, in json.RawMessage) (actool.Result, error) {
			var a struct {
				TaskID string `json:"task_id"`
				Mode   string `json:"mode"`
			}
			_ = json.Unmarshal(in, &a)
			t, ok := s.m.Task(strings.TrimSpace(a.TaskID))
			if !ok {
				return actool.Errorf("task not found: " + a.TaskID), nil
			}
			mode := strings.TrimSpace(a.Mode)
			if !db.ValidExecutionMode(mode) {
				return actool.Errorf(fmt.Sprintf("invalid mode %q (want internal|external|hybrid)", a.Mode)), nil
			}
			taskIDInt, _ := strconv.ParseInt(t.ID, 10, 64)
			if err := s.m.PG().SetTaskExecutionMode(taskIDInt, mode); err != nil {
				return actool.Errorf(err.Error()), nil
			}
			t.setExecMode(mode)
			return actool.Text(fmt.Sprintf("task %s execution mode set to %s", t.ID, mode)), nil
		})
}

// executorHeader parses the executor-routing fields common to the write/complete
// tools (task_id, intent_id, lease_token) and resolves the task, validating it is
// in external/hybrid mode.
func (s *Server) executorHeader(in json.RawMessage) (*Task, int64, string, *actool.Result) {
	var a struct {
		TaskID    string          `json:"task_id"`
		IntentID  json.RawMessage `json:"intent_id"`
		LeaseToke string          `json:"lease_token"`
	}
	_ = json.Unmarshal(in, &a)
	t, errRes := s.resolveExternalTask(a.TaskID)
	if errRes != nil {
		return nil, 0, "", errRes
	}
	return t, parseProfileID(a.IntentID), a.LeaseToke, nil
}

// withExecutorHeader adds task_id / intent_id / lease_token to a per-task write
// tool's object schema and marks them required, so the external executor supplies
// its routing + lease capability alongside the tool's own fields.
func withExecutorHeader(schema map[string]any) map[string]any {
	out := map[string]any{"type": "object"}
	props := map[string]any{}
	if p, ok := schema["properties"].(map[string]any); ok {
		for k, v := range p {
			props[k] = v
		}
	}
	props["task_id"] = strParam("the task the pulled intent belongs to")
	props["intent_id"] = map[string]any{"type": "integer", "description": "the intent id returned by next_worker_intent"}
	props["lease_token"] = strParam("the lease_token returned by next_worker_intent")
	out["properties"] = props
	req := map[string]bool{"task_id": true, "intent_id": true, "lease_token": true}
	if r, ok := schema["required"].([]any); ok {
		for _, x := range r {
			if name, ok := x.(string); ok {
				req[name] = true
			}
		}
	}
	reqList := make([]any, 0, len(req))
	for name := range req {
		reqList = append(reqList, name)
	}
	out["required"] = reqList
	return out
}

// intentGoalText extracts a human-readable goal/summary from an intent node's
// payload for next_worker_intent's response; falls back to the raw payload.
func intentGoalText(n *db.Node) string {
	var p map[string]any
	if json.Unmarshal(n.Payload, &p) == nil {
		for _, k := range []string{"summary", "content", "goal", "description"} {
			if v, ok := p[k].(string); ok && strings.TrimSpace(v) != "" {
				return v
			}
		}
	}
	return string(n.Payload)
}
