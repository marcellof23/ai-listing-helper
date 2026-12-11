package llm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A fake Gemini server checks we send the key in a header and parse each kind of reply.
func TestGeminiSuggest(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantErr string // substring; empty means success
	}{
		{"ok", 200, `{"candidates":[{"content":{"parts":[{"text":"{\"description\":\"Nice headphones.\",\"category\":\"electronics\"}"}]},"finishReason":"STOP"}]}`, ""},
		{"rate limited", 429, `{"error":{"code":429,"message":"quota","status":"RESOURCE_EXHAUSTED"}}`, "429 rate limited"},
		{"server error", 503, `{"error":{"code":503,"message":"overloaded","status":"UNAVAILABLE"}}`, "503 provider error"},
		{"prompt blocked", 200, `{"promptFeedback":{"blockReason":"SAFETY"}}`, "blocked"},
		{"stopped for safety", 200, `{"candidates":[{"content":{"parts":[{"text":"{}"}]},"finishReason":"SAFETY"}]}`, "stopped early"},
		{"not json", 200, `{"candidates":[{"content":{"parts":[{"text":"Sure! Here you go."}]},"finishReason":"STOP"}]}`, ErrBadOutput.Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("x-goog-api-key") != "test-key" || r.URL.Query().Has("key") {
					t.Errorf("API key must be sent in the x-goog-api-key header only")
				}
				if r.URL.Path != "/models/test-model:generateContent" {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				w.WriteHeader(tt.status)
				w.Write([]byte(tt.body))
			}))
			defer srv.Close()

			g := &Gemini{Model: "test-model", APIKey: "test-key", BaseURL: srv.URL, HTTP: srv.Client()}
			s, err := g.Suggest(context.Background(), Request{Title: "Sony headphones", Condition: "good", Categories: []string{"electronics"}})
			if tt.wantErr == "" {
				if err != nil || s.Category != "electronics" {
					t.Fatalf("got %+v, %v", s, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestGeminiNoKey(t *testing.T) {
	_, err := (&Gemini{}).Suggest(context.Background(), Request{})
	if err == nil || errors.Is(err, ErrBadOutput) {
		t.Fatalf("want a missing-key error, got %v", err)
	}
}
