package llm

import (
	"strings"
	"testing"
)

// TestOpenAIReasoningReplayDoesNotGrow guards Task A2: with EchoReasoning off,
// a conversation that accumulates large per-turn reasoning does NOT carry that
// reasoning forward, so the serialized request grows only with visible content.
func TestOpenAIReasoningReplayDoesNotGrow(t *testing.T) {
	bigThink := strings.Repeat("x", 500)
	build := func(rounds int) int {
		var msgs []Message
		for i := 0; i < rounds; i++ {
			msgs = append(msgs,
				UserText("step"),
				Message{Role: RoleAssistant, Content: []ContentBlock{
					{Type: BlockThinking, Thinking: bigThink},
					TextBlock("ok"),
				}},
			)
		}
		p := &openaiProvider{cfg: Config{Model: "m"}} // EchoReasoning defaults false
		raw, err := p.buildBody(CompletionRequest{Messages: msgs}, false)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), bigThink) {
			t.Fatalf("reasoning leaked into request with EchoReasoning off")
		}
		return len(raw)
	}
	s2, s7 := build(2), build(7)
	// 5 extra rounds add ~5*(two short messages). If reasoning were replayed it
	// would add ~5*500+ bytes. Assert the growth is far below that.
	if grew := s7 - s2; grew > 5*120 {
		t.Fatalf("request grew %d bytes over 5 rounds; reasoning is being replayed", grew)
	}
}
