// @file flow.go
// @description The update flow: record the images that run now, change the image tag of a version move in the compose file (moves.go), pull, recreate the changed services and wait for health; on failure go back to the recorded images. Also the manual rollback from History.
// Used by: api.go (user-started runs), schedule.go (the patch policy).
//
// Every compose command goes through a hostexec.Runner (the bundled docker CLI, local mode). The app's lock is
// the jobs resource "app:<slug>", so an update never overlaps a deploy, restart or another update of the same app.
// The pre-update backup and the database restore are a hook that does nothing unless a backup is wired in (BackupHook).
package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/activity"
	"yard/internal/audit"
	"yard/internal/compose"
	"yard/internal/diskguard"
	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/notify"
	"yard/internal/recreate"
)

// Job kinds, as the jobs table records them.
const (
	KindUpdate   = "app.update"
	KindRollback = "app.rollback"
)

// DefaultHealthTimeout is how long an update waits for containers to become healthy.
const DefaultHealthTimeout = 5 * time.Minute

// BackupHook is where the pre-update backup plugs in. Before runs after the images are known and before anything
// is pulled; its restore point is stored with the run. Restore runs after an automatic rollback has put the old
// images back.
type BackupHook interface {
	Before(ctx context.Context, slug string, log func(format string, args ...any)) (restorePoint string, err error)
	Restore(ctx context.Context, slug, restorePoint string, log func(format string, args ...any)) error
}

type noBackup struct{}

func (noBackup) Before(context.Context, string, func(string, ...any)) (string, error) { return "", nil }
func (noBackup) Restore(context.Context, string, string, func(string, ...any)) error  { return nil }

// Notifier sends a notification; *notify.Service implements it.
type Notifier interface {
	Enqueue(notify.Message)
}

// Options configure an Updater.
type Options struct {
	App     core.App
	Docker  docker.Engine
	Exec    hostexec.Runner
	Jobs    *jobs.Runner
	Checker *Checker
	// Backup is the pre-update backup hook; nil does nothing.
	Backup BackupHook
	// Notifier is told how each run ended; nil sends nothing.
	Notifier Notifier
	// AppsDir is where the app directories live; default /srv/yard/apps.
	AppsDir string
	// FilePath maps a host path to the path Yard opens it by. Nil is the identity (production: /srv/yard is mounted at
	// the same path in the container). The example box maps it under its scratch root, so nothing touches /srv/yard.
	FilePath func(string) string
	// HealthTimeout is how long to wait for health after recreating; default 5 minutes.
	HealthTimeout time.Duration
	Now           func() time.Time
	// DiskGuard names the unmounted disks that hold the app's bind sources; an update or rollback is refused (409)
	// while any is missing, because recreating onto an empty mount point would start the app on the system disk.
	DiskGuard diskguard.Func
	// Intents records a recreate before it runs, so a Yard that is stopped in the middle can finish or undo it. Nil records nothing.
	Intents *recreate.Store
}

// real is the path Yard opens a host path by.
func (u *Updater) real(p string) string {
	if u.o.FilePath == nil || p == "" {
		return p
	}
	return u.o.FilePath(p)
}

// composeFile returns the compose file in dir as a host path, or "" when there is none.
func (u *Updater) composeFile(dir string) string {
	f := composeFile(u.real(dir))
	if f == "" {
		return ""
	}
	return filepath.Join(dir, filepath.Base(f))
}

// guard checks the disks of the app's compose file.
func (u *Updater) guard(t target) error {
	b, err := os.ReadFile(u.real(u.composeFile(t.dir)))
	if err != nil {
		return nil
	}
	return u.o.DiskGuard.Check(compose.BindPaths(string(b), t.dir))
}

// Updater runs updates and rollbacks as jobs.
type Updater struct {
	o Options
}

