package ratelimit

import (
	"testing"
	"time"
)

func TestLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	l := New(2, time.Minute)
	l.now = func() time.Time { return now }

	for i := 1; i <= 2; i++ {
		if ok, _ := l.Allow("alice"); !ok {
			t.Fatalf("request %d should be allowed", i)
		}
	}
	now = now.Add(15 * time.Second)
	ok, wait := l.Allow("alice")
	if ok || wait != 45*time.Second {
		t.Fatalf("3rd request: got ok=%v wait=%v, want blocked for 45s", ok, wait)
	}
	if ok, _ := l.Allow("bob"); !ok {
		t.Fatal("bob has a separate limit")
	}
	now = now.Add(45 * time.Second)
	if ok, _ := l.Allow("alice"); !ok {
		t.Fatal("new window should allow again")
	}
}
