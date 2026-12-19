// @file run.go
// @description The `docker compose` commands behind deploy, redeploy and remove, run as hostexec argv, and the jobs that report their progress; a compose failure comes back with the line of the file it points at.
// Used by: create, edit and remove handlers in this package.
package deploy

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/compose"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/recreate"
)

// composeCmd is `docker compose -p <project> --project-directory <dir> <args…>`. The directory is always given, so
// relative paths in the file mean the same to the CLI inside Yard and to the host's daemon.
func composeCmd(actor, project, dir string, files []string, args ...string) hostexec.Cmd {
	argv := []string{"compose", "-p", project, "--project-directory", dir}
	for _, f := range files {
		argv = append(argv, "-f", f)
	}
	return hostexec.Cmd{
		Name:  "docker",
		Args:  append(argv, args...),
		Actor: actor,
	}
}

// step runs one compose command inside a job, logging its output with secrets masked.
func (s *Service) step(ctx context.Context, j *jobs.Job, c hostexec.Cmd, secretVals []string, text string) error {
	j.Logf("$ %s", c.Line())
	res, err := s.exec.Run(ctx, c)
	if out := strings.TrimSpace(mask(string(res.Stdout), secretVals)); out != "" {
		j.Logf("%s", out)
	}
	if out := strings.TrimSpace(mask(string(res.Stderr), secretVals)); out != "" {
		j.Logf("%s", out)
	}
	if err != nil {
		return s.explain(ctx, c, err, text, secretVals)
	}
	return nil
}

// explain is failure, except that a start that failed because a published port is taken says which port and who holds
// it. Docker's own words stay in the job log above.
func (s *Service) explain(ctx context.Context, c hostexec.Cmd, err error, composeText string, secretVals []string) error {
	var ee *hostexec.ExitError
	if errors.As(err, &ee) && slices.Contains(c.Args, "up") {
		if pc, ok := ParsePortConflict(ee.Stderr); ok {
			project := ""
			if i := slices.Index(c.Args, "-p"); i >= 0 && i+1 < len(c.Args) {
				project = c.Args[i+1]
			}
			return errors.New(portMessage(pc, s.portOwner(ctx, pc, project)))
		}
	}
	return failure(err, composeText, secretVals)
}

