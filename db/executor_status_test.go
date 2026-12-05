package db

import (
	"testing"
	"time"
)

// TestExecutorQueuesCountsWaitingLeasedExpired: an external task's intents are
// bucketed into waiting (open), leased (claimed, lease live) and expired (claimed,
// lease passed); an internal task never appears.
func TestExecutorQueuesCountsWaitingLeasedExpired(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()

	ext, err := d.CreateTaskWithOptions("exec-queue-ext", "goal", TaskCreateOptions{ExecutionMode: ExecutionModeExternal})
	if err != nil {
		t.Fatal(err)
	}
	defer d.DeleteTask(ext.ID)
	internal, err := d.CreateTaskWithOptions("exec-queue-int", "goal", TaskCreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer d.DeleteTask(internal.ID)

	s := d.Exploration(ext.ExplorationID)
	for i := 0; i < 3; i++ {
		if _, err := s.AddIntent(map[string]any{"summary": "work"}, 5, nil, "planner"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Exploration(internal.ExplorationID).AddIntent(map[string]any{"summary": "x"}, 5, nil, "planner"); err != nil {
		t.Fatal(err)
	}
	// Claim two: one keeps a live lease, one has its lease forced into the past.
	fr, err := s.ReadyFrontier(10)
	if err != nil || len(fr) != 3 {
		t.Fatalf("frontier=%d err=%v", len(fr), err)
	}
	if tok, err := s.ClaimExternalIntentToken(fr[0].ID, "cc", time.Hour); err != nil || tok == "" {
		t.Fatalf("claim live: %q %v", tok, err)
	}
	if tok, err := s.ClaimExternalIntentToken(fr[1].ID, "cc", time.Hour); err != nil || tok == "" {
		t.Fatalf("claim stale: %q %v", tok, err)
	}
	if _, err := d.Exec(`UPDATE exploration_nodes SET payload=jsonb_set(payload,'{external_lease_until}','1') WHERE id=$1`, fr[1].ID); err != nil {
		t.Fatal(err)
	}

	qs, err := d.ExecutorQueues()
	if err != nil {
		t.Fatal(err)
	}
	var got *ExecutorTaskQueue
	for i := range qs {
		if qs[i].TaskID == internal.ID {
			t.Fatal("internal task must not appear in executor queues")
		}
		if qs[i].TaskID == ext.ID {
			got = &qs[i]
		}
	}
	if got == nil {
		t.Fatal("external task missing from executor queues")
	}
	if got.Waiting != 1 || got.Leased != 1 || got.Expired != 1 {
		t.Fatalf("waiting/leased/expired = %d/%d/%d, want 1/1/1", got.Waiting, got.Leased, got.Expired)
	}
}
