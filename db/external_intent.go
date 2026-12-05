package db

import (
	"fmt"
	"time"
)

// Part D (hybrid execution): the external-executor intent queue and lease.
//
// An "external" intent is one a user-run Claude Code session pulls, performs the
// actual recon/exploit work for with its own tools, and settles — instead of an
// internal ARTEX worker running it. The queue and the lease reuse the exact
// open→running→terminal state machine and the unclaim-token fence that internal
// workers use (ClaimIntentToken / SettleIntentClaim), so nothing about the graph
// or completion logic forks. The only additions are:
//
//   - which ready intents belong to the external executor vs. the internal pool
//     (ReadyExternalFrontier / ReadyInternalFrontier),
//   - a claim that stamps a long lease deadline in the payload
//     (ClaimExternalIntentToken), because an external executor does real,
//     minutes-long work between pull and complete and cannot heartbeat on the
//     internal 15s cadence, and
//   - a renew the write tools call so an actively-working executor keeps its lease
//     (RenewExternalLease).
//
// Abandonment is handled for free: ResetRunningIntents (already swept
// periodically by the engine) reopens a stale 'running' intent, and the guard
// added there leaves an external claim alone only while its lease is unexpired —
// once the lease passes, the same sweep reopens it for another pull or an
// internal worker.

// DefaultExternalLeaseTTL is how long an external-executor claim is held before
// it is considered abandoned and reclaimable. It is far longer than the internal
// IntentClaimTTL (90s) because the external executor is a human-driven Claude
// Code session doing real work, not a tight heartbeat loop; each write renews it.
const DefaultExternalLeaseTTL = 30 * time.Minute

// externalExecutorTag is the payload value marking an intent for the external
// executor (used in hybrid mode; in external mode every intent is external and
// needs no tag).
const externalExecutorTag = "external"

// readyFrontierWhere is the shared predicate for a claimable ("ready") open
// intent, factored so the external/internal split queries stay in lockstep with
// ReadyFrontier.
const readyFrontierWhere = `exploration_id=$1 AND kind='intent' AND state='open' AND ` + intentReadySQL

// ReadyExternalFrontier returns ready open intents tagged for the external
// executor (payload executor='external'), newest-priority first. Used in hybrid
// mode; in external mode the whole ReadyFrontier is external, so callers use that.
func (s *ExplorationStore) ReadyExternalFrontier(limit int) ([]*Node, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT `+nodeCols+` FROM exploration_nodes
 WHERE `+readyFrontierWhere+` AND payload->>'executor'=$3
 ORDER BY priority DESC,id ASC LIMIT $2`, s.expID, limit, externalExecutorTag)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanNodes(rows)
}

// ReadyInternalFrontier returns ready open intents NOT tagged for the external
// executor, so internal workers in hybrid mode skip the externally-queued ones.
// (`IS DISTINCT FROM` treats a missing/null executor tag as internal.)
func (s *ExplorationStore) ReadyInternalFrontier(limit int) ([]*Node, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT `+nodeCols+` FROM exploration_nodes
 WHERE `+readyFrontierWhere+` AND (payload->>'executor' IS DISTINCT FROM $3)
 ORDER BY priority DESC,id ASC LIMIT $2`, s.expID, limit, externalExecutorTag)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanNodes(rows)
}

// leaseSeconds normalizes a lease duration to a positive whole number of seconds,
// falling back to DefaultExternalLeaseTTL.
func leaseSeconds(lease time.Duration) int64 {
	sec := int64(lease / time.Second)
	if sec <= 0 {
		sec = int64(DefaultExternalLeaseTTL / time.Second)
	}
	return sec
}

// ClaimExternalIntentToken claims an open, ready intent for an external executor:
// it moves it to running with a fresh unclaim token (exactly like
// ClaimIntentToken) and additionally stamps external_lease_until (an epoch) into
// the payload so the stale-claim sweep protects it for the lease window. Returns
// "" when the intent was not claimable (already taken / not ready / gone).
func (s *ExplorationStore) ClaimExternalIntentToken(id int64, owner string, lease time.Duration) (string, error) {
	token, err := newUnclaimToken()
	if err != nil {
		return "", err
	}
	res, err := s.db.Exec(`UPDATE exploration_nodes
 SET state='running', owner=$1, unclaim_token=$4, last_heartbeat_at=now(),
     payload = jsonb_set(COALESCE(payload,'{}'::jsonb), '{external_lease_until}', to_jsonb((extract(epoch FROM now())::bigint + $5)))
 WHERE id=$2 AND exploration_id=$3 AND kind='intent' AND state='open' AND `+intentReadySQL,
		owner, id, s.expID, token, leaseSeconds(lease))
	if err != nil {
		return "", err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return "", nil
	}
	return token, nil
}

// RenewExternalLease validates that token still holds the running external claim
// and pushes external_lease_until forward by lease. Returns ErrIntentClaimLost
// when the claim is no longer the caller's (taken over, settled, or reopened), so
// a write tool can reject a write for an intent this session no longer holds.
func (s *ExplorationStore) RenewExternalLease(id int64, token string, lease time.Duration) error {
	res, err := s.db.Exec(`UPDATE exploration_nodes
 SET last_heartbeat_at=now(),
     payload = jsonb_set(COALESCE(payload,'{}'::jsonb), '{external_lease_until}', to_jsonb((extract(epoch FROM now())::bigint + $4)))
 WHERE id=$1 AND exploration_id=$2 AND kind='intent' AND state='running' AND unclaim_token=$3`,
		id, s.expID, token, leaseSeconds(lease))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("%w: external lease for intent %d rejected", ErrIntentClaimLost, id)
	}
	return nil
}