// NewUpdater returns an updater.
func NewUpdater(o Options) *Updater {
	if o.Backup == nil {
		o.Backup = noBackup{}
	}
	if o.AppsDir == "" {
		o.AppsDir = docker.AppsDir
	}
	if o.HealthTimeout <= 0 {
		o.HealthTimeout = DefaultHealthTimeout
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Updater{o: o}
}

// Who asked for a run, for the job and the audit record.
type Who struct {
	// Actor is "user:<id>" or "schedule:updates".
	Actor string
	IP    string
}

var (
	// ErrBusy: an update or rollback of this app is already queued or running.
	ErrBusy = errors.New("an update of this app is already running")
	// ErrNoVersion: the History record does not exist for this app.
	ErrNoVersion = errors.New("no such version")
	// ErrImagesGone: the images a rollback needs are no longer on the box.
	ErrImagesGone = errors.New("the images of that version are no longer on this box")
)

// Busy reports whether an update or rollback job of slug is queued or running.
func (u *Updater) Busy(slug string) bool {
	var recs []*core.Record
	err := u.o.App.RecordQuery(jobs.Collection).
		AndWhere(dbx.In("status", "queued", "running")).
		AndWhere(dbx.HashExp{"resource": resource(slug)}).All(&recs)
	if err != nil {
		return false
	}
	for _, r := range recs {
		if k := r.GetString("kind"); k == KindUpdate || k == KindRollback {
			return true
		}
	}
	return false
}

func resource(slug string) string { return "app:" + slug }

// StartUpdateWith queues an update of slug. The app must be deployed (containers exist) and have its compose file.
// limit bounds the version moves: a plain update passes LimitUpdate, the patch policy LimitPatch, the explicit
// major update LimitMajor (ErrNoMajor when there is none).
func (u *Updater) StartUpdateWith(who Who, slug string, limit Limit) (*jobs.Job, error) {
	t, err := u.preflight(context.Background(), slug)
	if err != nil {
		return nil, err
	}
	if u.Busy(slug) {
		return nil, ErrBusy
	}
	if err := u.guard(t); err != nil {
		return nil, err
	}
	moves, err := u.planMoves(slug, limit)
	if err != nil {
		return nil, err
	}
	var detail map[string]any
	if len(moves) > 0 {
		detail = map[string]any{"moves": moves}
	}
	u.audit(who, "app.update", slug, detail)
	return u.o.Jobs.Start(who.Actor, KindUpdate, resource(slug), func(ctx context.Context, j *jobs.Job) error {
		return u.runUpdate(ctx, j, who, t, moves)
	})
}

// StartRollback queues a return to the images an earlier run started from (the "from" of History record versionID).
// With restoreData the app's data goes back to the pre-update backup of that run too (when the run made one): the
// older images often cannot read what a newer version wrote, but everything saved since the update is lost, so the
// person chooses it.
func (u *Updater) StartRollback(who Who, slug, versionID string, restoreData bool) (*jobs.Job, error) {
	t, err := u.preflight(context.Background(), slug)
	if err != nil {
		return nil, err
	}
	rec, err := u.o.App.FindRecordById(VersionsCollection, versionID)
	if err != nil || rec.GetString("slug") != slug {
		return nil, ErrNoVersion
	}
	var images []ImageRef
	if err := rec.UnmarshalJSONField("from", &images); err != nil || len(images) == 0 {
		return nil, fmt.Errorf("version %s records no images: %w", versionID, ErrImagesGone)
	}
	if err := u.imagesPresent(context.Background(), images); err != nil {
		return nil, err
	}
	if u.Busy(slug) {
		return nil, ErrBusy
	}
	if err := u.guard(t); err != nil {
		return nil, err
	}
	restore := ""
	if restoreData {
		restore = rec.GetString("restorePoint")
	}
	u.audit(who, "app.rollback", slug, map[string]any{"version": versionID, "restoreData": restore != ""})
	return u.o.Jobs.Start(who.Actor, KindRollback, resource(slug), func(ctx context.Context, j *jobs.Job) error {
		return u.runRollback(ctx, j, who, t, versionID, images, restore)
	})
}

func (u *Updater) audit(who Who, action, slug string, detail map[string]any) {
	if err := audit.Log(u.o.App, audit.Entry{Actor: who.Actor, Action: action, Target: slug, IP: who.IP, Detail: detail}); err != nil {
		u.o.App.Logger().Error("audit", "action", action, "app", slug, "error", err)
	}
}

func (u *Updater) preflight(ctx context.Context, slug string) (target, error) {
	if !serviceRe.MatchString(slug) {
		return target{}, ErrNoApp
	}
	cs, err := u.o.Docker.Containers(ctx)
	if err != nil {
		return target{}, fmt.Errorf("list containers: %w", err)
	}
	t, ok := resolve(u.o.App, cs, u.o.AppsDir, slug)
	if !ok || u.composeFile(t.dir) == "" {
		return target{}, ErrNoApp
	}
	return t, nil
}

// snap is the running state of an app: its services' images and the compose files it was started from.
type snap struct {
	images []ImageRef
	files  []string
}

func (u *Updater) snapshot(ctx context.Context, slug string) (snap, error) {
	cs, err := u.o.Docker.Containers(ctx)
	if err != nil {
		return snap{}, fmt.Errorf("list containers: %w", err)
	}
	imgs, err := u.o.Docker.Images(ctx)
	if err != nil {
		return snap{}, fmt.Errorf("list images: %w", err)
	}
	var s snap
	seen := map[string]bool{}
	for _, p := range managedApps(u.o.App, cs, u.o.AppsDir) {
		if p.slug != slug {
			continue
		}
		for _, c := range p.containers {
			name := c.Labels[docker.LabelService]
			if name == "" || seen[name] || c.Labels[docker.LabelOneoff] == "True" {
				continue
			}
			seen[name] = true
			ir := ImageRef{Service: name, Image: docker.ImageRef(c.Image, c.Labels), ImageID: c.ImageID}
			if ref, err := ParseRef(c.Image); err == nil {
				if img, ok := imageByID(imgs, c.ImageID); ok {
					if d := repoDigests(img, ref); len(d) > 0 {
						ir.Digest = d[0]
					}
				}
			}
			s.images = append(s.images, ir)
			if s.files == nil && c.Labels[docker.LabelConfigFiles] != "" {
				s.files = strings.Split(c.Labels[docker.LabelConfigFiles], ",")
			}
		}
	}
	slices.SortFunc(s.images, func(a, b ImageRef) int { return strings.Compare(a.Service, b.Service) })
	return s, nil
}

// imagesPresent checks that every image a rollback needs is still on the box.
func (u *Updater) imagesPresent(ctx context.Context, target []ImageRef) error {
	imgs, err := u.o.Docker.Images(ctx)
	if err != nil {
		return fmt.Errorf("list images: %w", err)
	}
	var gone []string
	for _, t := range target {
		if _, ok := imageByID(imgs, t.ImageID); !ok {
			gone = append(gone, t.Service)
		}
	}
	if len(gone) > 0 {
		return fmt.Errorf("%s (%s): %w", strings.Join(gone, ", "), "not found", ErrImagesGone)
	}
	return nil
}

// pulledChanged reports whether pulling moved any service's tag to a different image than the one running.
func (u *Updater) pulledChanged(ctx context.Context, before []ImageRef) (bool, error) {
	imgs, err := u.o.Docker.Images(ctx)
	if err != nil {
		return false, fmt.Errorf("list images: %w", err)
	}
	for _, b := range before {
		ref, err := ParseRef(b.Image)
		if err != nil || ref.Pinned() {
			continue
		}
		for _, img := range imgs {
			if hasTag(img, ref) && img.ID != b.ImageID {
				return true, nil
			}
		}
	}
	return false, nil
}

func hasTag(img docker.Image, ref Ref) bool {
	for _, t := range img.RepoTags {
		r, err := ParseRef(t)
		if err == nil && r.SameRepo(ref) && r.EffectiveTag() == ref.EffectiveTag() {
			return true
		}
	}
	return false
}

// compose runs `docker compose -p <project> --project-directory <dir> [-f file…] args…` and writes its output to the log.
func (u *Updater) compose(ctx context.Context, j *jobs.Job, t target, files []string, args ...string) error {
	argv := []string{"compose", "-p", t.project, "--project-directory", t.dir}
	for _, f := range files {
		argv = append(argv, "-f", f)
	}
	argv = append(argv, args...)
	cmd := hostexec.Cmd{Name: "docker", Args: argv, Actor: "job:" + j.ID}
	j.Logf("$ %s", cmd.Line())
	res, err := u.o.Exec.Run(ctx, cmd)
	if out := strings.TrimSpace(string(res.Stdout) + "\n" + string(res.Stderr)); out != "" {
		j.Logf("%s", out)
	}
	if err != nil {
		return fmt.Errorf("docker compose %s: %w", args[0], err)
	}
	return nil
}

// up recreates what changed and waits for health.
func (u *Updater) up(ctx context.Context, j *jobs.Job, t target, files []string) error {
	wait := strconv.Itoa(int(u.o.HealthTimeout / time.Second))
	return u.compose(ctx, j, t, files, "up", "-d", "--wait", "--wait-timeout", wait)
}

// applyPin writes the override for images and recreates the app under it.
func (u *Updater) applyPin(ctx context.Context, j *jobs.Job, t target, s snap, images []ImageRef) error {
	if _, err := writePin(u.real(t.dir), images); err != nil {
		return err
	}
	files := s.files
	if len(files) == 0 {
		files = []string{u.composeFile(t.dir)}
	}
	return u.up(ctx, j, t, append(slices.Clone(files), filepath.Join(t.dir, PinFile)))
}

func (u *Updater) runUpdate(ctx context.Context, j *jobs.Job, who Who, t target, moves []Move) error {
	slug := t.slug
	before, err := u.snapshot(ctx, slug)
	if err != nil {
		return err
	}
	if len(before.images) == 0 {
		return fmt.Errorf("%s has no containers; deploy it first", slug)
	}
	for _, i := range before.images {
		j.Logf("Running: %s %s (%s)", i.Service, i.Image, shortID(i.ImageID))
	}
	// Planned before anything changes, so a file Yard cannot edit stops the update here.
	tags := map[string]string{}
	for _, m := range moves {
		if i := slices.IndexFunc(before.images, func(r ImageRef) bool { return r.Service == m.Service && r.Image == m.From }); i < 0 {
			return fmt.Errorf("%s no longer runs %s; check for updates again", m.Service, m.From)
		}
		tags[m.Service] = m.To
		j.Logf("Moving: %s %s → %s", m.Service, m.From, m.To)
	}
	edit, err := u.planEdit(t, before.images, tags)
	if err != nil {
		return err
	}
	j.Progress(3, "Backing up before the update")
	restore, err := u.o.Backup.Before(ctx, slug, j.Logf)
	if err != nil {
		return fmt.Errorf("backup before the update: %w", err)
	}

	if err := u.editCompose(who, slug, j, edit, moves, false); err != nil {
		return err
	}
	j.Progress(8, "Downloading new images")
	if err := u.compose(ctx, j, t, nil, "pull"); err != nil {
		u.undoCompose(who, slug, j, edit)
		return err
	}
	changed, err := u.pulledChanged(ctx, before.images)
	if err != nil {
		u.undoCompose(who, slug, j, edit)
		return err
	}
	changed = changed || edit.changed()
	if !changed {
		j.Logf("The images did not change; nothing to update.")
		u.refresh(ctx, slug)
		return nil
	}

	started := u.o.Now()
	// An earlier rollback's pin would hold the app on the old images; the update replaces it.
	if err := clearPin(u.real(t.dir)); err != nil {
		return err
	}
	j.Progress(50, "Restarting with the new images")
	// The note covers the recreate and the rollback after it; a note left by a stopped Yard keeps the old images for going back.
	kept, _ := json.Marshal(before.images)
	end := u.o.Intents.Begin(recreate.Intent{Slug: slug, Project: t.project, Dir: t.dir, Files: before.files, Op: recreate.OpUpdate,
		WasRunning: u.o.Intents.Running(ctx, t.project), Actor: who.Actor, Before: kept})
	defer end()
	upErr := u.up(ctx, j, t, nil)

	rec := run{kind: "update", slug: slug, who: who, jobID: j.ID, started: started, restore: restore, from: before.images, moves: moves}
	if upErr == nil {
		after, _ := u.snapshot(ctx, slug)
		rec.to, rec.result, rec.healthy = after.images, "updated", true
		u.finish(rec, nil)
		u.refresh(ctx, slug)
		j.Progress(100, "Updated")
		return nil
	}

	// Yard is being stopped: going back now would be cut off half way. The note stays and the next start finishes the
	// update, or goes back to the kept images when that fails.
	if u.o.Intents.IsStopping() {
		j.Logf("Yard is stopping; it finishes this update when it starts again.")
		return upErr
	}
	// Going back must happen even when the job was cancelled, so it gets its own context.
	j.Logf("The update failed: %v", upErr)
	rbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), u.o.HealthTimeout+time.Minute)
	defer cancel()
	j.Progress(75, "Going back to the previous images")
	rec.err = upErr.Error()
	u.undoCompose(who, slug, j, edit)
	if err := u.applyPin(rbCtx, j, t, before, before.images); err != nil {
		j.Logf("Going back failed: %v", err)
		rec.result, rec.err = "rollback_failed", rec.err+"; rolling back failed: "+err.Error()
		u.finish(rec, err)
		return fmt.Errorf("update failed and so did the rollback: %w", err)
	}
	if restore != "" {
		if err := u.o.Backup.Restore(rbCtx, slug, restore, j.Logf); err != nil {
			j.Logf("Restoring the backup failed: %v", err)
			rec.result, rec.err = "rollback_failed", rec.err+"; restoring the backup failed: "+err.Error()
			u.finish(rec, err)
			return fmt.Errorf("update failed, images are back but the backup did not restore: %w", err)
		}
	}
	after, _ := u.snapshot(rbCtx, slug)
	rec.to, rec.result, rec.healthy = after.images, "rolled_back", true
	u.finish(rec, upErr)
	u.refresh(rbCtx, slug)
	return fmt.Errorf("update failed and was rolled back: %w", upErr)
}

