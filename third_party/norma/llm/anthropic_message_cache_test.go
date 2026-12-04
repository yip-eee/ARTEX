package llm

import (
	"encoding/json"
	"testing"
)

// TestApplyMessageCacheBoundary pins the breakpoint placement: last non-thinking
// block of msgs[boundary-1], clamped, and a no-op at 0.
func TestApplyMessageCacheBoundary(t *testing.T) {
	mk := func() []Message {
		return []Message{
			UserText("one"),
			{Role: RoleAssistant, Content: []ContentBlock{{Type: BlockThinking, Thinking: "t"}, TextBlock("two")}},
			UserText("three"),
		}
	}
	// boundary 2 → last block of msg[1], which is the text block (not thinking).
	m := mk()
	applyMessageCacheBoundary(m, 2)
	if m[1].Content[1].CacheControl == nil {
		t.Fatalf("expected breakpoint on msg[1] text block")
	}
	if m[1].Content[0].CacheControl != nil {
		t.Fatalf("thinking block must not carry cache_control")
	}
	if m[0].Content[0].CacheControl != nil || m[2].Content[0].CacheControl != nil {
		t.Fatalf("only the boundary message should be marked")
	}
	// 0 disables.
	m = mk()
	applyMessageCacheBoundary(m, 0)
	for _, msg := range m {
		for _, b := range msg.Content {
			if b.CacheControl != nil {
				t.Fatalf("boundary 0 must mark nothing")
			}
		}
	}
	// clamp: boundary beyond len marks the last message.
	m = mk()
	applyMessageCacheBoundary(m, 99)
	if m[2].Content[0].CacheControl == nil {
		t.Fatalf("over-length boundary should clamp to the last message")
	}
}

// TestAnthropicMessageCacheBoundarySerialized pins that buildBody emits exactly
// one cache_control inside messages (at the boundary) plus the system prefix one.
func TestAnthropicMessageCacheBoundarySerialized(t *testing.T) {
	p := &anthropicProvider{cfg: Config{Model: "claude-x", APIVersion: "2023-06-01"}}
	req := CompletionRequest{
		System:               []string{"static", "dynamic"},
		DynamicBoundary:      1,
		MessageCacheBoundary: 2,
		Messages: []Message{
			UserText("one"),
			{Role: RoleAssistant, Content: []ContentBlock{TextBlock("two")}},
			UserText("three"),
		},
	}
	raw, err := p.buildBody(req, false)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		System   []map[string]any `json:"system"`
		Messages []struct {
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	// system prefix still cached
	if body.System[0]["cache_control"] == nil {
		t.Fatalf("system prefix breakpoint missing")
	}
	// count cache_control markers inside messages
	count, where := 0, -1
	for i, m := range body.Messages {
		for _, b := range m.Content {
			if b["cache_control"] != nil {
				count++
				where = i
			}
		}
	}
	if count != 1 {
		t.Fatalf("message cache_control count=%d, want 1", count)
	}
	if where != 1 {
		t.Fatalf("breakpoint on message %d, want 1 (boundary-1)", where)
	}
}

// TestAnthropicNoMessageBoundaryByDefault: unset → no cache_control in messages.
func TestAnthropicNoMessageBoundaryByDefault(t *testing.T) {
	p := &anthropicProvider{cfg: Config{Model: "claude-x", APIVersion: "2023-06-01"}}
	req := CompletionRequest{
		System:   []string{"s"},
		Messages: []Message{UserText("one"), UserText("two")},
	}
	raw, err := p.buildBody(req, false)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Messages []struct {
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	for _, m := range body.Messages {
		for _, b := range m.Content {
			if b["cache_control"] != nil {
				t.Fatalf("no message breakpoint expected by default")
			}
		}
	}
}
