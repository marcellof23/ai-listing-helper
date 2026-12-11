// Package auth handles login and session cookies (slide 8).
//
// After login the browser gets a random session ID in a cookie. The cookie is
// HttpOnly, so JavaScript (and an XSS attack) can't read it, and SameSite, so
// other sites can't make the browser send it. The server keeps the session,
// so logout really ends it.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"sync"
	"time"
)

var ErrBadCredentials = errors.New("invalid username or password")

type session struct {
	user    string
	expires time.Time
}

// Service keeps users and sessions in memory.
// ponytail: plain-text demo passwords from .env and in-memory sessions.
// A real app stores password hashes (bcrypt/argon2) and sessions in a DB or Redis.
type Service struct {
	passwords map[string]string
	ttl       time.Duration

	mu       sync.Mutex
	sessions map[string]session
}

func NewService(passwords map[string]string, ttl time.Duration) *Service {
	return &Service{passwords: passwords, ttl: ttl, sessions: map[string]session{}}
}

// Login checks credentials and returns a new random session token.
func (s *Service) Login(user, password string) (string, error) {
	want, ok := s.passwords[user]
	// Constant-time compare so response time doesn't leak how much matched.
	if !ok || subtle.ConstantTimeCompare([]byte(want), []byte(password)) != 1 {
		return "", ErrBadCredentials
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	s.mu.Lock()
	s.sessions[token] = session{user: user, expires: time.Now().Add(s.ttl)}
	s.mu.Unlock()
	return token, nil
}

// UserForToken returns the user a token belongs to, if it is valid and not expired.
func (s *Service) UserForToken(token string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[token]
	if !ok || time.Now().After(sess.expires) {
		delete(s.sessions, token)
		return "", false
	}
	return sess.user, true
}

// CookieName is the session cookie. It says nothing about the app or the user.
const CookieName = "session"

// SetCookie sends the session token to the browser.
func (s *Service) SetCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(s.ttl.Seconds()),
		HttpOnly: true,                 // JavaScript can't read it
		SameSite: http.SameSiteLaxMode, // not sent on cross-site POSTs
		Secure:   isHTTPS(r),           // only sent over HTTPS, when we have HTTPS
	})
}

// Logout ends the session on the server and tells the browser to drop the cookie.
func (s *Service) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(CookieName); err == nil {
		s.mu.Lock()
		delete(s.sessions, c.Value)
		s.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: CookieName, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r)})
}

// isHTTPS is true when the browser reached us over HTTPS, directly or through
// a proxy that ends TLS. Local http://localhost stays usable for the demo.
// ponytail: in production behind HTTPS, just set Secure: true.
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

type ctxKey struct{}

// Require rejects requests without a valid session cookie and puts the user
// into the request context.
//
// An expired, logged-out and made-up session all get the same answer on
// purpose: telling them apart would help someone guessing session IDs.
func (s *Service) Require(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil {
			unauthorized(w, "", "Please log in.")
			return
		}
		user, ok := s.UserForToken(c.Value)
		if !ok {
			// Never log the cookie value: it is a password for that session.
			log.Printf("auth: unknown or expired session from %s on %s %s", r.RemoteAddr, r.Method, r.URL.Path)
			s.Logout(w, r) // tell the browser to stop sending the dead cookie
			unauthorized(w, "session_ended", "Your session has ended. Please log in again.")
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, user)))
	}
}

// unauthorized writes a 401. code lets the page tell "never logged in" from
// "your session ended" without matching on message text.
func unauthorized(w http.ResponseWriter, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	json.NewEncoder(w).Encode(map[string]string{"error": msg, "code": code})
}

// User returns the logged-in user set by Require.
func User(ctx context.Context) string {
	u, _ := ctx.Value(ctxKey{}).(string)
	return u
}
