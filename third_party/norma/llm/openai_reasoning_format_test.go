package llm

import (
	"strings"
	"testing"
)

// reasoningFormatReq builds a minimal request, optionally carrying one tool, to
// exercise buildBody's reasoning_format handling.
func reasoningFormatReq(withTool bool) CompletionRequest {
	req := CompletionRequest{Messages: []Message{UserText("go")}}
	if withTool {
		req.Tools = []ToolSchema{{
			Name:        "list_facts",
			Description: "list facts",
			InputSchema: map[string]any{"type": "object"},
		}}
	}
	return req
}

// A configured reasoning_format is sent verbatim when no tools are present.
func TestOpenAIReasoningFormatSerialized(t *testing.T) {
	p := &openaiProvider{cfg: Config{Model: "openai/gpt-oss-120b", ReasoningFormat: "parsed"}}
	raw, err := p.buildBody(reasoningFormatReq(false), false)
	if err != nil {
		t.Fatalf("buildBody: %v", err)
	}
	if s := string(raw); !strings.Contains(s, `"reasoning_format":"parsed"`) {
		t.Fatalf("reasoning_format not serialized: %s", s)
	}
}

// Groq rejects raw reasoning with tool use / JSON mode (400), so raw is
// auto-downgraded to parsed when any tool is present.
func TestOpenAIRawWithToolsDowngraded(t *testing.T) {
	p := &openaiProvider{cfg: Config{Model: "openai/gpt-oss-120b", ReasoningFormat: "raw"}}
	raw, err := p.buildBody(reasoningFormatReq(true), false)
	if err != nil {
		t.Fatalf("buildBody: %v", err)
	}
	s := string(raw)
	if !strings.Contains(s, `"reasoning_format":"parsed"`) {
		t.Fatalf("raw+tools was not downgraded to parsed: %s", s)
	}
	if strings.Contains(s, `"reasoning_format":"raw"`) {
		t.Fatalf("raw leaked through with tools present: %s", s)
	}
}

// Without tools, raw is left exactly as configured.
func TestOpenAIRawWithoutToolsKept(t *testing.T) {
	p := &openaiProvider{cfg: Config{Model: "openai/gpt-oss-120b", ReasoningFormat: "raw"}}
	raw, err := p.buildBody(reasoningFormatReq(false), false)
	if err != nil {
		t.Fatalf("buildBody: %v", err)
	}
	if s := string(raw); !strings.Contains(s, `"reasoning_format":"raw"`) {
		t.Fatalf("raw reasoning_format was not kept without tools: %s", s)
	}
}

// Unset reasoning_format is omitted entirely, leaving other profiles unaffected.
func TestOpenAIReasoningFormatOmittedByDefault(t *testing.T) {
	p := &openaiProvider{cfg: Config{Model: "openai/gpt-oss-120b"}}
	raw, err := p.buildBody(reasoningFormatReq(false), false)
	if err != nil {
		t.Fatalf("buildBody: %v", err)
	}
	if s := string(raw); strings.Contains(s, "reasoning_format") {
		t.Fatalf("reasoning_format must be omitted when unset: %s", s)
	}
}
