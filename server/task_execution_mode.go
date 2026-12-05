package server

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/Autumn-27/artex/db"
)

// setTaskExecutionMode — PATCH /api/tasks/{id}/execution-mode. Flips a task
// between internal / external / hybrid worker execution (Part D). This is the
// dashboard counterpart of the set_task_execution_mode MCP tool: the change
// persists and updates the in-memory task, taking effect for intents claimed
// after it; any internal worker already running finishes its current intent.
func (s *Server) setTaskExecutionMode(w http.ResponseWriter, r *http.Request) {
	t, ok := s.m.Task(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "task not found")
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, "bad json: "+err.Error())
		return
	}
	mode := strings.TrimSpace(req.Mode)
	if !db.ValidExecutionMode(mode) {
		writeErr(w, 400, "invalid mode (want internal|external|hybrid)")
		return
	}
	taskID, err := strconv.ParseInt(t.ID, 10, 64)
	if err != nil {
		writeErr(w, 400, "bad task id")
		return
	}
	if err := s.m.PG().SetTaskExecutionMode(taskID, mode); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	t.setExecMode(mode)
	log.Printf("[task] execution mode for task #%s set to %s", t.ID, mode)
	writeJSON(w, 200, map[string]any{"id": t.ID, "execution_mode": mode})
}
