// @file backoff.go
// @description Slows down failed sign-ins per account name: after a few wrong tries the name must wait before the next try, a little longer each time, up to a minute. There is no lockout: the wait ends by itself, a right answer after it signs in, and a stranger who keeps guessing a name can delay the owner by one minute at most.
// Used by: service.go (login).
//
// It counts only sign-ins on the sign-in name or from public client addresses, so failures from outside never delay a
// sign-in at home or on Tailscale. Callers key it with AccountKey (the resolved account, so name and e-mail share a
// counter) or NameKey (an unknown name).
//
// The name is whatever was typed, whether or not such an account exists, so the answer never tells which names are real.
// A try that is refused for waiting does not count as a failure and does not push the wait further out; only tries that
// were actually checked do. That keeps the wait from growing without end under a flood.
package auth

import (
	"strings"
	"sync"
	"time"
)

const (
	// backoffFree is how many wrong tries a name gets before it must wait.
	backoffFree = 4
	// backoffMax is the longest wait.
	backoffMax = time.Minute
	// backoffQuiet is how long a name must be left alone to start over.
	backoffQuiet = 10 * time.Minute
)

type nameFailures struct {
	count int
	last  time.Time
}

// Backoff tracks failed sign-ins per name.
type Backoff struct {
	mu    sync.Mutex
	now   func() time.Time
	names map[string]nameFailures
}

// NewBackoff returns a tracker; now is time.Now outside tests.
func NewBackoff(now func() time.Time) *Backoff {
	return &Backoff{now: now, names: map[string]nameFailures{}}
}

// AccountKey is the key of a resolved account: its name and its e-mail address share the one counter.
func AccountKey(id string) string { return "id:" + id }

// NameKey is the key of a typed name that is no account.
func NameKey(name string) string { return "name:" + name }

func backoffKey(name string) string {
	k := strings.ToLower(strings.TrimSpace(name))
	if len(k) > 80 {
		k = k[:80]
	}
	return k
}

// delay is the wait after count failures: 2 s after the fifth wrong try, then doubling, up to a minute.
func delay(count int) time.Duration {
	if count <= backoffFree {
		return 0
	}
	d := 2 * time.Second << (count - backoffFree - 1)
	if d <= 0 || d > backoffMax {
		return backoffMax
	}
	return d
}

// Wait returns how long name must still wait before it may be tried, or 0.
func (b *Backoff) Wait(name string) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	f, ok := b.names[backoffKey(name)]
	if !ok {
		return 0
	}
	left := delay(f.count) - b.now().Sub(f.last)
	if left <= 0 {
		// A name that was quiet for a long time starts over.
		if b.now().Sub(f.last) > backoffQuiet {
			delete(b.names, backoffKey(name))
		}
		return 0
	}
	return left
}

// Fail records one checked, wrong try.
func (b *Backoff) Fail(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sweepLocked()
	if len(b.names) > 10000 {
		b.names = map[string]nameFailures{} // a spray of names: start over rather than grow without bound
	}
	k := backoffKey(name)
	f := b.names[k]
	if b.now().Sub(f.last) > backoffQuiet {
		f.count = 0
	}
	b.names[k] = nameFailures{count: f.count + 1, last: b.now()}
}

// sweepLocked drops entries that were quiet long enough to start over, so memory stays bounded. It runs on Fail, and
// only once the table has some size, as grantStore does.
func (b *Backoff) sweepLocked() {
	if len(b.names) < 256 {
		return
	}
	for k, f := range b.names {
		if b.now().Sub(f.last) > backoffQuiet {
			delete(b.names, k)
		}
	}
}

// Reset forgets a name after a right sign-in.
func (b *Backoff) Reset(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.names, backoffKey(name))
}
