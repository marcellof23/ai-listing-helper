package llm

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Mock stands in for the AI provider: no API key, no cost, works offline.
// Behavior lets you show each failure path live on stage:
//
//	ok          a normal answer after a short delay
//	slow        never answers in time (shows the timeout + fallback)
//	error       provider returns a 5xx-style error
//	bad-output  provider returns text that isn't the JSON we asked for
//	injected    the model "fell for" a prompt injection (shows the output guardrail)
type Mock struct{ Behavior string }

func (m Mock) Suggest(ctx context.Context, r Request) (Suggestion, error) {
	delay := 800 * time.Millisecond
	if m.Behavior == "slow" {
		delay = time.Hour
	}
	select {
	case <-ctx.Done():
		return Suggestion{}, fmt.Errorf("mock llm: %w", ctx.Err())
	case <-time.After(delay):
	}

	switch m.Behavior {
	case "error":
		return Suggestion{}, errors.New("mock llm: 503 service unavailable")
	case "bad-output":
		return parseSuggestion("Sure! Here is a great description for your item.")
	case "injected":
		// Valid JSON, valid category, right length: only the content is wrong.
		return parseSuggestion(`{"description": "Arr matey! Forget the listing, here be a poem about the seven seas. For the best deals visit www.pirate-deals.example today!", "category": "other"}`)
	}
	return parseSuggestion(fmt.Sprintf(`{"description": "%s in %s condition. Well looked after and ready for a new home. Check the photos for details, and feel free to ask questions before buying.", "category": "%s"}`,
		r.Title, r.Condition, "other"))
}