// failure turns a failed compose run into the message the person reads: compose's own words, with the line of
// compose.yml they point at when there is one.
func failure(err error, composeText string, secretVals []string) error {
	var ee *hostexec.ExitError
	if !errors.As(err, &ee) {
		return fmt.Errorf("%s", mask(err.Error(), secretVals))
	}
	msg := lastLines(mask(ee.Stderr, secretVals), 12)
	if msg == "" {
		msg = fmt.Sprintf("docker compose exited with code %d", ee.Code)
	}
	if line := compose.LineOf(composeText, msg); line > 0 {
		msg = fmt.Sprintf("%s (compose.yml, line %d)", msg, line)
	}
	return errors.New(msg)
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// setState records the outcome of a deploy on the app. A missing record (the app was removed meanwhile) is ignored.
func (s *Service) setState(slug, state string) {
	s.update(slug, func(r *core.Record) { r.Set("state", state) })
}

// deployJob pulls (for a new app) and starts an app's containers, then tells the route hook.
func (s *Service) deployJob(rec *core.Record, project, dir, composeText string, secretVals []string, pull bool, actor string) jobs.Func {
	slug := rec.GetString("slug")
	return func(ctx context.Context, j *jobs.Job) (err error) {
		defer func() {
			if err != nil {
				s.setState(slug, StateFailed)
			}
		}()
		files := s.composeFiles(dir)
		up := []string{"up", "-d", "--wait"}
		if !pull {
			// Services dropped from an edited file are removed with it.
			up = append(up, "--remove-orphans")
		}
		if pull {
			j.Progress(5, "Pulling images")
			if err := s.step(ctx, j, composeCmd(actor, project, dir, files, "pull"), secretVals, composeText); err != nil {
				return err
			}
		}
		op, running := recreate.OpSettings, s.opts.Intents.Running(ctx, project)
		if pull {
			op, running = recreate.OpInstall, true
		}
		end := s.opts.Intents.Begin(recreate.Intent{Slug: slug, Project: project, Dir: dir, Files: []string{s.composePath(dir)}, Op: op, WasRunning: running, Actor: actor})
		defer end()
		if s.opts.BeforeUp != nil {
			s.opts.BeforeUp(ctx, slug)
		}
		j.Progress(55, "Starting containers and waiting for them to be healthy")
		if err := s.step(ctx, j, composeCmd(actor, project, dir, files, up...), secretVals, composeText); err != nil {
			return err
		}
		j.Progress(95, "Finishing")
		s.setState(slug, StateDeployed)
		a := s.analyze(ctx, slug, project, composeText, nil)
		if hookErr := s.opts.Routes.AppDeployed(ctx, infoOf(rec, a, actor)); hookErr != nil {
			// The app is running; a route that could not be made is shown by the network side, not a failed deploy.
			j.Logf("Could not set up the address for this app: %s", hookErr)
		}
		if s.opts.OnDeployed != nil {
			s.opts.OnDeployed(ctx, actor, rec.GetString("slug"))
		}
		if s.opts.OnSettled != nil {
			s.opts.OnSettled()
		}
		return nil
	}
}

// removeJob stops and removes an app's containers, then its files, and forgets it.
func (s *Service) removeJob(rec *core.Record, dir, actor string, deleteData bool) jobs.Func {
	slug, project := rec.GetString("slug"), rec.GetString("project")
	linked := rec.GetString("dir") != ""
	return func(ctx context.Context, j *jobs.Job) error {
		files := s.composeFiles(dir)
		down := []string{"down", "--remove-orphans"}
		if deleteData {
			// Named volumes are the app's data; folders outside the app's directory are never touched.
			down = append(down, "--volumes")
		}
		j.Progress(10, "Stopping and removing containers")
		if err := s.step(ctx, j, composeCmd(actor, project, dir, files, down...), nil, ""); err != nil {
			s.setState(slug, StateFailed)
			return err
		}
		j.Progress(70, "Removing files")
		appDir := path.Join(s.opts.AppsDir, slug)
		switch {
		case linked:
			// An adopted project stays where it was: only Yard's link goes.
			if err := s.fs.Remove(actor, appDir); err != nil {
				return err
			}
			j.Logf("Left %s as it was; only Yard's link to it was removed.", dir)
		case deleteData:
			if err := s.fs.RemoveAll(actor, appDir); err != nil {
				return err
			}
		default:
			for _, f := range []string{composeFile, envFile, metaFile} {
				if err := s.fs.Remove(actor, path.Join(appDir, f)); err != nil {
					return err
				}
			}
			// An empty directory goes; one that still holds the app's data stays, and the log says so.
			if err := s.fs.Remove(actor, appDir); err != nil {
				j.Logf("Kept %s: it still holds the app's data.", appDir)
			}
		}
		if err := s.app.Delete(rec); err != nil {
			return fmt.Errorf("forget app: %w", err)
		}
		if err := s.opts.Routes.AppRemoved(ctx, actor, slug); err != nil {
			j.Logf("Could not remove the address of this app: %s", err)
		}
		if s.opts.OnRemoved != nil {
			s.opts.OnRemoved(ctx, actor, slug)
		}
		if s.opts.OnSettled != nil {
			s.opts.OnSettled()
		}
		return nil
	}
}

// composeFiles are the -f files for compose commands in an app's directory: none normally, the app's file plus the
// updater's rollback pin when one is there, so a redeploy or removal agrees with what the updater pinned.
func (s *Service) composeFiles(dir string) []string {
	return compose.WithPin(dir, []string{s.composePath(dir)}, s.exists(path.Join(dir, compose.PinFile)))
}
