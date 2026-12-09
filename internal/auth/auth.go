// Package auth handles login and session tokens (slide 8).
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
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

type ctxKey struct{}

// Require rejects requests without a valid "Authorization: Bearer <token>"
// header and puts the user into the request context.
func (s *Service) Require(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		user, valid := s.UserForToken(token)
		if !ok || !valid {
			http.Error(w, `{"error":"please log in"}`, http.StatusUnauthorized)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, user)))
	}
}

// User returns the logged-in user set by Require.
func User(ctx context.Context) string {
	u, _ := ctx.Value(ctxKey{}).(string)
	return u
}
