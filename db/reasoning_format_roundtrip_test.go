package db

import "testing"

// TestProfileReasoningFormatRoundTrip pins that the reasoning_format column is
// persisted by SaveProfile (both INSERT and UPDATE) and read back by scanProfile.
func TestProfileReasoningFormatRoundTrip(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()

	// INSERT path
	pid, err := d.SaveProfile(&LLMProfile{Name: "t-rf", Format: "openai", Model: "gpt-x", APIKey: "k", ReasoningFormat: "parsed"})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Exec(`DELETE FROM llm_profiles WHERE id=$1`, pid)

	got, err := d.ProfileByID(pid)
	if err != nil || got == nil {
		t.Fatalf("ProfileByID: %v", err)
	}
	if got.ReasoningFormat != "parsed" {
		t.Fatalf("after insert reasoning_format=%q, want parsed", got.ReasoningFormat)
	}

	// UPDATE path (api_key blank keeps key, exercises the keyless UPDATE)
	got.ReasoningFormat = "hidden"
	got.APIKey = ""
	if _, err := d.SaveProfile(got); err != nil {
		t.Fatal(err)
	}
	again, err := d.ProfileByID(pid)
	if err != nil || again == nil {
		t.Fatalf("ProfileByID after update: %v", err)
	}
	if again.ReasoningFormat != "hidden" {
		t.Fatalf("after update reasoning_format=%q, want hidden", again.ReasoningFormat)
	}

	// UPDATE path with key set (exercises the other UPDATE statement)
	again.ReasoningFormat = "raw"
	again.APIKey = "k2"
	if _, err := d.SaveProfile(again); err != nil {
		t.Fatal(err)
	}
	last, _ := d.ProfileByID(pid)
	if last == nil || last.ReasoningFormat != "raw" {
		t.Fatalf("after keyed update reasoning_format=%q, want raw", last.ReasoningFormat)
	}
}
