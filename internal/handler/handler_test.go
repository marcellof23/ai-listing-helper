package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/marcellof23/ai-listing-helper/internal/auth"
	"github.com/marcellof23/ai-listing-helper/internal/listing"
	"github.com/marcellof23/ai-listing-helper/internal/llm"
	"github.com/marcellof23/ai-listing-helper/internal/ratelimit"
)

type okGen struct{}

func (okGen) Suggest(context.Context, llm.Request) (llm.Suggestion, error) {
	return llm.Suggestion{Description: "Sony headphones in good condition, barely used.", Category: "electronics"}, nil
}

func TestDraftRateLimit(t *testing.T) {
	a := auth.NewService(map[string]string{"alice": "pw", "bob": "pw"}, time.Hour)
	srv := New(a, listing.NewService(okGen{}, time.Second), ratelimit.New(2, time.Minute), http.NotFoundHandler())

	draft := func(user string) *httptest.ResponseRecorder {
		token, err := a.Login(user, "pw")
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/api/drafts", strings.NewReader(`{"title":"Sony headphones","condition":"good"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
		return w
	}

	for i := 1; i <= 2; i++ {
		if w := draft("alice"); w.Code != http.StatusOK {
			t.Fatalf("draft %d: got %d, want 200", i, w.Code)
		}
	}
	w := draft("alice")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("3rd draft: got %d Retry-After=%q, want 429 with Retry-After", w.Code, w.Header().Get("Retry-After"))
	}
	var body map[string]string
	json.NewDecoder(w.Body).Decode(&body)
	if !strings.HasPrefix(body["error"], "Too many drafts") {
		t.Fatalf("error message: %q", body["error"])
	}
	if w := draft("bob"); w.Code != http.StatusOK {
		t.Fatalf("bob has a separate limit: got %d", w.Code)
	}
}