// RepairRollback is the repair's way back for an interrupted update: it pins the images the note kept and brings
// the app up under the pin, the same as the rollback after a failed update does.
func (u *Updater) RepairRollback(ctx context.Context, j *jobs.Job, in recreate.Intent) error {
	var images []ImageRef
	if err := json.Unmarshal(in.Before, &images); err != nil || len(images) == 0 {
		return errors.New("the note keeps no images to go back to")
	}
	if err := u.imagesPresent(ctx, images); err != nil {
		return err
	}
	t := target{slug: in.Slug, project: in.Project, dir: in.Dir}
	return u.applyPin(ctx, j, t, snap{images: images, files: in.Files}, images)
}

func (u *Updater) runRollback(ctx context.Context, j *jobs.Job, who Who, t target, versionID string, images []ImageRef, restore string) error {
	slug := t.slug
	current, err := u.snapshot(ctx, slug)
	if err != nil {
		return err
	}
	started := u.o.Now()
	rec := run{kind: "rollback", slug: slug, who: who, jobID: j.ID, started: started, from: current.images}
	edit, err := u.planEdit(t, current.images, rollbackTags(current.images, images))
	if err != nil {
		return err
	}
	if err := u.editCompose(who, slug, j, edit, nil, true); err != nil {
		return err
	}
	end := u.o.Intents.Begin(recreate.Intent{Slug: slug, Project: t.project, Dir: t.dir, Files: current.files, Op: recreate.OpRollback,
		WasRunning: u.o.Intents.Running(ctx, t.project), Actor: who.Actor})
	defer end()
	j.Progress(20, "Going back to the images of version "+versionID)
	if err := u.applyPin(ctx, j, t, current, images); err != nil {
		j.Logf("The rollback failed: %v", err)
		u.undoCompose(who, slug, j, edit)
		// Put the app back as it was; a failed rollback must not leave it half way.
		undoCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), u.o.HealthTimeout+time.Minute)
		defer cancel()
		rec.err = err.Error()
		rec.result = "failed"
		if undoErr := u.applyPin(undoCtx, j, t, current, current.images); undoErr != nil {
			rec.result, rec.err = "rollback_failed", rec.err+"; restoring the previous state failed: "+undoErr.Error()
		}
		u.finish(rec, err)
		u.refresh(undoCtx, slug)
		return fmt.Errorf("rollback failed: %w", err)
	}
	if restore != "" {
		j.Progress(60, "Restoring the data from before the update")
		if err := u.o.Backup.Restore(ctx, slug, restore, j.Logf); err != nil {
			j.Logf("Restoring the backup failed: %v", err)
			rec.result, rec.err = "rollback_failed", "the images are back but the backup did not restore: "+err.Error()
			u.finish(rec, err)
			u.refresh(ctx, slug)
			return fmt.Errorf("images are back but the backup did not restore: %w", err)
		}
	}
	after, _ := u.snapshot(ctx, slug)
	rec.to, rec.result, rec.healthy = after.images, "restored", true
	u.finish(rec, nil)
	u.refresh(ctx, slug)
	j.Progress(100, "Rolled back")
	return nil
}

