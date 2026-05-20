package ratelimit_test

import (
	"sync"
	"testing"
	"time"

	"backend-assignment/internal/ratelimit"
)

func TestAllow_FiveAccepted(t *testing.T) {
	lim := ratelimit.New()
	for i := 1; i <= 5; i++ {
		r := lim.Allow("alice")
		if !r.Allowed {
			t.Fatalf("request %d should be allowed", i)
		}
		if r.AcceptedInWindow != i {
			t.Errorf("req %d: want AcceptedInWindow=%d got %d", i, i, r.AcceptedInWindow)
		}
	}
}

func TestAllow_SixthRejected(t *testing.T) {
	lim := ratelimit.New()
	for i := 0; i < 5; i++ {
		lim.Allow("bob")
	}
	r := lim.Allow("bob")
	if r.Allowed {
		t.Fatal("6th request should be rejected")
	}
	if r.RemainingInWindow != 0 {
		t.Errorf("remaining should be 0, got %d", r.RemainingInWindow)
	}
}

func TestAllow_IsolatedPerUser(t *testing.T) {
	lim := ratelimit.New()
	// Exhaust charlie
	for i := 0; i < 5; i++ {
		lim.Allow("charlie")
	}
	// dave should be unaffected
	r := lim.Allow("dave")
	if !r.Allowed {
		t.Fatal("dave should not be rate-limited by charlie's usage")
	}
}

func TestAllow_Concurrent(t *testing.T) {
	lim := ratelimit.New()
	accepted := 0
	var mu sync.Mutex
	var wg sync.WaitGroup

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := lim.Allow("concurrent-user")
			if r.Allowed {
				mu.Lock()
				accepted++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if accepted != ratelimit.MaxAccepted {
		t.Errorf("want exactly %d accepted, got %d", ratelimit.MaxAccepted, accepted)
	}
}

func TestStats_Counts(t *testing.T) {
	lim := ratelimit.New()
	lim.Allow("u1")
	lim.Allow("u1")
	lim.Allow("u1")
	lim.Allow("u1")
	lim.Allow("u1")
	lim.Allow("u1") // rejected

	users, global := lim.Stats()
	s := users["u1"]
	if s.AcceptedInWindow != 5 {
		t.Errorf("want 5 accepted, got %d", s.AcceptedInWindow)
	}
	if s.RejectedTotal != 1 {
		t.Errorf("want 1 rejected, got %d", s.RejectedTotal)
	}
	if global.UniqueUsers != 1 {
		t.Errorf("want 1 user, got %d", global.UniqueUsers)
	}
	_ = time.Now() // ensure time package is used if needed
}
