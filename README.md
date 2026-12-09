# AI Listing Helper

A small demo app for the talk **"Beyond Your Own Code: Modular Design, Auth & External/AI Integration"**.

A seller logs in, types an item title and condition, and the app asks an AI model to draft a description and pick a category. When the AI is slow, down or returns nonsense, the app falls back to a simple template, so the product keeps working.

It is deliberately small: Go standard library for the server, one HTML page, and data kept in memory.

## Run it

You need Go 1.25 or newer.

```bash
cp .env.example .env
go run .
```

Open http://localhost:8080 and log in as `alice` or `bob`. The password is `DEMO_PASSWORD` from your `.env`.

By default `LLM_PROVIDER=mock`, so it works offline with no API key.

### Use Claude for real

Set these in `.env`, then restart:

```
LLM_PROVIDER=anthropic
ANTHROPIC_API_KEY=your-key
```

Instead of an API key, you can also sign in with `ant auth login` (the Anthropic CLI). The SDK picks that up automatically.

**Using a key in a live demo?** Use a throwaway key with a spending limit, and revoke it afterwards.

### Show each failure path

Set `MOCK_BEHAVIOR` in `.env` and restart:

| Value | What happens | What the user sees |
|---|---|---|
| `ok` | Normal answer | "AI draft" |
| `slow` | No answer before `LLM_TIMEOUT_MS` | "Basic draft" (fallback) |
| `error` | Provider returns a 5xx-style error | "Basic draft" (fallback) |
| `bad-output` | Model replies with text instead of JSON | "Basic draft" (fallback) |

The server log says why it fell back. The user never sees the raw error.

## How it is organized

```
main.go                 wiring: reads .env, picks the AI client, starts the server
internal/handler/       presentation: HTTP routes, JSON in/out, status codes
internal/listing/       business logic: validation, AI call + fallback, ownership
internal/llm/           external client: the only code that talks to the AI provider
internal/auth/          login and session tokens
web/index.html          UI with loading, success, error and fallback states
requests.http           ready-made requests for the VS Code REST Client extension
```

One request goes like this:

```
browser ──> handler ──> listing.Service ──> llm client ──> AI provider
              │              │
              │              ├─ validates the title and condition first
              │              ├─ AI fails or times out? use the fallback draft
              │              └─ checks the AI output before trusting it
              └─ requires a valid Bearer token
```

## What to look at

| Topic | Where |
|---|---|
| The AI client lives in its own module | `internal/llm/` and the `Generator` interface in `internal/listing/service.go` |
| Login flow and session tokens | `internal/auth/auth.go` |
| Authorization (only the owner can edit) | `Service.Update` in `internal/listing/service.go` |
| Input validation and prompt injection | `validateTitle`, plus `systemPrompt` in `internal/llm/llm.go` |
| Secrets in environment variables | `.env.example`, `.gitignore`, `loadDotEnv` in `main.go` |
| Timeouts and error handling | `Service.Draft` and `describe` in `internal/llm/anthropic.go` |
| Fallback | `internal/listing/fallback.go` |
| UI states | `web/index.html` |

## Tests

```bash
go test ./...
```

The tests use a fake AI client, so they need no network and no key.

## Shortcuts taken on purpose

These keep the demo small. A real app would change them:

- Passwords are compared in plain text from `.env`. Store password hashes (bcrypt or argon2) instead.
- Sessions and listings live in memory and are lost on restart. Use a database.
- The fallback picks the category from simple keywords.
