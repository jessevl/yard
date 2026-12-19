// @file repair.go
// @description Start-up repair of an app Yard left half recreated: for each note still in the database it removes the project's never-started leftover containers, brings the app up again with its compose files as they stand, rolls an update back when that fails, and says in plain words what happened.
// Used by: internal/server, once, after Docker answers.
//
// Only what Yard proved it interrupted itself is touched: no note, no action. The note is deleted before the single attempt, so a repair that is itself killed or fails never repeats on the next start.
package recreate

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"yard/internal/activity"
	"yard/internal/audit"
	"yard/internal/compose"
	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/notify"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// KindRepair is the job kind of a repair; it holds the same app lock as every other operation on the app.
const KindRepair = "app.repair"

// strayName is compose's temporary name for a container it is about to replace: the first 12 hex digits of the old
// container's id, an underscore, then the usual <project>-<service>-<n>.
var strayName = regexp.MustCompile(`^[0-9a-f]{12}_`)

// Notifier sends a notification; *notify.Service implements it.
type Notifier interface{ Enqueue(notify.Message) }

// Repairer finishes or undoes the recreates a stopped Yard left behind.
type Repairer struct {
	App    core.App
	Store  *Store
	Docker docker.Engine
	Exec   hostexec.Runner // the local runner that drives the bundled compose
	Jobs   *jobs.Runner
	// Notifier is optional.
	Notifier Notifier
	// Known says whether slug is still an app Yard manages; a note for an app that is gone is dropped.
	Known func(slug string) bool
	// Name is the app's display name; nil uses the slug.
	Name func(slug string) string
	// Rollback undoes a failed finish: the updates package restores the images the note kept. Nil means no rollback.
	Rollback func(ctx context.Context, j *jobs.Job, in Intent) error
	// Settled is told the outcome of a repaired install or settings change, so the app's record leaves "deploying".
	Settled func(slug string, ok bool)
	// HealthTimeout bounds `up --wait`; default 5 minutes.
	HealthTimeout time.Duration
	// Pinned says whether dir holds a rollback pin; default compose.HasPin.
	Pinned func(dir string) bool
}

// Run waits for Docker, then repairs every note, one job per app so each app is owned by one operation at a time.
// It returns when the jobs are queued; an error means Docker never answered and the notes stay for the next start.
func (r *Repairer) Run(ctx context.Context) error {
	pending, err := r.Store.Pending()
	if err != nil || len(pending) == 0 {
		return err
	}
	if err := r.waitDocker(ctx); err != nil {
		return err
	}
	for _, in := range pending {
		if _, err := r.Jobs.Start("system", KindRepair, "app:"+in.Slug, func(ctx context.Context, j *jobs.Job) error {
			return r.repair(ctx, j, in)
		}); err != nil {
			r.App.Logger().Error("recreate: could not start the repair", "app", in.Slug, "error", err)
		}
	}
	return nil
}

