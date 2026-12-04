package llm

import (
	"strings"
	"testing"
)

// replayReq builds a request with two prior assistant turns that each carry a
// thinking block alongside visible text and a tool_use (answered by a following
// tool_result), the shape a stateless provider like Groq rejects when the prior
// reasoning is echoed back.
func replayReq() CompletionRequest {
	return CompletionRequest{
		Messages: []Message{
			UserText("first task"),
			{Role: RoleAssistant, Content: []ContentBlock{
				{Type: BlockThinking, Thinking: "pondering the first step"},
				TextBlock("let me look"),
				{Type: BlockToolUse, ID: "call-1", Name: "Read", Input: []byte(`{"path":"a"}`)},
			}},
			{Role: RoleUser, Content: []ContentBlock{
				ToolResultText("call-1", "file a contents", false),
			}},
			{Role: RoleAssistant, Content: []ContentBlock{
				{Type: BlockThinking, Thinking: "now the second step"},
				TextBlock("and again"),
				{Type: BlockToolUse, ID: "call-2", Name: "Read", Input: []byte(`{"path":"b"}`)},
			}},
			{Role: RoleUser, Content: []ContentBlock{
				ToolResultText("call-2", "file b contents", false),
			}},
		},
	}
}

// By default (EchoReasoning unset) the serialized body must carry NO
// reasoning_content: Groq and other stateless providers do not require prior
// reasoning echoed back and replaying it risks rejection and wastes tokens. The
// assistant text and tool_calls must still be present.
func TestOpenAIOmitsReplayedReasoningByDefault(t *testing.T) {
	p := &openaiProvider{cfg: Config{Model: "openai/gpt-oss-120b"}}
	raw, err := p.buildBody(replayReq(), false)
	if err != nil {
		t.Fatalf("buildBody: %v", err)
	}
	s := string(raw)
	if strings.Contains(s, "reasoning_content") {
		t.Fatalf("reasoning_content was replayed by default: %s", s)
	}
	if !strings.Contains(s, "let me look") || !strings.Contains(s, "and again") {
		t.Fatalf("assistant text was dropped: %s", s)
	}
	if !strings.Contains(s, `"tool_calls"`) {
		t.Fatalf("tool_calls were dropped: %s", s)
	}
}

// With EchoReasoning:true (DeepSeek-style providers that require it) the prior
// reasoning IS replayed as reasoning_content.
func TestOpenAIEchoesReasoningWhenEnabled(t *testing.T) {
	p := &openaiProvider{cfg: Config{Model: "deepseek-reasoner", EchoReasoning: true}}
	raw, err := p.buildBody(replayReq(), false)
	if err != nil {
		t.Fatalf("buildBody: %v", err)
	}
	s := string(raw)
	if !strings.Contains(s, "reasoning_content") {
		t.Fatalf("reasoning_content was not replayed when EchoReasoning is set: %s", s)
	}
	if !strings.Contains(s, "pondering the first step") || !strings.Contains(s, "now the second step") {
		t.Fatalf("reasoning text was dropped: %s", s)
	}
}
