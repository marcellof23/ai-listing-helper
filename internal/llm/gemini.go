package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
)

// Gemini calls Google's Gemini API with plain net/http, no SDK. Compare it
// with anthropic.go: different provider, same Suggest method, so nothing
// outside this package changes when you switch LLM_PROVIDER.
type Gemini struct {
	Model   string
	APIKey  string
	BaseURL string // overridable in tests
	HTTP    *http.Client
}

func NewGemini(model string) *Gemini {
	return &Gemini{
		Model:   model,
		APIKey:  os.Getenv("GEMINI_API_KEY"),
		BaseURL: "https://generativelanguage.googleapis.com/v1beta",
		HTTP:    &http.Client{}, // the request context carries the timeout
	}
}

type geminiPart struct {
	Text string `json:"text"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	SystemInstruction geminiContent   `json:"systemInstruction"`
	Contents          []geminiContent `json:"contents"`
	GenerationConfig  struct {
		ResponseMimeType string `json:"responseMimeType"`
		MaxOutputTokens  int    `json:"maxOutputTokens"`
	} `json:"generationConfig"`
}

type geminiResponse struct {
	Candidates []struct {
		Content      geminiContent `json:"content"`
		FinishReason string        `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	Error struct {
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

func (g *Gemini) Suggest(ctx context.Context, r Request) (Suggestion, error) {
	if g.APIKey == "" {
		return Suggestion{}, errors.New("llm: GEMINI_API_KEY is not set")
	}

	var body geminiRequest
	body.SystemInstruction = geminiContent{Parts: []geminiPart{{Text: systemPrompt(r.Categories)}}}
	body.Contents = []geminiContent{{Role: "user", Parts: []geminiPart{{Text: userPrompt(r)}}}}
	body.GenerationConfig.ResponseMimeType = "application/json" // ask for JSON; we still check it
	body.GenerationConfig.MaxOutputTokens = 1024
	payload, err := json.Marshal(body)
	if err != nil {
		return Suggestion{}, err
	}

	url := fmt.Sprintf("%s/models/%s:generateContent", g.BaseURL, g.Model)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return Suggestion{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	// Key in a header, not in the URL: URLs end up in logs and proxies.
	req.Header.Set("x-goog-api-key", g.APIKey)

	resp, err := g.HTTP.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return Suggestion{}, fmt.Errorf("llm: timeout: %w", err)
		}
		return Suggestion{}, fmt.Errorf("llm: network error: %w", err)
	}
	defer resp.Body.Close()

	var out geminiResponse
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = json.Unmarshal(raw, &out) // error bodies are JSON too; parse what we can

	if resp.StatusCode != http.StatusOK {
		return Suggestion{}, fmt.Errorf("llm: %s: %s %s", statusKind(resp.StatusCode), out.Error.Status, out.Error.Message)
	}
	if out.PromptFeedback.BlockReason != "" {
		return Suggestion{}, fmt.Errorf("llm: request was blocked: %s", out.PromptFeedback.BlockReason)
	}
	if len(out.Candidates) == 0 || len(out.Candidates[0].Content.Parts) == 0 {
		return Suggestion{}, ErrBadOutput
	}
	if fr := out.Candidates[0].FinishReason; fr != "STOP" {
		return Suggestion{}, fmt.Errorf("llm: generation stopped early: %s", fr)
	}
	return parseSuggestion(out.Candidates[0].Content.Parts[0].Text)
}
