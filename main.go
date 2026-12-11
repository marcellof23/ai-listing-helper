// Command ai-listing-helper is a small demo app for the talk
// "Beyond Your Own Code: Modular Design, Auth & External/AI Integration".
//
// Layers (see slide 4):
//
//	internal/handler    presentation: HTTP routes, parsing, JSON responses
//	internal/listing    business logic: validation, AI call, fallback, ownership
//	internal/llm        external client: talks to the AI provider (or a mock)
//	internal/auth       login + session tokens
//	internal/ratelimit  counts requests per user (429 when there are too many)
package main

import (
	"bufio"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/marcellof23/ai-listing-helper/internal/auth"
	"github.com/marcellof23/ai-listing-helper/internal/handler"
	"github.com/marcellof23/ai-listing-helper/internal/listing"
	"github.com/marcellof23/ai-listing-helper/internal/llm"
	"github.com/marcellof23/ai-listing-helper/internal/ratelimit"
)

//go:embed web
var webFS embed.FS

func main() {
	loadDotEnv(".env")

	password := os.Getenv("DEMO_PASSWORD")
	if password == "" {
		log.Fatal("DEMO_PASSWORD is not set: copy .env.example to .env first")
	}

	var gen listing.Generator
	switch provider := envOr("LLM_PROVIDER", "mock"); provider {
	case "mock":
		gen = llm.Mock{Behavior: envOr("MOCK_BEHAVIOR", "ok")}
	case "anthropic":
		// The API key is read from ANTHROPIC_API_KEY by the SDK. It never
		// leaves the server and is never logged.
		gen = llm.NewAnthropic(envOr("LLM_MODEL", "claude-opus-5-5"))
	case "gemini":
		// Reads GEMINI_API_KEY from the environment.
		gen = llm.NewGemini(envOr("GEMINI_MODEL", "gemini-3.5-flash-lite"))
	default:
		log.Fatalf("unknown LLM_PROVIDER %q (use mock, anthropic or gemini)", provider)
	}

	timeoutMS, err := strconv.Atoi(envOr("LLM_TIMEOUT_MS", "10000"))
	if err != nil {
		log.Fatalf("LLM_TIMEOUT_MS must be a number: %v", err)
	}

	perMinute, err := strconv.Atoi(envOr("DRAFTS_PER_MINUTE", "5"))
	if err != nil || perMinute < 1 {
		log.Fatalf("DRAFTS_PER_MINUTE must be a positive number, got %q", os.Getenv("DRAFTS_PER_MINUTE"))
	}

	authSvc := auth.NewService(map[string]string{"alice": password, "bob": password}, 8*time.Hour)
	listings := listing.NewService(gen, time.Duration(timeoutMS)*time.Millisecond)

	static, _ := fs.Sub(webFS, "web")
	mux := handler.New(authSvc, listings, ratelimit.New(perMinute, time.Minute), http.FileServerFS(static))

	addr := envOr("ADDR", "localhost:8080")
	log.Printf("listening on http://%s (LLM_PROVIDER=%s)", addr, envOr("LLM_PROVIDER", "mock"))
	log.Fatal(http.ListenAndServe(addr, mux))
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// loadDotEnv reads KEY=VALUE lines into the environment. Variables already
// set in the shell win, so production can inject real secrets without a file.
func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return // no .env is fine: use real environment variables
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, v)
		}
	}
}
