package server

import (
	"context"
	"encoding/json"
	"net/http"

	actool "github.com/Autumn-27/norma/tool"
	"github.com/Autumn-27/artex/server/perm"
)

// mcpProtocolVersion is the MCP protocol revision this server advertises. Claude
// Code (the intended client) negotiates; we echo the client's version when it
// sends one it understands, else offer this.
const mcpProtocolVersion = "2025-06-18"

// Inbound MCP server: ARTEX exposes its orchestration tools over MCP JSON-RPC so
// a user-run Claude Code session connects and drives the platform (spawn tasks,
// read the graph, steer the planner) with its own Pro plan — the ToS-compliant
// way to put Claude on the operator layer. The wire shape mirrors the MCP client
// ARTEX already speaks in mcphttp (JSON-RPC 2.0: initialize / tools/list /
// tools/call). The route sits behind the same bearer auth as the rest of /api.

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"` // absent on notifications
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type mcpResponse struct {
	JSONRPC string      `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any         `json:"result,omitempty"`
	Error   *mcpError   `json:"error,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// JSON-RPC 2.0 error codes used here.
const (
	mcpErrParse          = -32700
	mcpErrInvalidRequest = -32600
	mcpErrMethodNotFound = -32601
	mcpErrInvalidParams  = -32602
	mcpErrInternal       = -32603
)

type mcpToolInfo struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// mcpToolRegistry indexes the exposed tools by name while keeping a stable
// listing order.
type mcpToolRegistry struct {
	order  []actool.CoreTool
	byName map[string]actool.CoreTool
}

func newMCPToolRegistry(tools []actool.CoreTool) *mcpToolRegistry {
	r := &mcpToolRegistry{order: tools, byName: make(map[string]actool.CoreTool, len(tools))}
	for _, t := range tools {
		r.byName[t.Name()] = t
	}
	return r
}

func (r *mcpToolRegistry) list() []mcpToolInfo {
	out := make([]mcpToolInfo, 0, len(r.order))
	for _, t := range r.order {
		out = append(out, mcpToolInfo{Name: t.Name(), Description: t.Description(), InputSchema: t.InputSchema()})
	}
	return out
}

// mcpDispatch handles one JSON-RPC request against the tool registry and returns
// the response plus whether a response should be written at all (notifications
// get none). It is pure (no HTTP, no auth, no Server state beyond the tools), so
// it is unit-testable in isolation.
func mcpDispatch(ctx context.Context, reg *mcpToolRegistry, req mcpRequest) (resp mcpResponse, write bool) {
	resp = mcpResponse{JSONRPC: "2.0", ID: req.ID}
	isNotification := len(req.ID) == 0

	switch req.Method {
	case "initialize":
		pv := mcpProtocolVersion
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && json.Unmarshal(req.Params, &p) == nil && p.ProtocolVersion != "" {
			pv = p.ProtocolVersion // echo the client's negotiated version
		}
		resp.Result = map[string]any{
			"protocolVersion": pv,
			"serverInfo":      map[string]any{"name": "artex", "version": "1"},
			"capabilities":    map[string]any{"tools": map[string]any{}},
		}
		return resp, !isNotification

	case "notifications/initialized", "notifications/cancelled":
		return resp, false // notifications: no response

	case "ping":
		resp.Result = map[string]any{}
		return resp, !isNotification

	case "tools/list":
		resp.Result = map[string]any{"tools": reg.list()}
		return resp, !isNotification

	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if len(req.Params) == 0 || json.Unmarshal(req.Params, &p) != nil || p.Name == "" {
			resp.Error = &mcpError{Code: mcpErrInvalidParams, Message: "tools/call requires a name and arguments"}
			return resp, !isNotification
		}
		tool, ok := reg.byName[p.Name]
		if !ok {
			resp.Error = &mcpError{Code: mcpErrInvalidParams, Message: "unknown tool: " + p.Name}
			return resp, !isNotification
		}
		args := p.Arguments
		if len(args) == 0 {
			args = json.RawMessage("{}")
		}
		// Schema validation (required properties), exactly what the Norma agent
		// harness enforces in execOne before calling a tool's Run. An MCP caller
		// goes straight to tool.Call and skipped this: a report_finding missing its
		// required vulnclass/severity/summary, for example, silently created an
		// empty, unusable finding. A tool that opts out via AcceptsRawInput (it
		// parses its own arguments) skips this check here too, matching the harness.
		if !mcpAcceptsRawInput(tool) {
			if err := actool.ValidateInput(tool.InputSchema(), args); err != nil {
				resp.Result = map[string]any{
					"content": []map[string]any{{"type": "text", "text": "Error: invalid tool input: " + err.Error()}},
					"isError": true,
				}
				return resp, !isNotification
			}
		}
		res, err := tool.Call(ctx, args, &actool.ToolContext{})
		if err != nil {
			// A transport/tool error surfaces as an MCP tool result with isError,
			// not a JSON-RPC error, so the model sees and can react to it.
			resp.Result = map[string]any{
				"content": []map[string]any{{"type": "text", "text": "Error: " + err.Error()}},
				"isError": true,
			}
			return resp, !isNotification
		}
		resp.Result = map[string]any{
			"content": []map[string]any{{"type": "text", "text": res.Flatten()}},
			"isError": res.IsError,
		}
		return resp, !isNotification

	default:
		resp.Error = &mcpError{Code: mcpErrMethodNotFound, Message: "method not found: " + req.Method}
		return resp, !isNotification
	}
}

// mcpAcceptsRawInput reports whether t parses its own arguments and opts out of
// the schema-required check above, matching how the Norma harness (execOne)
// discovers the same opt-out.
func mcpAcceptsRawInput(t actool.CoreTool) bool {
	r, ok := t.(interface{ AcceptsRawInput() bool })
	return ok && r.AcceptsRawInput()
}

// mcpExposedTools is the tool set ARTEX offers over MCP: the orchestration tools
// (operate the platform) plus, in hybrid mode, the external-executor tools.
func (s *Server) mcpExposedTools() []actool.CoreTool {
	tools := s.orchestrationTools()
	tools = append(tools, s.mcpExecutorTools()...)
	return tools
}

// mcpServe answers MCP JSON-RPC over HTTP at POST /api/mcp/serve. Auth accepts
// either a console session or a long-lived, revocable MCP-scoped API token
// (registered perm.MCPConnector), so a connector can be configured once.
func (s *Server) mcpServe(w http.ResponseWriter, r *http.Request) {
	var req mcpRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, 200, mcpResponse{JSONRPC: "2.0", Error: &mcpError{Code: mcpErrParse, Message: "parse error: " + err.Error()}})
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		writeJSON(w, 200, mcpResponse{JSONRPC: "2.0", ID: req.ID, Error: &mcpError{Code: mcpErrInvalidRequest, Message: "invalid JSON-RPC request"}})
		return
	}
	reg := newMCPToolRegistry(s.mcpExposedTools())
	resp, write := mcpDispatch(r.Context(), reg, req)
	if !write {
		w.WriteHeader(http.StatusAccepted) // notification: accepted, no body
		return
	}
	writeJSON(w, 200, resp)
}

// registerMCPRoutes wires the inbound MCP endpoint. Kept separate so the route
// and its permission live next to the handler.
func (s *Server) registerMCPRoutes(mux *apiMux) {
	s.handle(mux, "POST /api/mcp/serve", perm.MCPConnector, s.mcpServe)
}
