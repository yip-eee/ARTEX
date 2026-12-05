package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Autumn-27/norma/llm"
	"github.com/Autumn-27/norma/permission"
	actool "github.com/Autumn-27/norma/tool"
)

func fakeTool(name, desc string, run func(json.RawMessage) (actool.Result, error)) actool.CoreTool {
	return actool.Build(actool.Spec{
		Name:        name,
		Description: desc,
		Schema:      map[string]any{"type": "object", "properties": map[string]any{}},
		ReadOnly:    func(json.RawMessage) bool { return true },
		Concurrent:  func(json.RawMessage) bool { return true },
		Permissions: func(context.Context, json.RawMessage, permission.Context) permission.Decision {
			return permission.Allowed()
		},
		Run: func(_ context.Context, in json.RawMessage, _ *actool.ToolContext) (actool.Result, error) {
			return run(in)
		},
	})
}

func dispatch(t *testing.T, reg *mcpToolRegistry, method string, id string, params any) mcpResponse {
	t.Helper()
	var raw json.RawMessage
	if params != nil {
		b, _ := json.Marshal(params)
		raw = b
	}
	var idRaw json.RawMessage
	if id != "" {
		idRaw = json.RawMessage(id)
	}
	resp, write := mcpDispatch(context.Background(), reg, mcpRequest{JSONRPC: "2.0", ID: idRaw, Method: method, Params: raw})
	if id != "" && !write {
		t.Fatalf("expected a response for a request with id, got none")
	}
	return resp
}

func TestMCPDispatchInitializeAndList(t *testing.T) {
	reg := newMCPToolRegistry([]actool.CoreTool{
		fakeTool("list_tasks", "list tasks", func(json.RawMessage) (actool.Result, error) {
			return actool.Result{Content: []llm.ContentBlock{llm.TextBlock("[]")}}, nil
		}),
		fakeTool("spawn_task", "spawn a task", func(json.RawMessage) (actool.Result, error) {
			return actool.Result{}, nil
		}),
	})

	init := dispatch(t, reg, "initialize", "1", map[string]any{"protocolVersion": "2025-06-18"})
	if init.Error != nil {
		t.Fatalf("initialize error: %+v", init.Error)
	}
	res := init.Result.(map[string]any)
	if res["protocolVersion"] != "2025-06-18" {
		t.Fatalf("protocolVersion=%v", res["protocolVersion"])
	}

	list := dispatch(t, reg, "tools/list", "2", nil)
	tools := list.Result.(map[string]any)["tools"].([]mcpToolInfo)
	if len(tools) != 2 || tools[0].Name != "list_tasks" || tools[1].Name != "spawn_task" {
		t.Fatalf("tools/list wrong: %+v", tools)
	}
	if tools[0].InputSchema == nil {
		t.Fatalf("tool schema missing")
	}
}

func TestMCPDispatchToolCall(t *testing.T) {
	var gotArgs string
	reg := newMCPToolRegistry([]actool.CoreTool{
		fakeTool("list_tasks", "list tasks", func(in json.RawMessage) (actool.Result, error) {
			gotArgs = string(in)
			return actool.Result{Content: []llm.ContentBlock{llm.TextBlock("task-1")}}, nil
		}),
	})
	resp := dispatch(t, reg, "tools/call", "3", map[string]any{"name": "list_tasks", "arguments": map[string]any{"q": "x"}})
	if resp.Error != nil {
		t.Fatalf("tools/call error: %+v", resp.Error)
	}
	r := resp.Result.(map[string]any)
	if r["isError"] != false {
		t.Fatalf("isError=%v", r["isError"])
	}
	content := r["content"].([]map[string]any)
	if content[0]["text"] != "task-1" {
		t.Fatalf("content=%v", content)
	}
	if gotArgs != `{"q":"x"}` {
		t.Fatalf("args forwarded=%q", gotArgs)
	}
}

