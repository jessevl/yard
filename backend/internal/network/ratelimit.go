// @file ratelimit.go
// @description What Yard can do about failed sign-ins on public routes without a rate-limit module in the proxy: it slows down failed forward-auth attempts per client address.
// Used by: verify.go.
//
// The gap, stated plainly. Caddy has no rate limiter of its own; one exists only as a third-party module, and the proxy
// image adds no module except the DNS providers. So failed sign-ins to an
// app's *own* login page cannot be slowed down here. They are the app's job, which is why the checklist asks for an
// app with its own login and shows the rate-limit item as unavailable. What Yard does cover is its own sign-in in
// front of an app (forward auth): an address that presents bad credentials too often is answered 429 for a while.
package network

import (
	"sync"
	"time"
)

const (
	failLimit  = 10
	failWindow = 5 * time.Minute
)

// failLimiter counts failed attempts per key in a sliding window.
type failLimiter struct {
	mu    sync.Mutex
	now   func() time.Time
	fails map[string][]time.Time
}

func newFailLimiter(now func() time.Time) *failLimiter {
	return &failLimiter{now: now, fails: map[string][]time.Time{}}
}

func (l *failLimiter) recent(key string) []time.Time {
	cutoff := l.now().Add(-failWindow)
	ts := l.fails[key]
	kept := ts[:0]
	for _, t := range ts {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(l.fails, key)
		return nil
	}
	l.fails[key] = kept
	return kept
}

// Blocked reports whether key has failed too often.
func (l *failLimiter) Blocked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(key)) >= failLimit
}

// Fail records one failed attempt.
func (l *failLimiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.fails) > 10000 {
		l.fails = map[string][]time.Time{} // a spray of addresses: start over rather than grow without bound
	}
	l.fails[key] = append(l.recent(key), l.now())
}
