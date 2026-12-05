package server

import (
	"context"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Autumn-27/artex/db"
)

// TestSetTaskExecutionModeHTTP drives the dashboard endpoint that flips a task's
// execution mode: a valid mode persists and updates the in-memory task, and a
// bad mode or unknown task is rejected.
func TestSetTaskExecutionModeHTTP(t *testing.T) {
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

	task, err := s.m.CreateTaskWithOptions("mode-switch-http", "goal", db.TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}

	patch := func(id, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("PATCH", "/api/tasks/"+id+"/execution-mode", strings.NewReader(body))
		r.SetPathValue("id", id)
		w := httptest.NewRecorder()
		s.setTaskExecutionMode(w, r)
		return w
	}

	// Switch to external: 200, persisted, and in-memory.
	if w := patch(task.ID, `{"mode":"external"}`); w.Code != 200 {
		t.Fatalf("set external status=%d body=%s", w.Code, w.Body.String())
	}
	if got := task.ExecMode(); got != db.ExecutionModeExternal {
		t.Fatalf("in-memory mode = %q, want external", got)
	}
	idInt, _ := strconv.ParseInt(task.ID, 10, 64)
	if got, _ := s.m.pg.GetTask(idInt); got.ExecutionMode != db.ExecutionModeExternal {
		t.Fatalf("persisted mode = %q, want external", got.ExecutionMode)
	}

	// Back to internal works too.
	if w := patch(task.ID, `{"mode":"internal"}`); w.Code != 200 {
		t.Fatalf("set internal status=%d body=%s", w.Code, w.Body.String())
	}
	if got := task.ExecMode(); got != db.ExecutionModeInternal {
		t.Fatalf("in-memory mode = %q, want internal", got)
	}

	// A bad mode is a 400 and does not change the task.
	if w := patch(task.ID, `{"mode":"bogus"}`); w.Code != 400 {
		t.Fatalf("bad mode status=%d, want 400", w.Code)
	}
	if got := task.ExecMode(); got != db.ExecutionModeInternal {
		t.Fatalf("mode changed on bad input: %q", got)
	}

	// An unknown task id is a 404.
	if w := patch("999999999", `{"mode":"external"}`); w.Code != 404 {
		t.Fatalf("unknown task status=%d, want 404", w.Code)
	}
}
