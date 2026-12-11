package llm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/marcellof23/ai-listing-helper/internal/ratelimit"
)

// Mock stands in for the AI provider: no API key, no cost, works offline.
// Behavior lets you show each failure path live on stage:
//
//	ok            a normal answer after a short delay
//	slow          never answers in time (shows the timeout + fallback)
//	error         provider returns a 5xx-style error
//	bad-output    provider returns text that isn't the JSON we asked for
//	injected      the model "fell for" a prompt injection (shows the output guardrail)
//	rate-limited  the API key has a tiny quota: 2 calls per 10 seconds, then 429
type Mock struct{ Behavior string }

// mockQuota is shared by every user, like a real API key's quota.
var mockQuota = ratelimit.New(2, 10*time.Second)

func (m Mock) Suggest(ctx context.Context, r Request) (Suggestion, error) {
	if m.Behavior == "rate-limited" {
		if ok, wait := mockQuota.Allow("api-key"); !ok {
			return Suggestion{}, fmt.Errorf("mock llm: %s, retry after %s", statusKind(429), wait.Round(time.Second))
		}
	}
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
