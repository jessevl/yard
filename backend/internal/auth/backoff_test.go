// @file backoff_test.go
// @description Tests for the per-name sign-in backoff: free tries, growing waits, the cap, no lockout, reset on success.
package auth

import (
	"testing"
	"time"
)

func TestBackoffGrowsAndEnds(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	b := NewBackoff(func() time.Time { return now })
	for i := 0; i < backoffFree; i++ {
		if w := b.Wait("Mia"); w != 0 {
			t.Fatalf("try %d must be free, waits %v", i, w)
		}
		b.Fail("Mia")
	}
	if w := b.Wait("mia "); w != 0 {
		// Four wrong tries are still free; the fifth is checked and then the name waits.
		t.Fatalf("after %d fails: %v", backoffFree, w)
	}
	b.Fail("Mia")
	if w := b.Wait("MIA"); w != 2*time.Second {
		t.Fatalf("after the fifth wrong try the wait is 2s, got %v", w)
	}
	// Another name is not slowed down.
	if w := b.Wait("other"); w != 0 {
		t.Fatalf("other name waits %v", w)
	}
	now = now.Add(2 * time.Second)
	if w := b.Wait("mia"); w != 0 {
		t.Fatalf("the wait ends by itself: %v", w)
	}
	b.Fail("mia")
	if w := b.Wait("mia"); w != 4*time.Second {
		t.Fatalf("the next wait doubles: %v", w)
	}
	for i := 0; i < 20; i++ {
		now = now.Add(time.Hour / 100)
		b.Fail("mia")
	}
	if w := b.Wait("mia"); w > backoffMax {
		t.Fatalf("the wait is capped, got %v", w)
	}
}

func TestBackoffResetAndQuiet(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	b := NewBackoff(func() time.Time { return now })
	for i := 0; i < 6; i++ {
		b.Fail("mia")
	}
	if b.Wait("mia") == 0 {
		t.Fatal("expected a wait")
	}
	b.Reset("mia")
	if b.Wait("mia") != 0 {
		t.Fatal("a right sign-in clears the wait")
	}
	for i := 0; i < 6; i++ {
		b.Fail("mia")
	}
	now = now.Add(11 * time.Minute)
	b.Fail("mia")
	if w := b.Wait("mia"); w != 0 {
		t.Fatalf("a quiet name starts over, got %v", w)
	}
}

func TestBackoffSweepRemovesOldEntries(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	b := NewBackoff(func() time.Time { return now })
	for i := 0; i < 300; i++ {
		b.Fail(NameKey("old" + string(rune('a'+i%26)) + string(rune('a'+i/26))))
	}
	if len(b.names) < 300 {
		t.Fatalf("setup: %d", len(b.names))
	}
	now = now.Add(backoffQuiet + time.Second)
	b.Fail(NameKey("fresh"))
	if len(b.names) != 1 {
		t.Fatalf("the sweep keeps only recent entries, have %d", len(b.names))
	}
}
