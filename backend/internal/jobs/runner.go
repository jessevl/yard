// @file runner.go
// @description Long-running jobs (deploy, update, apt, backup): a record in `jobs`, a log file, throttled live progress, per-resource locks, cancellation and recovery after a restart.
// Used by: every package that starts work a person waits on (apps, updates, hostupdates, backups, accounts, disks).
//
// Locks: a job names the resource it changes ("app:<id>", "disk:<serial>"). A second job for a busy resource is
// queued, not refused: it waits as "queued" and starts when the jobs before it finish, in the order they were started.
// That way a scheduled backup and a person's update of the same app follow each other instead of one failing, and a
// queued job can still be cancelled before it runs. Jobs with an empty resource lock nothing and start at once.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"
)

// Status is where a job is in its life.
type Status string

// Job statuses, as stored in the `jobs` collection.
const (
	Queued    Status = "queued"
	Running   Status = "running"
	Succeeded Status = "succeeded"
	Failed    Status = "failed"
	Cancelled Status = "cancelled"
)

// Collection is the PocketBase collection jobs are stored in.
const Collection = "jobs"

// Messages recorded on jobs that a restart interrupted.
const (
	RestartedRunning = "Yard restarted while this ran"
	RestartedQueued  = "Yard restarted before this ran"
)

// ErrNotActive: the job is not queued or running (it finished, or it isn't this process's).
var ErrNotActive = errors.New("job is not queued or running")

// Func is the work a job does. It reports with Job.Logf and Job.Progress and must return soon after ctx is cancelled.
type Func func(ctx context.Context, j *Job) error

// Options configure a Runner.
type Options struct {
	// DataRoot holds the jobs/ log directory: /srv/yard in production. Empty means the parent of app.DataDir().
	DataRoot string
	// ProgressEvery is the least time between two progress saves of one job. Zero means one second.
	ProgressEvery time.Duration
	// FollowEvery is how often a followed log is polled for new lines. Zero means 250 ms.
	FollowEvery time.Duration
}

// Runner starts jobs and keeps track of the ones queued or running in this process.
type Runner struct {
	app    core.App
	dir    string
	every  time.Duration
	follow time.Duration

	mu sync.Mutex
	// lanes holds, per busy resource, the jobs waiting for it in order.
	lanes  map[string][]*Job
	active map[string]*Job
	wg     sync.WaitGroup
}

// New returns a runner and creates its log directory.
func New(app core.App, opts Options) (*Runner, error) {
	root := opts.DataRoot
	if root == "" {
		root = filepath.Dir(app.DataDir())
	}
	r := &Runner{
		app:    app,
		dir:    filepath.Join(root, "jobs"),
		every:  opts.ProgressEvery,
		follow: opts.FollowEvery,
		lanes:  map[string][]*Job{},
		active: map[string]*Job{},
	}
	if r.every <= 0 {
		r.every = time.Second
	}
	if r.follow <= 0 {
		r.follow = 250 * time.Millisecond
	}
	// 0700: logs describe the host (paths, package names, app settings) even with secrets masked.
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return nil, fmt.Errorf("jobs dir: %w", err)
	}
	return r, nil
}

// LogPath is where a job's log is written.
func (r *Runner) LogPath(id string) string { return filepath.Join(r.dir, id+".log") }

// Recover marks jobs a previous run of Yard left queued or running as failed. Call it once at start, before any job
// is started: their work died with the old process and nothing will finish them.
func (r *Runner) Recover() (int, error) {
	recs, err := r.app.FindAllRecords(Collection, dbx.In("status", string(Queued), string(Running)))
	if err != nil {
		return 0, fmt.Errorf("find interrupted jobs: %w", err)
	}
	now := types.NowDateTime()
	for _, rec := range recs {
		msg := RestartedRunning
		if rec.GetString("status") == string(Queued) {
			msg = RestartedQueued
		}
		rec.Set("status", string(Failed))
		rec.Set("error", msg)
		rec.Set("finished", now)
		if err := r.app.Save(rec); err != nil {
			return 0, fmt.Errorf("mark job %s failed: %w", rec.Id, err)
		}
		appendLine(r.LogPath(rec.Id), msg+".")
	}
	return len(recs), nil
}

