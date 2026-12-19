// @file cleanup.go
// @description Test support: stop a runner's jobs before the test's database goes away.
// Used by: the test harnesses of every package that starts jobs.
package jobs

import (
	"context"
	"time"
)

// TestingT is the part of *testing.T that ShutdownOnCleanup needs.
type TestingT interface {
	Cleanup(func())
	Errorf(format string, args ...any)
}

// ShutdownOnCleanup cancels the runner's jobs and waits for them, final save included, when the test ends.
// Call it right after New inside the testutil.NewServer setup: that app's cleanup is registered before setup runs,
// and cleanups run last-in-first-out, so this one runs first. Without it a job goroutine can save its record
// after the temporary database was closed, which panics inside PocketBase.
func (r *Runner) ShutdownOnCleanup(t TestingT) {
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := r.Shutdown(ctx); err != nil {
			t.Errorf("%v", err)
		}
	})
}
