// Package ratelimit implements a sliding-window (log) rate limiter.
//
// Each accepted request timestamp is stored in a ring-like slice.  On every
// Allow call we evict entries older than the window before counting, giving
// exact per-user semantics without the boundary inaccuracy of a fixed window.
//
// Concurrency model
// -----------------
//   - A single RWMutex guards the top-level entries map (readers share,
//     writers promote to exclusive for map insertion only).
//   - Each userEntry has its own Mutex, so two users never contend with each
//     other and a reader of the map never blocks an Allow call for a different
//     user.
package ratelimit

import (
	"sync"
	"time"
)

const (
	// WindowDuration is the rolling window length.
	WindowDuration = time.Minute
	// MaxAccepted is the maximum accepted requests per user per window.
	MaxAccepted = 5
)

// userEntry holds the per-user mutable state.
type userEntry struct {
	mu            sync.Mutex
	acceptedTimes []time.Time // timestamps of accepted requests in the current window
	rejectedTotal int         // cumulative rejected count (never resets)
}

// Limiter is a concurrent-safe, sliding-window rate limiter.
type Limiter struct {
	mu      sync.RWMutex
	entries map[string]*userEntry
}

// New constructs a ready-to-use Limiter.
func New() *Limiter {
	return &Limiter{entries: make(map[string]*userEntry)}
}

// getOrCreate returns the entry for userID, creating it if absent.
// Double-checked locking avoids a write-lock when the entry already exists.
func (l *Limiter) getOrCreate(userID string) *userEntry {
	l.mu.RLock()
	e, ok := l.entries[userID]
	l.mu.RUnlock()
	if ok {
		return e
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok = l.entries[userID]; ok { // re-check inside write lock
		return e
	}
	e = &userEntry{}
	l.entries[userID] = e
	return e
}

// AllowResult is returned by Allow.
type AllowResult struct {
	Allowed          bool
	AcceptedInWindow int
	RemainingInWindow int
}

// Allow decides whether a request from userID is accepted.
// It is safe to call concurrently for any combination of user IDs.
func (l *Limiter) Allow(userID string) AllowResult {
	e := l.getOrCreate(userID)

	e.mu.Lock()
	defer e.mu.Unlock()

	now := time.Now()
	cutoff := now.Add(-WindowDuration)

	// Evict expired timestamps in-place (no allocation for the common path).
	valid := e.acceptedTimes[:0]
	for _, t := range e.acceptedTimes {
		if t.After(cutoff) {
			valid = append(valid, t)
		}
	}
	e.acceptedTimes = valid

	count := len(e.acceptedTimes)

	if count < MaxAccepted {
		e.acceptedTimes = append(e.acceptedTimes, now)
		return AllowResult{
			Allowed:           true,
			AcceptedInWindow:  count + 1,
			RemainingInWindow: MaxAccepted - (count + 1),
		}
	}

	e.rejectedTotal++
	return AllowResult{
		Allowed:           false,
		AcceptedInWindow:  count,
		RemainingInWindow: 0,
	}
}

// UserStats is the per-user snapshot returned by Stats.
type UserStats struct {
	AcceptedInWindow  int `json:"accepted_in_window"`
	RemainingInWindow int `json:"remaining_in_window"`
	RejectedTotal     int `json:"rejected_total"`
}

// GlobalStats aggregates across all users.
type GlobalStats struct {
	UniqueUsers            int `json:"unique_users"`
	TotalAcceptedInWindow  int `json:"total_accepted_in_window"`
	TotalRejectedAllTime   int `json:"total_rejected_all_time"`
}

// Stats returns a per-user snapshot and global totals.
// Counts are computed against the current rolling window.
func (l *Limiter) Stats() (map[string]UserStats, GlobalStats) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	now := time.Now()
	cutoff := now.Add(-WindowDuration)

	out := make(map[string]UserStats, len(l.entries))
	var global GlobalStats

	for uid, e := range l.entries {
		e.mu.Lock()
		inWindow := 0
		for _, t := range e.acceptedTimes {
			if t.After(cutoff) {
				inWindow++
			}
		}
		rejected := e.rejectedTotal
		e.mu.Unlock()

		remaining := MaxAccepted - inWindow
		if remaining < 0 {
			remaining = 0
		}
		out[uid] = UserStats{
			AcceptedInWindow:  inWindow,
			RemainingInWindow: remaining,
			RejectedTotal:     rejected,
		}
		global.TotalAcceptedInWindow += inWindow
		global.TotalRejectedAllTime += rejected
	}

	global.UniqueUsers = len(l.entries)
	return out, global
}
