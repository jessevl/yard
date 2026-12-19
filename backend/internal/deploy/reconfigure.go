// @file reconfigure.go
// @description Changing one app's environment from another package's job: rewrite compose.yml and .env, reseal the secrets in the apps record, and recreate the containers with `up -d --wait`. The editor's PUT does the same for a person; this is the version a Yard job calls inside its own job (the suite's password recovery).
// Used by: internal/suite (reset of an admin password).
package deploy

import (
	"context"
	"fmt"
	"path"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/compose"
	"yard/internal/jobs"
	"yard/internal/recreate"
)

// Change is an edit of an app's compose file and environment.
type Change struct {
	// Compose maps the current compose text to the new one; nil keeps it.
	Compose func(string) string
	// Set adds or replaces variables. A value in a Secret entry is sealed and masked in logs.
	Set []EnvEntry
	// Remove drops variables from .env and from the sealed record.
	Remove []string
}

// Reconfigure applies the change and recreates the app's containers, waiting for them to be healthy. Values of secret
// entries never reach a log line: the compose output goes through the same masking as a deploy.
func (s *Service) Reconfigure(ctx context.Context, j *jobs.Job, actor, slug string, ch Change) error {
	rec, err := s.find(slug)
	if err != nil {
		return err
	}
	dir, project := s.dirOf(rec), rec.GetString("project")
	b, err := s.fs.ReadFile(s.composePath(dir))
	if err != nil {
		return fmt.Errorf("read compose.yml of %s: %w", slug, err)
	}
	text := string(b)
	if ch.Compose != nil {
		text = ch.Compose(text)
	}
	current, err := s.readEnv(dir)
	if err != nil {
		return fmt.Errorf("read .env of %s: %w", slug, err)
	}
	if err := s.guard(slug, s.analyze(ctx, slug, project, text, current)); err != nil {
		return err
	}
	stored := storedSecretNames(rec)
	drop := map[string]bool{}
	for _, n := range ch.Remove {
		drop[n] = true
	}
	over := map[string]bool{}
	for _, e := range ch.Set {
		over[e.Name] = true
	}
	var entries []EnvEntry
	for _, v := range current {
		if drop[v.Name] || over[v.Name] {
			continue
		}
		entries = append(entries, EnvEntry{Name: v.Name, Value: v.Value, Secret: stored[v.Name]})
	}
	entries = append(entries, ch.Set...)
	env, err := resolveEnv(entries, current)
	if err != nil {
		return err
	}
	sealed, err := s.sealed(env)
	if err != nil {
		return err
	}
	if err := s.fs.WriteFile(actor, s.composePath(dir), []byte(ensureNewline(text)), 0o644, nil); err != nil {
		return fmt.Errorf("write compose.yml of %s: %w", slug, err)
	}
	if err := s.writeEnv(actor, dir, env.vars); err != nil {
		return fmt.Errorf("write .env of %s: %w", slug, err)
	}
	s.update(slug, func(r *core.Record) {
		r.Set("secrets", sealed)
		r.Set("state", StateDeploying)
	})
	if s.opts.BeforeUp != nil {
		s.opts.BeforeUp(ctx, slug)
	}
	files := compose.WithPin(dir, []string{s.composePath(dir)}, s.exists(path.Join(dir, compose.PinFile)))
	end := s.opts.Intents.Begin(recreate.Intent{Slug: slug, Project: project, Dir: dir, Files: []string{s.composePath(dir)}, Op: recreate.OpSettings, WasRunning: s.opts.Intents.Running(ctx, project), Actor: actor})
	defer end()
	if err := s.step(ctx, j, composeCmd(actor, project, dir, files, "up", "-d", "--wait", "--remove-orphans"), secretValues(env), text); err != nil {
		s.setState(slug, StateFailed)
		return err
	}
	s.setState(slug, StateDeployed)
	return nil
}
