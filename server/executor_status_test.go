package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// TestExecutorStatusEndpoint: connected flips on once an API token is used, and
// an external task shows up in the queues with its waiting count.
func TestExecutorStatusEndpoint(t *testing.T) {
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

	// Isolate from other live tokens so "connected" is decided by this test.
	_, _ = m.pg.Exec(`UPDATE api_tokens SET revoked_at=now() WHERE revoked_at IS NULL`)

	task, err := s.m.CreateTaskWithOptions("exec-status", "goal", db.TaskCreateOptions{ExecutionMode: db.ExecutionModeExternal})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.pg.Exploration(task.ExpID).AddIntent(map[string]any{"summary": "w"}, 5, nil, "planner"); err != nil {
		t.Fatal(err)
	}

	get := func() map[string]any {
		w := httptest.NewRecorder()
		s.executorStatus(w, httptest.NewRequest("GET", "/api/executor/status", nil))
		if w.Code != 200 {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	if got := get(); got["connected"] != false {
		t.Fatalf("connected before any token use = %v, want false", got["connected"])
	}
	secret, tok, err := m.pg.CreateAPIToken("status-test")
	if err != nil {
		t.Fatal(err)
	}
	defer m.pg.Exec(`DELETE FROM api_tokens WHERE id=$1`, tok.ID)
	if _, ok, err := m.pg.VerifyAPIToken(secret, db.APITokenScopeMCP); err != nil || !ok {
		t.Fatalf("verify: ok=%v err=%v", ok, err)
	}
	got := get()
	if got["connected"] != true {
		t.Fatalf("connected after token use = %v, want true", got["connected"])
	}
	if got["waiting"].(float64) < 1 {
		t.Fatalf("waiting = %v, want >= 1", got["waiting"])
	}
}

// TestExecutorStatusEndpointConnectedViaSessionJWT: an external/hybrid run
// driven over a console session JWT never touches api_tokens.last_used_at, so
// "connected" must still flip on from a claimed intent's lease heartbeat, not
// only from an API-token verify.
func TestExecutorStatusEndpointConnectedViaSessionJWT(t *testing.T) {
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

	// Isolate from any live API token: this run's "connected" must come only
	// from the external-lease heartbeat below.
	_, _ = m.pg.Exec(`UPDATE api_tokens SET revoked_at=now() WHERE revoked_at IS NULL`)

	task, err := s.m.CreateTaskWithOptions("exec-status-jwt", "goal", db.TaskCreateOptions{ExecutionMode: db.ExecutionModeExternal})
	if err != nil {
		t.Fatal(err)
	}
	// A claimed intent's heartbeat otherwise outlives this test and pollutes
	// "connected" for every other test sharing this DB.
	t.Cleanup(func() { _, _ = m.DeleteTask(task.ID, DeleteTaskOptions{}) })
	exp := m.pg.Exploration(task.ExpID)
	if _, err := exp.AddIntent(map[string]any{"summary": "w"}, 5, nil, "planner"); err != nil {
		t.Fatal(err)
	}
	fr, err := exp.ReadyFrontier(10)
	if err != nil || len(fr) != 1 {
		t.Fatalf("frontier=%d err=%v", len(fr), err)
	}
	if tok, err := exp.ClaimExternalIntentToken(fr[0].ID, "cc", 0); err != nil || tok == "" {
		t.Fatalf("claim: %q %v", tok, err)
	}

	w := httptest.NewRecorder()
	s.executorStatus(w, httptest.NewRequest("GET", "/api/executor/status", nil))
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["connected"] != true {
		t.Fatalf("connected after claiming an external intent with no API token used = %v, want true", got["connected"])
	}
}