// Start records a job and runs fn in the background, at once or after the jobs ahead of it on the same resource.
// actor is who asked, for the record ("user:<id>", "system").
func (r *Runner) Start(actor, kind, resource string, fn Func) (*Job, error) {
	col, err := r.app.FindCachedCollectionByNameOrId(Collection)
	if err != nil {
		return nil, fmt.Errorf("jobs: %w", err)
	}
	rec := core.NewRecord(col)
	rec.Id = core.GenerateDefaultRandomId()
	rec.Set("kind", kind)
	rec.Set("resource", resource)
	rec.Set("status", string(Queued))
	rec.Set("actor", actor)
	rec.Set("logPath", r.LogPath(rec.Id))

	log, err := os.OpenFile(r.LogPath(rec.Id), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("job log: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{ID: rec.Id, Kind: kind, Resource: resource, Actor: actor, r: r, rec: rec, log: log, fn: fn,
		ctx: ctx, cancel: cancel, done: make(chan struct{})}
	if err := r.app.Save(rec); err != nil {
		cancel()
		_ = log.Close()
		_ = os.Remove(r.LogPath(rec.Id))
		return nil, fmt.Errorf("save job %s: %w", kind, err)
	}

	r.mu.Lock()
	r.active[j.ID] = j
	r.wg.Add(1)
	if resource == "" {
		r.mu.Unlock()
		go r.run(j)
		return j, nil
	}
	ahead := len(r.lanes[resource])
	r.lanes[resource] = append(r.lanes[resource], j)
	r.mu.Unlock()
	if ahead == 0 {
		go r.run(j)
	} else {
		j.Logf("Waiting for %d earlier job(s) on %s.", ahead, resource)
	}
	return j, nil
}

// Cancel asks a job to stop. A queued job is cancelled at once; a running one has its context cancelled and is
// recorded as cancelled when its function returns.
func (r *Runner) Cancel(id string) error {
	r.mu.Lock()
	j, ok := r.active[id]
	if !ok {
		r.mu.Unlock()
		return fmt.Errorf("cancel %s: %w", id, ErrNotActive)
	}
	j.cancelAsked = true
	j.stopRequested = true
	// A job still waiting in its lane (not first) never started: take it out and finish it here.
	if lane := r.lanes[j.Resource]; j.Resource != "" && len(lane) > 0 && lane[0] != j {
		for i, w := range lane {
			if w == j {
				r.lanes[j.Resource] = append(lane[:i:i], lane[i+1:]...)
				break
			}
		}
		delete(r.active, id)
		r.mu.Unlock()
		j.Logf("Cancelled before it started.")
		j.finish(Cancelled, "")
		r.wg.Done()
		return nil
	}
	r.mu.Unlock()
	j.cancel()
	return nil
}

// Done returns a channel closed when the job has finished, or an already closed one for a job that isn't active here.
func (r *Runner) Done(id string) <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if j, ok := r.active[id]; ok {
		return j.done
	}
	c := make(chan struct{})
	close(c)
	return c
}

// Shutdown cancels every active job and waits for them to finish or for ctx to end.
func (r *Runner) Shutdown(ctx context.Context) error {
	r.mu.Lock()
	for _, j := range r.active {
		j.cancelAsked = true
		j.cancel()
	}
	r.mu.Unlock()
	waited := make(chan struct{})
	go func() { r.wg.Wait(); close(waited) }()
	select {
	case <-waited:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("jobs shutdown: %w", ctx.Err())
	}
}

// run executes a job, records its outcome, then starts the next job in its lane.
func (r *Runner) run(j *Job) {
	defer r.wg.Done()
	if j.ctx.Err() != nil {
		// Cancelled by Shutdown while it waited for its lane.
		j.finish(Cancelled, "")
	} else {
		j.begin()
		err := j.call()
		r.mu.Lock()
		asked := j.cancelAsked
		r.mu.Unlock()
		switch {
		case err == nil:
			j.Logf("Finished.")
			j.finish(Succeeded, "")
		case asked && j.ctx.Err() != nil:
			j.Logf("Cancelled.")
			j.finish(Cancelled, "")
		default:
			j.Logf("Failed: %s", err)
			j.finish(Failed, err.Error())
		}
	}

	r.mu.Lock()
	delete(r.active, j.ID)
	var next *Job
	if j.Resource != "" {
		lane := r.lanes[j.Resource]
		if len(lane) > 0 && lane[0] == j {
			lane = lane[1:]
		}
		if len(lane) == 0 {
			delete(r.lanes, j.Resource)
		} else {
			r.lanes[j.Resource] = lane
			next = lane[0]
		}
	}
	r.mu.Unlock()
	if next != nil {
		go r.run(next)
	}
}

// appendLine adds a line to a log file that may not exist; a log is a convenience, so failures are ignored.
func appendLine(path, msg string) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s %s\n", stamp(), msg)
}

func stamp() string { return time.Now().UTC().Format("2006-01-02T15:04:05Z") }