func TestMCPDispatchUnknownToolAndMethod(t *testing.T) {
	reg := newMCPToolRegistry(nil)
	if r := dispatch(t, reg, "tools/call", "4", map[string]any{"name": "nope"}); r.Error == nil || r.Error.Code != mcpErrInvalidParams {
		t.Fatalf("unknown tool should be invalid params, got %+v", r.Error)
	}
	if r := dispatch(t, reg, "frobnicate", "5", nil); r.Error == nil || r.Error.Code != mcpErrMethodNotFound {
		t.Fatalf("unknown method should be method-not-found, got %+v", r.Error)
	}
}

func TestMCPNotificationGetsNoResponse(t *testing.T) {
	reg := newMCPToolRegistry(nil)
	_, write := mcpDispatch(context.Background(), reg, mcpRequest{JSONRPC: "2.0", Method: "notifications/initialized"})
	if write {
		t.Fatalf("notifications/initialized must not produce a response")
	}
}

// requiredFieldTool builds a tool requiring "name", recording whether its Run was
// reached, so the test below can tell "rejected before Run" from "Run saw it".
func requiredFieldTool(raw bool, called *bool) actool.CoreTool {
	return actool.Build(actool.Spec{
		Name:        "needs_name",
		Description: "needs a name",
		Schema:      map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}}, "required": []string{"name"}},
		RawInput:    raw,
		ReadOnly:    func(json.RawMessage) bool { return true },
		Concurrent:  func(json.RawMessage) bool { return true },
		Permissions: func(context.Context, json.RawMessage, permission.Context) permission.Decision {
			return permission.Allowed()
		},
		Run: func(context.Context, json.RawMessage, *actool.ToolContext) (actool.Result, error) {
			*called = true
			return actool.Text("ok"), nil
		},
	})
}

// TestMCPToolsCallValidatesRequiredFields: tools/call rejects a call missing a
// required property before Run ever sees it — the harness's own schema check,
// applied to the MCP transport too (report_finding's real bug: an external
// executor call omitting severity/summary/vulnclass reached Run and created an
// empty finding). A tool declaring RawInput opts out, matching the harness.
func TestMCPToolsCallValidatesRequiredFields(t *testing.T) {
	var called bool
	reg := newMCPToolRegistry([]actool.CoreTool{requiredFieldTool(false, &called)})

	resp := dispatch(t, reg, "tools/call", "1", map[string]any{"name": "needs_name", "arguments": map[string]any{}})
	if called {
		t.Fatal("Run was reached despite the missing required field")
	}
	res, _ := resp.Result.(map[string]any)
	if res["isError"] != true || !strings.Contains(fmt.Sprint(res["content"]), "invalid tool input") {
		t.Fatalf("result = %+v, want an isError result naming invalid tool input", res)
	}

	called = false
	resp = dispatch(t, reg, "tools/call", "2", map[string]any{"name": "needs_name", "arguments": map[string]any{"name": "ok"}})
	if !called {
		t.Fatal("Run was not reached for a valid call")
	}
	if res, _ := resp.Result.(map[string]any); res["isError"] == true {
		t.Fatalf("valid call rejected: %+v", res)
	}
}

// TestMCPToolsCallRawInputOptsOutOfValidation: a RawInput tool parses its own
// arguments and is never schema-checked here, matching the harness's opt-out.
func TestMCPToolsCallRawInputOptsOutOfValidation(t *testing.T) {
	var called bool
	reg := newMCPToolRegistry([]actool.CoreTool{requiredFieldTool(true, &called)})

	resp := dispatch(t, reg, "tools/call", "1", map[string]any{"name": "needs_name", "arguments": map[string]any{}})
	if !called {
		t.Fatal("RawInput tool's Run was not reached; schema validation should have been skipped")
	}
	if res, _ := resp.Result.(map[string]any); res["isError"] == true {
		t.Fatalf("RawInput call rejected despite the opt-out: %+v", res)
	}
}
