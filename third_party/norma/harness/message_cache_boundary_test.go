package harness

import (
	"testing"

	"github.com/Autumn-27/norma/llm"
)

func TestMessageCacheBoundary(t *testing.T) {
	if got := messageCacheBoundary(nil); got != 0 {
		t.Fatalf("empty=%d want 0", got)
	}
	msgs := []llm.Message{llm.UserText("a"), llm.UserText("b"), llm.UserText("c")}
	if got := messageCacheBoundary(msgs); got != 3 {
		t.Fatalf("boundary=%d want 3 (whole history cached)", got)
	}
}
