// Package handler is the presentation layer: routes, request parsing and
// JSON responses. No business rules live here.
package handler

import (
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"strconv"

	"github.com/marcellof23/ai-listing-helper/internal/auth"
	"github.com/marcellof23/ai-listing-helper/internal/listing"
	"github.com/marcellof23/ai-listing-helper/internal/ratelimit"
)

const maxBody = 16 << 10 // 16 KB is plenty for a listing

type api struct {
	auth     *auth.Service
	listings *listing.Service
	drafts   *ratelimit.Limiter
}

// New wires the routes. static serves the web UI. drafts caps AI drafts per
// user, so one user (or a script) can't burn the whole AI quota and budget.
func New(a *auth.Service, l *listing.Service, drafts *ratelimit.Limiter, static http.Handler) http.Handler {
	h := api{auth: a, listings: l, drafts: drafts}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", h.login)
	mux.HandleFunc("POST /api/logout", h.logout)
	mux.HandleFunc("GET /api/me", a.Require(h.me))
	mux.HandleFunc("POST /api/drafts", a.Require(h.limitDrafts(h.draft)))
	mux.HandleFunc("GET /api/listings", a.Require(h.list))
	mux.HandleFunc("POST /api/listings", a.Require(h.create))
	mux.HandleFunc("PUT /api/listings/{id}", a.Require(h.update))
	mux.Handle("/", static)
	// The browser sends the session cookie automatically, so another site
	// could try to make it send a POST for us (CSRF). SameSite on the cookie
	// stops most of that; this also rejects cross-origin POST/PUT/DELETE
	// using the browser's Sec-Fetch-Site and Origin headers.
	return http.NewCrossOriginProtection().Handler(mux)
}

func (h api) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if !decode(w, r, &in) {
		return
	}
	token, err := h.auth.Login(in.Username, in.Password)
	if err != nil {
		writeErr(w, err)
		return
	}
	// The token goes only in the HttpOnly cookie, never in the body, so page
	// JavaScript never holds it.
	h.auth.SetCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]string{"user": in.Username})
}

func (h api) logout(w http.ResponseWriter, r *http.Request) {
	h.auth.Logout(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// me tells the page who is logged in, so a reload keeps you logged in.
func (h api) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"user": auth.User(r.Context())})
}

// limitDrafts answers 429 before the AI is called once a user has used up
// their drafts for this minute. It runs after auth, so the key is the user.
func (h api) limitDrafts(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := auth.User(r.Context())
		if ok, wait := h.drafts.Allow(user); !ok {
			secs := int(math.Ceil(wait.Seconds()))
			log.Printf("rate limit: %s has no drafts left, retry in %ds", user, secs)
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			writeJSON(w, http.StatusTooManyRequests, map[string]string{
				"error": "Too many drafts. Try again in " + strconv.Itoa(secs) + " seconds.",
			})
			return
		}
		next(w, r)
	}
}

func (h api) draft(w http.ResponseWriter, r *http.Request) {
	var in struct{ Title, Condition string }
	if !decode(w, r, &in) {
		return
	}
	d, err := h.listings.Draft(r.Context(), in.Title, in.Condition)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (h api) list(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.listings.List(auth.User(r.Context())))
}

func (h api) create(w http.ResponseWriter, r *http.Request) {
	var in listing.Listing
	if !decode(w, r, &in) {
		return
	}
	l, err := h.listings.Save(auth.User(r.Context()), in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, l)
}

func (h api) update(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeErr(w, listing.ErrNotFound)
		return
	}
	var in listing.Listing
	if !decode(w, r, &in) {
		return
	}
	l, err := h.listings.Update(auth.User(r.Context()), id, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// decode reads a size-limited JSON body; it writes a 400 and returns false on failure.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "request body must be valid JSON"})
		return false
	}
	return true
}

// writeErr maps business errors to HTTP status codes. Unknown errors become a
// generic 500 so internal details never reach the user.
func writeErr(w http.ResponseWriter, err error) {
	var ve listing.ValidationError
	switch {
	case errors.As(err, &ve):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": ve.Msg})
	case errors.Is(err, auth.ErrBadCredentials):
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
	case errors.Is(err, listing.ErrForbidden):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
	case errors.Is(err, listing.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	default:
		log.Printf("internal error: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "something went wrong"})
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
