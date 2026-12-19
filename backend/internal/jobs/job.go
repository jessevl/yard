// @file job.go
// @description One job while it lives in this process: its log file, throttled progress saves and live updates on the realtime topic jobs/<id>.
package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/routine"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/subscriptions"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/auth"
)

// Job is a running or queued job, handed to its Func.
type Job struct {
	ID       string
	Kind     string
	Resource string
	Actor    string

	r      *Runner
	fn     Func
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	// cancelAsked is set (under Runner.mu) by Cancel and Shutdown, to tell a cancellation from a failure.
	cancelAsked bool
	// stopRequested is set (under Runner.mu) by Cancel only: a person stopped the job, Yard did not shut down.
	stopRequested bool

	mu       sync.Mutex
	rec      *core.Record
	log      *os.File
	lastSave time.Time
	pending  *time.Timer
	ended    bool
}

// StopRequested reports whether a person cancelled the job (Cancel), as opposed to Yard shutting down. A job whose
// work is due again after an interrupted run (a scheduled backup) uses it to wait for its next time only when a person
// stopped it.
func (j *Job) StopRequested() bool {
	if j.r == nil {
		return false
	}
	j.r.mu.Lock()
	defer j.r.mu.Unlock()
	return j.stopRequested
}

// Logf appends a timestamped line to the job's log. Callers mask secrets before they reach it: the log is shown to
// admins as is. A line that can't be written is dropped rather than failing the job.
func (j *Job) Logf(format string, args ...any) {
	msg := strings.TrimRight(fmt.Sprintf(format, args...), "\n")
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.log == nil {
		return
	}
	for _, line := range strings.Split(msg, "\n") {
		_, _ = fmt.Fprintf(j.log, "%s %s\n", stamp(), strings.TrimRight(line, "\r"))
	}
}

// Progress records how far the job is (0–100) and its current step. Saves are throttled to one per
// Options.ProgressEvery; the latest values are always saved, at the latest that long after the call.
func (j *Job) Progress(percent float64, message string) {
	percent = max(0, min(100, percent))
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.ended {
		return
	}
	j.rec.Set("progress", percent)
	j.rec.Set("message", truncate(message, 500))
	wait := j.r.every - time.Since(j.lastSave)
	if wait <= 0 {
		j.saveLocked()
		return
	}
	if j.pending == nil {
		j.pending = time.AfterFunc(wait, func() {
			j.mu.Lock()
			defer j.mu.Unlock()
			j.pending = nil
			if !j.ended {
				j.saveLocked()
			}
		})
	}
}

// begin marks the job running.
func (j *Job) begin() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.rec.Set("status", string(Running))
	j.rec.Set("started", types.NowDateTime())
	j.saveLocked()
}

// call runs the job's function, turning a panic into a failure so one bad job can't take Yard down.
func (j *Job) call() (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v", p)
		}
	}()
	return j.fn(j.ctx, j)
}

// finish records the outcome, closes the log and wakes everyone waiting on Done.
func (j *Job) finish(status Status, errMsg string) {
	j.mu.Lock()
	if j.pending != nil {
		j.pending.Stop()
		j.pending = nil
	}
	j.ended = true
	j.rec.Set("status", string(status))
	if status == Succeeded {
		j.rec.Set("progress", 100)
	}
	j.rec.Set("error", truncate(errMsg, 2000))
	j.rec.Set("finished", types.NowDateTime())
	j.saveLocked()
	if j.log != nil {
		_ = j.log.Close()
		j.log = nil
	}
	j.mu.Unlock()
	j.cancel()
	close(j.done)
}

// saveLocked saves the record and broadcasts it. A failed save is written to the job's log: the job itself goes on,
// and its final save tries again.
func (j *Job) saveLocked() {
	j.lastSave = time.Now()
	if err := j.r.app.Save(j.rec); err != nil {
		if j.log != nil {
			_, _ = fmt.Fprintf(j.log, "%s Yard could not save this job's progress: %s\n", stamp(), err)
		}
		return
	}
	j.r.broadcast(j.rec)
}

// Topic is the realtime topic a job's updates are sent on.
func Topic(id string) string { return "jobs/" + id }

// broadcast sends a job's current state to admins subscribed to its topic. Custom topics carry no access rules of
// their own, so the auth check happens here: anyone can subscribe to any name, but only admins receive.
func (r *Runner) broadcast(rec *core.Record) {
	topic := Topic(rec.Id)
	data, err := json.Marshal(viewOf(rec))
	if err != nil {
		return
	}
	msg := subscriptions.Message{Name: topic, Data: data}
	for _, client := range r.app.SubscriptionsBroker().Clients() {
		if !client.HasSubscription(topic) || !isAdmin(client) {
			continue
		}
		routine.FireAndForget(func() { client.Send(msg) })
	}
}

func isAdmin(client subscriptions.Client) bool {
	rec, _ := client.Get(apis.RealtimeClientAuthKey).(*core.Record)
	return rec != nil && rec.Collection().Name == "users" && rec.GetString("role") == auth.RoleAdmin
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// Cut on a rune boundary so the stored text stays valid UTF-8.
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}
