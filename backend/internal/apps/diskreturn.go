// @file diskreturn.go
// @description Starts again the containers that a missing disk kept from starting, when the disk is mounted again.
// Used by: internal/server (wired to the disks service's OnDiskReady).
//
// Docker's own restart at boot, or a start from Yard, fails while a bind source is not there (the Files disk guard,
// bind.create_host_path false). Only a container whose last start failed for that reason is started again: its
// inspect carries the engine's error and names a bind source that lies on the returned disk. A container a person
// stopped, one that crashed for another reason and one that runs are left alone. The start is the same container start
// as the Start button, runs as a job on the app's lock, is audited as app.start with the reason, and appears in the
// activity feed.
package apps

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"yard/internal/audit"
	"yard/internal/docker"
	"yard/internal/jobs"
)

// Docker's wording when a start is refused for a missing bind source, confirmed against Docker 29.9.3 (the coordinator's
// test, and `docker create` with bind-create-src=false on this machine):
//   - creating or `compose up`: invalid mount config for type "bind": bind source path does not exist: <path>
//   - starting a container that exists, including Docker's restart at boot: State.Error is "… failed to fulfil mount
//     request: open <path>: no such file or directory".
//
// Docker 28 words the first one the same way.
const (
	errBindSourceMissing   = "bind source path does not exist"
	errMountRequestFailed  = "failed to fulfil mount request"
	errNoSuchFileOrDirName = "no such file or directory"
)

// ReasonDiskReturned is the audit reason of a start made because a disk came back.
const ReasonDiskReturned = "disk returned"

// bindSourceError reports whether a container's State.Error says a bind source in sources was missing. Matching the
// path as well as the words keeps an app that failed for another reason, or on another disk, from being started.
func bindSourceError(msg string, sources []string) bool {
	if msg == "" {
		return false
	}
	text := strings.Contains(msg, errBindSourceMissing) || (strings.Contains(msg, errMountRequestFailed) && strings.Contains(msg, errNoSuchFileOrDirName))
	if !text {
		return false
	}
	return slices.ContainsFunc(sources, func(s string) bool { return strings.Contains(msg, s) })
}

// onDisk reports whether p is mount or below it.
func onDisk(p, mount string) bool {
	m := strings.TrimSuffix(path.Clean(mount), "/")
	p = path.Clean(p)
	return m != "" && (p == m || strings.HasPrefix(p, m+"/"))
}

// DiskReturned starts, per app, the containers whose last start failed because a bind source on the disk mounted at
// mount was missing. name is the disk's name, for the audit entry. It returns once the jobs are queued.
func (a *Actions) DiskReturned(ctx context.Context, name, mount string) error {
	cs, err := a.svc.engine.Containers(ctx)
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	groups, _ := a.svc.split(cs)
	var errs []error
	for _, g := range groups {
		var todo []docker.Container
		for _, c := range g.containers {
			if c.State == "running" || c.State == "restarting" || IsSystem(c) {
				continue
			}
			d, err := a.svc.engine.Inspect(ctx, c.ID)
			if err != nil {
				continue
			}
			var sources []string
			for _, m := range d.Mounts {
				if m.Type == "bind" && onDisk(m.Source, mount) {
					sources = append(sources, m.Source)
				}
			}
			if len(sources) > 0 && !d.State.Running && bindSourceError(d.State.Error, sources) {
				todo = append(todo, c)
			}
		}
		if len(todo) == 0 {
			continue
		}
		if err := a.startAfterDisk(g, todo, name); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", g.slug, err))
		}
	}
	return errors.Join(errs...)
}

// startAfterDisk audits and queues the start of the given containers of one app.
func (a *Actions) startAfterDisk(g *group, todo []docker.Container, disk string) error {
	const actor = "system"
	if a.opts.DiskGuard != nil {
		// The disk answers as mounted now; a second disk of the same app may still be away, and the start would fail again.
		if missing := a.opts.DiskGuard(a.bindPaths(g)); len(missing) > 0 {
			return nil
		}
	}
	if err := audit.Log(a.svc.app, audit.Entry{Actor: actor, Action: "app." + ActionStart, Target: "app:" + g.slug,
		Detail: map[string]any{"reason": ReasonDiskReturned, "disk": disk, "containers": len(todo)}}); err != nil {
		return fmt.Errorf("record the start, so it was not made: %w", err)
	}
	name := displayName(g)
	_, err := a.opts.Jobs.Start(actor, "app."+ActionStart, "app:"+g.slug, func(ctx context.Context, j *jobs.Job) error {
		var errs []error
		for _, c := range startOrder(todo) {
			j.Logf("Starting %s because disk %s is back", c.Name(), disk)
			if err := a.container(ctx, ActionStart, c.ID); err != nil && !errors.Is(err, docker.ErrNotFound) {
				j.Logf("%s: %v", c.Name(), err)
				errs = append(errs, fmt.Errorf("%s: %w", c.Name(), err))
			}
		}
		err := errors.Join(errs...)
		a.record(actor, ActionStart, name, g.slug, err)
		return err
	})
	return err
}

// DiskReturnedTimeout bounds the engine calls the disk hook makes.
const DiskReturnedTimeout = 30 * time.Second
