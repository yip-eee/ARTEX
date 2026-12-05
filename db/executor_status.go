package db

import "time"

// ExecutorTaskQueue is one external/hybrid task's external-executor queue, for
// the dashboard's Executor page.
type ExecutorTaskQueue struct {
	TaskID  int64  `json:"task_id"`
	Name    string `json:"name"`
	Mode    string `json:"mode"`
	Waiting int    `json:"waiting"` // ready open intents the executor can pull
	Leased  int    `json:"leased"`  // pulled and within their lease
	Expired int    `json:"expired"` // lease passed; the sweep reopens these for another pull
}

// ExecutorQueues returns the external-executor queue for every unfinished task
// in external or hybrid mode. In external mode every intent is the executor's;
// in hybrid only those tagged payload executor='external'.
func (d *DB) ExecutorQueues() ([]ExecutorTaskQueue, error) {
	rows, err := d.Query(`
SELECT t.id, t.name, t.execution_mode,
  COUNT(*) FILTER (WHERE n.state='open' AND ` + intentReadySQL + `),
  COUNT(*) FILTER (WHERE n.state='running'
    AND COALESCE(jsonb_typeof(n.payload->'external_lease_until')='number'
                 AND n.payload->'external_lease_until' > to_jsonb(extract(epoch FROM now())), false)),
  COUNT(*) FILTER (WHERE n.state='running'
    AND NOT COALESCE(jsonb_typeof(n.payload->'external_lease_until')='number'
                 AND n.payload->'external_lease_until' > to_jsonb(extract(epoch FROM now())), false)
    AND n.payload ? 'external_lease_until')
FROM tasks t
LEFT JOIN exploration_nodes n
  ON n.exploration_id=t.exploration_id AND n.kind='intent'
 AND (t.execution_mode='external' OR n.payload->>'executor'=$1)
WHERE t.execution_mode IN ('external','hybrid')
  AND t.status NOT IN ('done','failed','timeout') AND t.deleted_at IS NULL
GROUP BY t.id, t.name, t.execution_mode
ORDER BY t.id DESC`, externalExecutorTag)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ExecutorTaskQueue
	for rows.Next() {
		var q ExecutorTaskQueue
		if err := rows.Scan(&q.TaskID, &q.Name, &q.Mode, &q.Waiting, &q.Leased, &q.Expired); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// LastConnectorActivity is the most recent use of any live (non-revoked) MCP
// API token, or nil if none has been used. The dashboard reads it as "the
// executor connected recently". Session-JWT connectors do not register here.
func (d *DB) LastConnectorActivity() (*time.Time, error) {
	var t *time.Time
	err := d.QueryRow(`SELECT MAX(last_used_at) FROM api_tokens WHERE revoked_at IS NULL`).Scan(&t)
	return t, err
}
