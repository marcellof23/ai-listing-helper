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

func newServer(draftsPerMinute int) http.Handler {
	a := auth.NewService(map[string]string{"alice": "pw", "bob": "pw"}, time.Hour)
	return New(a, listing.NewService(okGen{}, time.Second), ratelimit.New(draftsPerMinute, time.Minute), http.NotFoundHandler())
}

func send(srv http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie != nil {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	return w
}

func login(t *testing.T, srv http.Handler, user string) *http.Cookie {
	t.Helper()
	w := send(srv, "POST", "/api/login", `{"username":"`+user+`","password":"pw"}`, nil)
	for _, c := range w.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	t.Fatalf("login as %s: no session cookie (status %d)", user, w.Code)
	return nil
}

func TestCookieSession(t *testing.T) {
	srv := newServer(5)
	w := send(srv, "POST", "/api/login", `{"username":"alice","password":"pw"}`, nil)
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge <= 0 {
		t.Fatalf("cookie must be HttpOnly, SameSite=Lax, with an expiry: %+v", c)
	}
	if strings.Contains(w.Body.String(), c.Value) {
		t.Fatal("the session token must not be in the response body")
	}

	if w := send(srv, "GET", "/api/me", "", c); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "alice") {
		t.Fatalf("me with cookie: got %d %s", w.Code, w.Body)
	}
	if w := send(srv, "GET", "/api/me", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("me without cookie: got %d, want 401", w.Code)
	}
	w = send(srv, "GET", "/api/me", "", &http.Cookie{Name: auth.CookieName, Value: "made-up"})
	if w.Code != http.StatusUnauthorized || !strings.Contains(w.Body.String(), "session has ended") {
		t.Fatalf("me with a made-up cookie: got %d %s, want 401 session ended", w.Code, w.Body)
	}
	if cs := w.Result().Cookies(); len(cs) != 1 || cs[0].MaxAge >= 0 {
		t.Fatalf("a dead cookie should be cleared, got %+v", cs)
	}

	send(srv, "POST", "/api/logout", "", c)
	if w := send(srv, "GET", "/api/me", "", c); w.Code != http.StatusUnauthorized {
		t.Fatalf("old cookie after logout: got %d, want 401", w.Code)
	}
}

func TestCrossSitePostRejected(t *testing.T) {
	srv := newServer(5)
	c := login(t, srv, "alice")
	req := httptest.NewRequest("POST", "/api/listings", strings.NewReader(`{}`))
	req.AddCookie(c)
	req.Header.Set("Sec-Fetch-Site", "cross-site") // what a browser sends from evil.example
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-site POST: got %d, want 403", w.Code)
	}
}

func TestDraftRateLimit(t *testing.T) {
	srv := newServer(2)
	alice := login(t, srv, "alice")
	draft := func(c *http.Cookie) *httptest.ResponseRecorder {
		return send(srv, "POST", "/api/drafts", `{"title":"Sony headphones","condition":"good"}`, c)
	}

	for i := 1; i <= 2; i++ {
		if w := draft(alice); w.Code != http.StatusOK {
			t.Fatalf("draft %d: got %d, want 200", i, w.Code)
		}
	}
	w := draft(alice)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("3rd draft: got %d Retry-After=%q, want 429 with Retry-After", w.Code, w.Header().Get("Retry-After"))
	}
	var body map[string]string
	json.NewDecoder(w.Body).Decode(&body)
	if !strings.HasPrefix(body["error"], "Too many drafts") {
		t.Fatalf("error message: %q", body["error"])
	}
	if w := draft(login(t, srv, "bob")); w.Code != http.StatusOK {
		t.Fatalf("bob has a separate limit: got %d", w.Code)
	}
}
