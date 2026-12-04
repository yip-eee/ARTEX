package server

import actool "github.com/Autumn-27/norma/tool"

// mcpExecutorTools are the hybrid-mode tools a user-run Claude Code session uses
// to EXECUTE queued worker intents (pull the next intent, write its findings
// back, complete it), as opposed to the orchestration tools that only steer the
// planner. Implemented in Part D (external-executor mode). Empty until then.
func (s *Server) mcpExecutorTools() []actool.CoreTool {
	return nil
}
