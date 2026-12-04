package agent

import "testing"

func TestTrimWorkerAwarenessLists(t *testing.T) {
	mk := func(n int) []map[string]any {
		out := make([]map[string]any, n)
		for i := range out {
			out[i] = map[string]any{"id": i}
		}
		return out
	}
	data := map[string]any{
		"goals":        mk(40),
		"hints":        mk(30),
		"finding_list": mk(20),
		"recent_facts": mk(25),
		"frontier_open": 99, // non-list key must be untouched
	}
	trimWorkerAwarenessLists(data)
	for k, want := range map[string]int{"goals": 20, "hints": 15, "finding_list": 8, "recent_facts": 12} {
		if got := len(data[k].([]map[string]any)); got != want {
			t.Fatalf("%s len=%d want %d", k, got, want)
		}
	}
	if data["goals_omitted"].(int) != 20 || data["hints_omitted"].(int) != 15 {
		t.Fatalf("omitted counters wrong: %v %v", data["goals_omitted"], data["hints_omitted"])
	}
	if data["frontier_open"].(int) != 99 {
		t.Fatalf("non-list key must be untouched")
	}
	// Under-cap lists are left alone with no _omitted key.
	small := map[string]any{"goals": mk(3)}
	trimWorkerAwarenessLists(small)
	if len(small["goals"].([]map[string]any)) != 3 {
		t.Fatalf("under-cap goals should be untouched")
	}
	if _, ok := small["goals_omitted"]; ok {
		t.Fatalf("no _omitted for under-cap list")
	}
}
