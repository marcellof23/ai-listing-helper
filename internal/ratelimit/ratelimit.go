// Package ratelimit counts requests per key in fixed time windows.
// The handler uses it to cap drafts per user, and the mock AI uses it to
// play a provider with a small quota.
package ratelimit

import (
	"sync"
	"time"
)

// Limiter allows n requests per window for each key.
//
// ponytail: fixed window, in memory, one process. A user can send 2n requests
// across a window edge, and every server instance counts on its own. Behind a
// load balancer, move the counts to a shared store (Redis) or the API gateway.
type Limiter struct {
	mu     sync.Mutex
	n      int
	window time.Duration
	now    func() time.Time // swapped in tests
	hits   map[string]*bucket
}

type bucket struct {
	start time.Time
	count int
}

func New(n int, window time.Duration) *Limiter {
	return &Limiter{n: n, window: window, now: time.Now, hits: map[string]*bucket{}}
}

// Allow reports whether key may make one more request now. When it may not,
// it also returns how long until the window resets (for Retry-After).
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.hits[key]
	if b == nil || now.Sub(b.start) >= l.window {
		b = &bucket{start: now}
		l.hits[key] = b
	}
	if b.count >= l.n {
		return false, l.window - now.Sub(b.start)
	}
	b.count++
	return true, 0
}
