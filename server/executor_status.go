package server

import (
	"net/http"
	"time"

	"github.com/Autumn-27/artex/db"
)

// executorConnectedWindow is how recently an API token must have been used for
// the dashboard to call the Claude Code executor "connected".
const executorConnectedWindow = 2 * time.Minute

// executorStatus — GET /api/executor/status. Feeds the dashboard's Executor
// page: whether a connector has been active recently and the external-executor
// queue of every unfinished external/hybrid task.
func (s *Server) executorStatus(w http.ResponseWriter, _ *http.Request) {
	pg := s.pg(w)
	if pg == nil {
		return
	}
	queues, err := pg.ExecutorQueues()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	last, err := pg.LastConnectorActivity()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	hb, err := pg.LastExternalExecutorHeartbeat()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// A session-JWT-authenticated external run never touches api_tokens, so
	// take whichever signal is more recent: an API-token verify or an actual
	// lease heartbeat from claimed/renewed external work.
	if hb != nil && (last == nil || hb.After(*last)) {
		last = hb
	}
	var waiting, leased, expired int
	for _, q := range queues {
		waiting += q.Waiting
		leased += q.Leased
		expired += q.Expired
	}
	if queues == nil {
		queues = []db.ExecutorTaskQueue{}
	}
	resp := map[string]any{
		"connected": last != nil && time.Since(*last) < executorConnectedWindow,
		"queues":    queues,
		"waiting":   waiting,
		"leased":    leased,
		"expired":   expired,
	}
	if last != nil {
		resp["last_activity"] = last.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, resp)
}
