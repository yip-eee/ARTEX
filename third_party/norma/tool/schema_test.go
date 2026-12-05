package tool

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestValidateInputRequiredNativeStringSlice: a schema built directly in Go code
// (every ARTEX tool helper's required list, e.g. agent.obj in ARTEX) stores
// "required" as a native []string, not the []any a decoded JSON schema would
// hold. ValidateInput must enforce it either way — a regression here silently
// disables required-field checking for every such tool (ARTEX-side bug: an
// MCP report_finding call missing vulnclass/severity/summary created an empty,
// unusable finding because this case was not handled).
func TestValidateInputRequiredNativeStringSlice(t *testing.T) {
	schema := map[string]any{
		"type":       "object",
		"properties": map[string]any{"name": map[string]any{"type": "string"}},
		"required":   []string{"name"}, // native Go slice, not []any
	}
	if err := ValidateInput(schema, json.RawMessage(`{}`)); err == nil || !strings.Contains(err.Error(), "name") {
		t.Fatalf("missing required field: err = %v, want an error naming %q", err, "name")
	}
	if err := ValidateInput(schema, json.RawMessage(`{"name":"ok"}`)); err != nil {
		t.Fatalf("present required field: unexpected error %v", err)
	}
}

// TestValidateInputRequiredJSONStringSlice: the []any form (as produced by
// json.Unmarshal into map[string]any) still works after the native-[]string fix.
func TestValidateInputRequiredJSONStringSlice(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal([]byte(`{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}`), &schema); err != nil {
		t.Fatal(err)
	}
	if err := ValidateInput(schema, json.RawMessage(`{}`)); err == nil {
		t.Fatal("missing required field: want an error")
	}
	if err := ValidateInput(schema, json.RawMessage(`{"name":"ok"}`)); err != nil {
		t.Fatalf("present required field: unexpected error %v", err)
	}
}
