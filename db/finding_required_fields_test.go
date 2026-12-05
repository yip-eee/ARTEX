package db

import "testing"

// TestRecordFindingRejectsBlankRequiredFields: RecordFinding refuses a finding
// missing severity or summary instead of creating an empty, orphaned node (the
// gap an MCP tools/call caller could hit because that transport skips
// tool-schema required-field validation; see mcpDispatch in server/mcpserver.go).
// vulnclass is intentionally NOT enforced here — legacy findings predating that
// field, and legacy-archive test fixtures, still omit it.
func TestRecordFindingRejectsBlankRequiredFields(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()
	tk, err := d.CreateTask("finding required fields", "goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer d.DeleteTask(tk.ID)
	es := d.Exploration(tk.ExplorationID)

	cases := []RecordFindingInput{
		{TaskID: tk.ID, VulnClass: "idor", Summary: "no severity", Worker: "test"},
		{TaskID: tk.ID, VulnClass: "idor", Severity: "high", Worker: "test"}, // no summary
		{TaskID: tk.ID, VulnClass: "idor", Severity: "  ", Summary: "blank severity", Worker: "test"},
	}
	for i, in := range cases {
		if rec, err := es.RecordFinding(t.Context(), in); err == nil {
			d.DeleteFinding(rec.FindingID)
			t.Fatalf("case %d: RecordFinding succeeded with a missing/blank required field, want an error", i)
		}
	}

	// vulnclass may legitimately be omitted (legacy findings).
	rec, err := es.RecordFinding(t.Context(), RecordFindingInput{
		TaskID: tk.ID, Severity: "high", Summary: "no vulnclass, still valid", Worker: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	d.DeleteFinding(rec.FindingID)

	// A fully populated call still works.
	rec, err = es.RecordFinding(t.Context(), RecordFindingInput{
		TaskID: tk.ID, VulnClass: "idor", Severity: "high", Summary: "complete", Worker: "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	d.DeleteFinding(rec.FindingID)
}
