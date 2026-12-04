package db

import (
	"testing"
	"time"
)

// newExternalTestStore spins up a throwaway exploration and returns its store
// plus a cleanup. Mirrors the pattern in intent_schedule_test.go.
func newExternalTestStore(t *testing.T) (*ExplorationStore, func()) {
	t.Helper()
	d, err := Open(testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	exp, err := d.CreateExploration("external-intent regression", "")
	if err != nil {
		d.Close()
		t.Fatal(err)
	}
	return d.Exploration(exp), func() {
		d.Exec(`DELETE FROM explorations WHERE id=$1`, exp)
		d.Close()
	}
}

// TestReadyFrontierSplitByExecutor: ReadyExternalFrontier returns only
// executor=external intents; ReadyInternalFrontier returns only the rest.
func TestReadyFrontierSplitByExecutor(t *testing.T) {
	s, done := newExternalTestStore(t)
	defer done()

	ext, err := s.AddIntent(map[string]any{"summary": "external work", "executor": "external"}, 10, nil, "planner")
	if err != nil {
		t.Fatal(err)
	}
	intl, err := s.AddIntent(map[string]any{"summary": "internal work"}, 10, nil, "planner")
	if err != nil {
		t.Fatal(err)
	}

	extFr, err := s.ReadyExternalFrontier(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(extFr) != 1 || extFr[0].ID != ext {
		t.Fatalf("external frontier = %v, want [%d]", nodeIDs(extFr), ext)
	}
	intFr, err := s.ReadyInternalFrontier(20)
	if err != nil {
		t.Fatal(err)
	}
	if len(intFr) != 1 || intFr[0].ID != intl {
		t.Fatalf("internal frontier = %v, want [%d]", nodeIDs(intFr), intl)
	}
}

// TestClaimExternalIntentTokenClaimsAndLeases: an external claim moves the intent
// to running with a token, and a second external claim of the same intent fails.
func TestClaimExternalIntentTokenClaimsAndLeases(t *testing.T) {
	s, done := newExternalTestStore(t)
	defer done()

	id, err := s.AddIntent(map[string]any{"summary": "pull me", "executor": "external"}, 5, nil, "planner")
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.ClaimExternalIntentToken(id, "claude-code", time.Hour)
	if err != nil || token == "" {
		t.Fatalf("claim failed: token=%q err=%v", token, err)
	}
	// Second claim of the same (now running) intent must return "".
	if tok2, err := s.ClaimExternalIntentToken(id, "claude-code", time.Hour); err != nil || tok2 != "" {
		t.Fatalf("double claim: tok2=%q err=%v (want empty)", tok2, err)
	}
	// Completing with the token settles it to done.
	if err := s.SettleIntentClaim(id, token, "done"); err != nil {
		t.Fatalf("settle: %v", err)
	}
	n, err := s.GetNode(id)
	if err != nil {
		t.Fatal(err)
	}
	if n.State != "done" {
		t.Fatalf("state = %q, want done", n.State)
	}
}

// TestRenewExternalLeaseFencesForeignToken: renew succeeds for the holder's token
// and fails for a wrong token.
func TestRenewExternalLeaseFencesForeignToken(t *testing.T) {
	s, done := newExternalTestStore(t)
	defer done()

	id, err := s.AddIntent(map[string]any{"summary": "renew me", "executor": "external"}, 5, nil, "planner")
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.ClaimExternalIntentToken(id, "claude-code", time.Hour)
	if err != nil || token == "" {
		t.Fatalf("claim failed: %v", err)
	}
	if err := s.RenewExternalLease(id, token, time.Hour); err != nil {
		t.Fatalf("renew with holder token failed: %v", err)
	}
	if err := s.RenewExternalLease(id, "not-the-token", time.Hour); err == nil {
		t.Fatal("renew with wrong token succeeded; want ErrIntentClaimLost")
	}
}

// TestResetRunningIntentsHonorsExternalLease: the stale-claim sweep leaves an
// external claim alone while its lease is unexpired, and reopens it once the
// lease has passed.
func TestResetRunningIntentsHonorsExternalLease(t *testing.T) {
	s, done := newExternalTestStore(t)
	defer done()

	// A live external claim (long lease) must survive the sweep even though an
	// external executor does not heartbeat on the internal cadence.
	live, err := s.AddIntent(map[string]any{"summary": "held", "executor": "external"}, 5, nil, "planner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimExternalIntentToken(live, "claude-code", time.Hour); err != nil {
		t.Fatal(err)
	}
	// Make the heartbeat look stale so only the external-lease guard protects it.
	if _, err := s.db.Exec(`UPDATE exploration_nodes SET last_heartbeat_at=now() - INTERVAL '10 minutes' WHERE id=$1`, live); err != nil {
		t.Fatal(err)
	}

	// An abandoned external claim: lease already in the past, stale heartbeat.
	stale, err := s.AddIntent(map[string]any{"summary": "abandoned", "executor": "external"}, 5, nil, "planner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimExternalIntentToken(stale, "claude-code", time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE exploration_nodes
 SET last_heartbeat_at=now() - INTERVAL '10 minutes',
     payload = jsonb_set(payload,'{external_lease_until}', to_jsonb((extract(epoch FROM now())::bigint - 60)))
 WHERE id=$1`, stale); err != nil {
		t.Fatal(err)
	}

	// A plain internal claim (no external lease at all) with a stale heartbeat
	// must still be reopened — the external-lease guard must not change internal
	// behaviour (regression: NOT NULL is NULL, which silently excluded the row).
	internal, err := s.AddIntent(map[string]any{"summary": "internal"}, 5, nil, "planner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimIntentToken(internal, "worker"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE exploration_nodes SET last_heartbeat_at=now() - INTERVAL '10 minutes' WHERE id=$1`, internal); err != nil {
		t.Fatal(err)
	}

	n, err := s.ResetRunningIntents()
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("reset reopened %d intents, want 2 (the abandoned external + the internal one)", n)
	}
	if ln, _ := s.GetNode(live); ln.State != "running" {
		t.Fatalf("live external claim was reopened: state=%q", ln.State)
	}
	if sn, _ := s.GetNode(stale); sn.State != "open" {
		t.Fatalf("abandoned external claim not reopened: state=%q", sn.State)
	}
	if in, _ := s.GetNode(internal); in.State != "open" {
		t.Fatalf("stale internal claim not reopened: state=%q", in.State)
	}
}

// TestTaskExecutionModeRoundTrip: create defaults to internal, an explicit mode
// round-trips, the setter changes it, and an invalid mode is rejected.
func TestTaskExecutionModeRoundTrip(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	// Default: no mode given → internal.
	def, err := d.CreateTaskWithOptions("default-mode", "goal", TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Exec(`DELETE FROM explorations WHERE id=$1`, def.ExplorationID)
	if got, _ := d.GetTask(def.ID); got.ExecutionMode != ExecutionModeInternal {
		t.Fatalf("default execution_mode = %q, want internal", got.ExecutionMode)
	}

	// Explicit external at creation round-trips.
	ext, err := d.CreateTaskWithOptions("external-mode", "goal", TaskCreateOptions{ExecutionMode: ExecutionModeExternal})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Exec(`DELETE FROM explorations WHERE id=$1`, ext.ExplorationID)
	if got, _ := d.GetTask(ext.ID); got.ExecutionMode != ExecutionModeExternal {
		t.Fatalf("created execution_mode = %q, want external", got.ExecutionMode)
	}

	// Setter changes it; reload confirms.
	if err := d.SetTaskExecutionMode(ext.ID, ExecutionModeHybrid); err != nil {
		t.Fatalf("set hybrid: %v", err)
	}
	if got, _ := d.GetTask(ext.ID); got.ExecutionMode != ExecutionModeHybrid {
		t.Fatalf("after set execution_mode = %q, want hybrid", got.ExecutionMode)
	}

	// Invalid mode is rejected at create and at set.
	if _, err := d.CreateTaskWithOptions("bad", "goal", TaskCreateOptions{ExecutionMode: "sideways"}); err == nil {
		t.Fatal("create accepted invalid execution_mode")
	}
	if err := d.SetTaskExecutionMode(ext.ID, "sideways"); err == nil {
		t.Fatal("set accepted invalid execution_mode")
	}
}

func nodeIDs(ns []*Node) []int64 {
	out := make([]int64, len(ns))
	for i, n := range ns {
		out[i] = n.ID
	}
	return out
}