func (r *Repairer) waitDocker(ctx context.Context) error {
	for i := 0; ; i++ {
		if _, err := r.Docker.Version(ctx); err == nil {
			return nil
		} else if i >= 60 {
			return fmt.Errorf("docker did not answer: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
}

// phrases are the words a message uses per operation: what Yard was doing, and what finishing it means.
var phrases = map[string][2]string{
	OpUpdate:   {"updating %s", "finished the update"},
	OpRollback: {"going back to an earlier version of %s", "finished going back"},
	OpSettings: {"changing the settings of %s", "finished the change"},
	OpInstall:  {"installing %s", "finished installing it"},
	OpRecreate: {"restarting %s", "finished restarting it"},
}

func (r *Repairer) name(slug string) string {
	if r.Name != nil {
		if n := r.Name(slug); n != "" {
			return n
		}
	}
	return slug
}

func (r *Repairer) repair(ctx context.Context, j *jobs.Job, in Intent) error {
	// One attempt per note: strike it out first.
	if err := r.Store.Forget(in.ID); err != nil {
		return fmt.Errorf("clear the note: %w", err)
	}
	name := r.name(in.Slug)
	ph, ok := phrases[in.Op]
	if !ok {
		ph = phrases[OpRecreate]
	}
	doing := fmt.Sprintf(ph[0], name)
	if r.Known != nil && !r.Known(in.Slug) {
		j.Logf("%s is no longer an app of this Yard; nothing to repair.", in.Slug)
		return nil
	}
	if in.Project == "" || in.Project == "yard" {
		return nil
	}
	removed, err := r.removeStrays(ctx, j, in.Project)
	if err != nil {
		return r.report(in, activity.Failed, fmt.Sprintf("Yard was stopped while it was %s and could not start %s again: %s. Open %s on the Apps page to start it.", doing, name, err, name), err)
	}
	if !in.WasRunning {
		// The interrupted recreate may have started some of the app's containers before Yard was stopped; the app was stopped on purpose.
		stopped, err := r.stopStarted(ctx, j, in)
		if err != nil {
			return r.report(in, activity.Failed, fmt.Sprintf("Yard was stopped while it was %s. %s was stopped before, but Yard could not stop what the interrupted step had started: %s. Open %s on the Apps page to stop it.", doing, name, err, name), err)
		}
		removed += stopped
		if removed > 0 {
			j.Logf("%s was stopped before; it stays stopped.", name)
		}
		return r.report(in, activity.Info, fmt.Sprintf("Yard was stopped while it was %s. %s was stopped before, so it stays stopped.", doing, name), nil)
	}

	// An update clears an earlier pin before it recreates, so a pin found now was written by the update's own way back:
	// the update had failed and Yard was stopped while it was putting the old images back. `up` under that pin ends there.
	wentBack := in.Op == OpUpdate && r.pinned(in.Dir)
	upErr := r.up(ctx, j, in)
	if upErr == nil {
		r.settled(in, true)
		if wentBack {
			return r.report(in, activity.Watch, fmt.Sprintf("Yard was stopped while it was %s. The update had not worked, so %s is back on the version before.", doing, name), nil)
		}
		return r.report(in, activity.Watch, fmt.Sprintf("Yard was stopped while it was %s. It %s when it started again.", doing, ph[1]), nil)
	}
	j.Logf("Finishing failed: %v", upErr)
	if in.Op == OpUpdate && len(in.Before) > 0 && r.Rollback != nil {
		rb := context.WithoutCancel(ctx)
		if rbErr := r.Rollback(rb, j, in); rbErr == nil {
			r.settled(in, true)
			return r.report(in, activity.Watch, fmt.Sprintf("Yard was stopped while it was %s. It could not finish; %s is back on the version before.", doing, name), nil)
		} else {
			j.Logf("Going back failed: %v", rbErr)
			upErr = errors.Join(upErr, rbErr)
		}
	}
	r.settled(in, false)
	return r.report(in, activity.Failed, fmt.Sprintf("Yard was stopped while it was %s and could not start %s again: %s. Open %s on the Apps page to start it.", doing, name, firstLine(upErr), name), upErr)
}

func (r *Repairer) pinned(dir string) bool {
	if r.Pinned != nil {
		return r.Pinned(dir)
	}
	return compose.HasPin(dir)
}

func (r *Repairer) settled(in Intent, ok bool) {
	if r.Settled != nil && (in.Op == OpInstall || in.Op == OpSettings) {
		r.Settled(in.Slug, ok)
	}
}

// removeStrays removes the project's containers that never ran and still carry compose's temporary name. Anything
// else, in this project or another, stays.
func (r *Repairer) removeStrays(ctx context.Context, j *jobs.Job, project string) (int, error) {
	cs, err := r.Docker.Containers(ctx)
	if err != nil {
		return 0, fmt.Errorf("list containers: %w", err)
	}
	n := 0
	for _, c := range cs {
		if c.Labels[docker.LabelProject] != project || c.State != "created" || !strayName.MatchString(c.Name()) {
			continue
		}
		j.Logf("Removing %s, left over from the interrupted recreate.", c.Name())
		if err := r.Docker.RemoveContainer(ctx, c.ID, docker.RemoveOptions{}); err != nil {
			return n, fmt.Errorf("remove %s: %w", c.Name(), err)
		}
		n++
	}
	return n, nil
}

// stopStarted stops the containers the interrupted recreate started in an app that was stopped: the project's own
// containers (never a one-off) that run now and started after the note was written. The start time is the proof, as the
// note is for the rest: a container that ran before the note is not the recreate's (the note's "was stopped" comes from
// one listing, which reads as stopped when the engine did not answer), and Yard must never stop an app on a guess. A
// container whose start time cannot be read is left alone.
func (r *Repairer) stopStarted(ctx context.Context, j *jobs.Job, in Intent) (int, error) {
	if in.Started.IsZero() {
		return 0, nil
	}
	cs, err := r.Docker.Containers(ctx)
	if err != nil {
		return 0, fmt.Errorf("list containers: %w", err)
	}
	n := 0
	for _, c := range cs {
		if c.Labels[docker.LabelProject] != in.Project || c.Labels[docker.LabelOneoff] == "True" || (c.State != "running" && c.State != "restarting") {
			continue
		}
		d, err := r.Docker.Inspect(ctx, c.ID)
		if err != nil {
			j.Logf("Left %s running: Yard could not read when it started (%v).", c.Name(), err)
			continue
		}
		if d.State.StartedAt.Before(in.Started) {
			j.Logf("Left %s running: it ran before this step began.", c.Name())
			continue
		}
		j.Logf("Stopping %s, started by the interrupted step in an app that was stopped.", c.Name())
		if err := r.Docker.StopContainer(ctx, c.ID, 0); err != nil {
			return n, fmt.Errorf("stop %s: %w", c.Name(), err)
		}
		n++
	}
	return n, nil
}

func (r *Repairer) up(ctx context.Context, j *jobs.Job, in Intent) error {
	wait := r.HealthTimeout
	if wait <= 0 {
		wait = 5 * time.Minute
	}
	argv := []string{"compose", "-p", in.Project, "--project-directory", in.Dir}
	files := in.Files
	if len(files) == 0 && in.Dir != "" {
		files = []string{path.Join(in.Dir, "compose.yml")}
	}
	for _, f := range compose.WithPin(in.Dir, files, r.pinned(in.Dir)) {
		argv = append(argv, "-f", f)
	}
	argv = append(argv, "up", "-d", "--wait", "--wait-timeout", strconv.Itoa(int(wait/time.Second)))
	cmd := hostexec.Cmd{Name: "docker", Args: argv, Actor: "job:" + j.ID}
	j.Logf("$ %s", cmd.Line())
	res, err := r.Exec.Run(ctx, cmd)
	if out := strings.TrimSpace(string(res.Stdout) + "\n" + string(res.Stderr)); out != "" {
		j.Logf("%s", out)
	}
	if err != nil {
		var ee *hostexec.ExitError
		if errors.As(err, &ee) && strings.TrimSpace(ee.Stderr) != "" {
			return errors.New(lastLine(ee.Stderr))
		}
		return err
	}
	return nil
}

// report writes the one audit record, the activity line and the notification, and returns cause so a failed repair shows as a failed job.
func (r *Repairer) report(in Intent, level activity.Level, title string, cause error) error {
	if err := audit.Log(r.App, audit.Entry{Actor: "system", Action: "app.repair", Target: in.Slug, Detail: map[string]any{"op": in.Op, "result": string(level), "message": title}}); err != nil {
		r.App.Logger().Error("audit", "action", "app.repair", "app", in.Slug, "error", err)
	}
	if _, err := activity.Record(r.App, activity.Event{Kind: "app.repair", Level: level, Title: title, Link: "/apps/" + in.Slug, Actor: "system"}); err != nil {
		r.App.Logger().Error("activity for repair", "app", in.Slug, "error", err)
	}
	if r.Notifier != nil && level != activity.Info {
		m := notify.Message{Group: "repair:" + in.Slug, Title: title, Link: "/apps/" + in.Slug}
		if level == activity.Failed {
			m.Level = notify.LevelFailed
		} else {
			// Told once, not an alert that stays open: the app is running again.
			m.Level, m.Resolved = notify.LevelWatch, true
		}
		r.Notifier.Enqueue(m)
	}
	return cause
}

func firstLine(err error) string { return lastLine(err.Error()) }

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}
