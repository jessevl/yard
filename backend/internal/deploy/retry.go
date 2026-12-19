// @file retry.go
// @description Deploying an app again from the files Yard already wrote, as a full deploy: pull, `up -d --wait` and the
// route hook. It is the way back for an app whose first deploy failed (a private image without a registry sign-in):
// Recreate only runs `up --force-recreate`, so it never gives the app its route or its deployed state.
// Used by: internal/suite (Try again on a suite app whose install failed).
package deploy

import (
	"context"
	"errors"
	"fmt"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// ErrNotFailed is returned by Retry for an app whose last deploy did not fail.
var ErrNotFailed = errors.New("the last deploy of this app did not fail")

// Retry deploys a failed app again from its compose.yml and .env as they are on disk, and returns the app and the job
// id. Nothing is rewritten: the secrets stay sealed as they were, and their values are masked in the job log as in a
// deploy.
func (s *Service) Retry(ctx context.Context, actor, ip, slug string) (AppView, string, error) {
	rec, err := s.find(slug)
	if err != nil {
		return AppView{}, "", err
	}
	if rec.GetString("state") != StateFailed {
		return AppView{}, "", ErrNotFailed
	}
	dir, project := s.dirOf(rec), rec.GetString("project")
	b, err := s.fs.ReadFile(s.composePath(dir))
	if err != nil {
		return AppView{}, "", fmt.Errorf("read compose.yml of %s: %w", slug, err)
	}
	current, err := s.readEnv(dir)
	if err != nil {
		return AppView{}, "", fmt.Errorf("read .env of %s: %w", slug, err)
	}
	if err := s.guard(slug, s.analyze(ctx, slug, project, string(b), current)); err != nil {
		return AppView{}, "", err
	}
	stored := storedSecretNames(rec)
	entries := make([]EnvEntry, 0, len(current))
	for _, v := range current {
		entries = append(entries, EnvEntry{Name: v.Name, Value: v.Value, Secret: stored[v.Name]})
	}
	env, err := resolveEnv(entries, current)
	if err != nil {
		return AppView{}, "", err
	}
	if err := s.auditApp(actor, ip, "app.retry", slug, nil); err != nil {
		return AppView{}, "", err
	}
	s.update(slug, func(r *core.Record) { r.Set("state", StateDeploying) })
	rec, _ = s.find(slug)
	job, err := s.jobs.Start(actor, JobDeploy, resource(slug), s.deployJob(rec, project, dir, string(b), secretValues(env), true, actor))
	if err != nil {
		s.setState(slug, StateFailed)
		return AppView{}, "", fmt.Errorf("queue deploy of %s: %w", slug, err)
	}
	s.update(slug, func(r *core.Record) { r.Set("lastJob", job.ID) })
	rec, _ = s.find(slug)
	return s.view(rec), job.ID, nil
}
