package server

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// newExternalTaskServer builds a test server and an external-mode task with one
// queued worker intent, returning the server, ctx, the task, and the intent id.
func newExternalTaskServer(t *testing.T) (*Server, context.Context, *Task, int64) {
	t.Helper()
	skipWithoutDSN(t)
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	if m.pg == nil {
		db.SkipNoPG(t)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := New(ctx, m, "", m.dir, m.dir)
	t.Cleanup(func() { stopTestServer(t, s, cancel) })

	task, err := s.m.CreateTaskWithOptions("external-exec", "Probe the target for auth bugs", db.TaskCreateOptions{
		ExecutionMode: db.ExecutionModeExternal,
	})
	if err != nil {
		t.Fatal(err)
	}
	intentID, err := task.Store.AddIntent(map[string]any{"summary": "test the login endpoint for IDOR"}, 10, nil, "planner")
	if err != nil {
		t.Fatal(err)
	}
	return s, ctx, task, intentID
}

// TestExecutorPullWriteComplete: pull → report_finding → complete; the intent
// ends done and leaves the queue.
func TestExecutorPullWriteComplete(t *testing.T) {
	s, ctx, task, intentID := newExternalTaskServer(t)

	// Pull.
	pullIn, _ := json.Marshal(map[string]any{"task_id": task.ID})
	pullRes, err := s.toolNextWorkerIntent().Call(ctx, pullIn, nil)
	if err != nil || pullRes.IsError {
		t.Fatalf("next_worker_intent: err=%v res=%s", err, pullRes.Flatten())
	}
	var pulled struct {
		IntentID   int64  `json:"intent_id"`
		LeaseToken string `json:"lease_token"`
	}
	if err := json.Unmarshal([]byte(pullRes.Flatten()), &pulled); err != nil {
		t.Fatalf("decode pull result %q: %v", pullRes.Flatten(), err)
	}
	if pulled.IntentID != intentID || pulled.LeaseToken == "" {
		t.Fatalf("pulled intent=%d token=%q, want intent=%d non-empty token", pulled.IntentID, pulled.LeaseToken, intentID)
	}

	// Report a finding bound to the pulled intent.
	findIn, _ := json.Marshal(map[string]any{
		"task_id":     task.ID,
		"intent_id":   pulled.IntentID,
		"lease_token": pulled.LeaseToken,
		"vulnclass":   "idor",
		"severity":    "high",
		"summary":     "IDOR on /api/order/{id}",
		"evidence":    "GET /api/order/1002 returned another user's order",
	})
	findRes, err := s.toolExecutorReportFinding().Call(ctx, findIn, nil)
	if err != nil || findRes.IsError {
		t.Fatalf("report_finding: err=%v res=%s", err, findRes.Flatten())
	}
	if !strings.Contains(findRes.Flatten(), "finding recorded:") {
		t.Fatalf("report_finding did not record a finding: %s", findRes.Flatten())
	}

	// Complete.
	compIn, _ := json.Marshal(map[string]any{
		"task_id":     task.ID,
		"intent_id":   pulled.IntentID,
		"lease_token": pulled.LeaseToken,
		"summary":     "confirmed IDOR, reported",
	})
	compRes, err := s.toolCompleteIntent().Call(ctx, compIn, nil)
	if err != nil || compRes.IsError {
		t.Fatalf("complete_intent: err=%v res=%s", err, compRes.Flatten())
	}

	// The intent is done and no longer pullable.
	n, err := task.Store.GetNode(intentID)
	if err != nil {
		t.Fatal(err)
	}
	if n.State != "done" {
		t.Fatalf("intent state = %q, want done", n.State)
	}
	pullRes2, _ := s.toolNextWorkerIntent().Call(ctx, pullIn, nil)
	if !strings.Contains(pullRes2.Flatten(), `"intent_id":0`) {
		t.Fatalf("expected empty queue after completion, got %s", pullRes2.Flatten())
	}
}

// TestExecutorCannotWriteForeignIntent: a write for an intent this session does
// not hold (wrong token, and unknown intent id) is rejected.
func TestExecutorCannotWriteForeignIntent(t *testing.T) {
	s, ctx, task, intentID := newExternalTaskServer(t)

	// Pull to establish a real lease for the real intent.
	pullIn, _ := json.Marshal(map[string]any{"task_id": task.ID})
	pullRes, err := s.toolNextWorkerIntent().Call(ctx, pullIn, nil)
	if err != nil || pullRes.IsError {
		t.Fatalf("pull: err=%v res=%s", err, pullRes.Flatten())
	}
	var pulled struct {
		LeaseToken string `json:"lease_token"`
	}
	_ = json.Unmarshal([]byte(pullRes.Flatten()), &pulled)

	// Wrong token for the real intent → rejected.
	badTokIn, _ := json.Marshal(map[string]any{
		"task_id": task.ID, "intent_id": intentID, "lease_token": "not-the-token",
		"vulnclass": "idor", "severity": "high", "summary": "x",
	})
	if res, err := s.toolExecutorReportFinding().Call(ctx, badTokIn, nil); err != nil || !res.IsError {
		t.Fatalf("write with wrong token: err=%v res=%s (want error)", err, res.Flatten())
	}

	// Unknown intent id with a real token → rejected.
	foreignIn, _ := json.Marshal(map[string]any{
		"task_id": task.ID, "intent_id": intentID + 99999, "lease_token": pulled.LeaseToken,
		"vulnclass": "idor", "severity": "high", "summary": "x",
	})
	if res, err := s.toolExecutorReportFinding().Call(ctx, foreignIn, nil); err != nil || !res.IsError {
		t.Fatalf("write for foreign intent: err=%v res=%s (want error)", err, res.Flatten())
	}
}

// TestSetExecutionModeToolRoundTrip: the MCP set tool persists and updates the
// in-memory mode, and an internal-mode task rejects a pull.
func TestSetExecutionModeToolRoundTrip(t *testing.T) {
	skipWithoutDSN(t)
	m, err := NewManager(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	if m.pg == nil {
		db.SkipNoPG(t)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := New(ctx, m, "", m.dir, m.dir)
	t.Cleanup(func() { stopTestServer(t, s, cancel) })

	task, err := s.m.CreateTaskWithOptions("mode-switch", "goal", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Internal by default: pulling is rejected.
	pullIn, _ := json.Marshal(map[string]any{"task_id": task.ID})
	if res, _ := s.toolNextWorkerIntent().Call(ctx, pullIn, nil); !res.IsError {
		t.Fatalf("pull on internal task should error, got %s", res.Flatten())
	}
	// Switch to external.
	setIn, _ := json.Marshal(map[string]any{"task_id": task.ID, "mode": "external"})
	if res, err := s.toolSetExecutionMode().Call(ctx, setIn, nil); err != nil || res.IsError {
		t.Fatalf("set external: err=%v res=%s", err, res.Flatten())
	}
	if got := task.ExecMode(); got != db.ExecutionModeExternal {
		t.Fatalf("in-memory mode = %q, want external", got)
	}
	idInt, _ := strconv.ParseInt(task.ID, 10, 64)
	if got, _ := s.m.pg.GetTask(idInt); got.ExecutionMode != db.ExecutionModeExternal {
		t.Fatalf("persisted mode = %q, want external", got.ExecutionMode)
	}
	// Now a pull succeeds (empty queue → intent_id 0, not an error).
	if res, err := s.toolNextWorkerIntent().Call(ctx, pullIn, nil); err != nil || res.IsError {
		t.Fatalf("pull after switch: err=%v res=%s", err, res.Flatten())
	}
}
