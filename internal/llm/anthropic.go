package llm

import (
	"context"
	"errors"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// Anthropic calls Claude through the official Go SDK.
// The SDK reads ANTHROPIC_API_KEY from the environment (or an `ant auth login`
// profile), so the key never appears in code.
type Anthropic struct {
	client anthropic.Client
	model  string
}

func NewAnthropic(model string) *Anthropic {
	// One retry only: a person is waiting in the UI, and we have a fallback.
	return &Anthropic{client: anthropic.NewClient(option.WithMaxRetries(1)), model: model}
}

func (a *Anthropic) Suggest(ctx context.Context, r Request) (Suggestion, error) {
	resp, err := a.client.Beta.Messages.New(ctx, anthropic.BetaMessageNewParams{
		Model:     a.model,
		MaxTokens: 1024,
		System:    []anthropic.BetaTextBlockParam{{Text: systemPrompt(r.Categories)}},
		Messages: []anthropic.BetaMessageParam{
			anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(userPrompt(r))),
		},
		// A short writing task: low effort keeps the UI wait short.
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortLow},
		// If a safety classifier declines, let the API retry on a fallback model.
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
	})
	if err != nil {
		return Suggestion{}, describe(err)
	}
	if resp.StopReason == anthropic.BetaStopReasonRefusal {
		return Suggestion{}, errors.New("llm: request was refused")
	}
	for _, block := range resp.Content {
		if t, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			return parseSuggestion(t.Text)
		}
	}
	return Suggestion{}, ErrBadOutput
}

// describe turns SDK errors into short log lines (the failure table on slide 14).
// These go to server logs only, never to the user.
func describe(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("llm: timeout: %w", err)
	}
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		switch code := apiErr.StatusCode; {
		case code == 401 || code == 403:
			return fmt.Errorf("llm: %d key missing or invalid, check config: %w", code, err)
		case code == 429:
			return fmt.Errorf("llm: 429 rate limited: %w", err)
		case code >= 500:
			return fmt.Errorf("llm: %d provider error: %w", code, err)
		default:
			return fmt.Errorf("llm: %d bad request: %w", code, err)
		}
	}
	return fmt.Errorf("llm: network error: %w", err)
}