func (u *Updater) refresh(ctx context.Context, slug string) {
	if u.o.Checker == nil {
		return
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	if _, err := u.o.Checker.CheckApp(cctx, slug); err != nil {
		u.o.App.Logger().Warn("update check after a run", "app", slug, "error", err)
	}
}

func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// run is one History record being built.
type run struct {
	kind, slug, result, err, restore string
	who                              Who
	jobID                            string
	started                          time.Time
	from, to                         []ImageRef
	moves                            []Move
	healthy                          bool
}

// finish saves the History record, the activity entry and the notification for a run.
func (u *Updater) finish(r run, cause error) {
	col, err := u.o.App.FindCachedCollectionByNameOrId(VersionsCollection)
	if err != nil {
		u.o.App.Logger().Error("history", "app", r.slug, "error", err)
		return
	}
	rec := core.NewRecord(col)
	rec.Set("slug", r.slug)
	rec.Set("kind", r.kind)
	rec.Set("result", r.result)
	rec.Set("from", nonNil(r.from))
	rec.Set("to", nonNil(r.to))
	rec.Set("restorePoint", r.restore)
	rec.Set("healthy", r.healthy)
	rec.Set("createdBy", r.who.Actor)
	rec.Set("jobId", r.jobID)
	rec.Set("error", truncate(r.err, 2000))
	rec.Set("started", r.started)
	rec.Set("finished", u.o.Now())
	if err := u.o.App.Save(rec); err != nil {
		u.o.App.Logger().Error("history", "app", r.slug, "error", err)
	}

	title, detail, level := describe(r)
	if cause != nil && detail == "" {
		detail = cause.Error()
	}
	if _, err := activity.Record(u.o.App, activity.Event{
		Kind: "app." + r.kind + "." + r.result, Level: level, Title: title, Detail: detail,
		Link: "/apps/" + r.slug, Actor: r.who.Actor,
	}); err != nil {
		u.o.App.Logger().Error("activity for update", "app", r.slug, "error", err)
	}
	if u.o.Notifier != nil {
		m := notify.Message{Group: "update:" + r.slug, Title: title, Detail: detail, Link: "/apps/" + r.slug}
		switch level {
		case activity.Failed:
			m.Level = notify.LevelFailed
		case activity.Watch:
			m.Level = notify.LevelWatch
		default:
			m.Resolved = true
		}
		u.o.Notifier.Enqueue(m)
	}
}

func describe(r run) (title, detail string, level activity.Level) {
	switch r.result {
	case "updated":
		var parts []string
		for _, m := range r.moves {
			parts = append(parts, m.Service+" "+tagOf(m.From)+" → "+m.To)
		}
		return r.slug + " was updated", strings.Join(parts, ", "), activity.Info
	case "rolled_back":
		return r.slug + " update failed and was rolled back", "The new images did not become healthy; the previous ones are running again. " + r.err, activity.Watch
	case "rollback_failed":
		return r.slug + " update failed and could not be rolled back", r.err, activity.Failed
	case "restored":
		return r.slug + " was rolled back", "", activity.Info
	default:
		return r.slug + " rollback failed", r.err, activity.Watch
	}
}

func nonNil(s []ImageRef) []ImageRef {
	if s == nil {
		return []ImageRef{}
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
