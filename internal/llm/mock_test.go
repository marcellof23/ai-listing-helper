package llm

import (
	"context"
	"strings"
	"testing"
)

func TestMockRateLimited(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // the first calls return at once; they still use up the quota

	m := Mock{Behavior: "rate-limited"}
	for i := 0; i < 2; i++ {
		if _, err := m.Suggest(ctx, Request{}); strings.Contains(err.Error(), "429") {
			t.Fatalf("call %d should be inside the quota, got %v", i+1, err)
		}
	}
	_, err := m.Suggest(ctx, Request{})
	if err == nil || !strings.Contains(err.Error(), "429 rate limited") {
		t.Fatalf("3rd call: got %v, want a 429", err)
	}
}
