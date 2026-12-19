// @file lookup.go
// @description Read access other packages need to an app Yard deployed: its last deploy state, whether it runs, its compose file, one of its sealed secrets and one plain value of its .env.
// Used by: internal/suite (the claim job reads the setup token it sealed at install; every suite app's app switcher lists the other apps' public addresses).
package deploy

import (
	"context"
	"fmt"
)

// State returns the app's last deploy state, and whether the app exists.
func (s *Service) State(slug string) (string, bool) {
	rec, err := s.find(slug)
	if err != nil {
		return "", false
	}
	return rec.GetString("state"), true
}

// Running reports whether the app has a running container (false without a record of it or an engine to ask).
func (s *Service) Running(ctx context.Context, slug string) bool {
	rec, err := s.find(slug)
	if err != nil {
		return false
	}
	return s.opts.Intents.Running(ctx, rec.GetString("project"))
}

// Secret opens one of the app's sealed variables. It is for Yard's own jobs: no endpoint returns the value.
func (s *Service) Secret(slug, name string) (string, error) {
	rec, err := s.find(slug)
	if err != nil {
		return "", ErrNoApp
	}
	var sealed map[string]string
	if err := rec.UnmarshalJSONField("secrets", &sealed); err != nil {
		return "", fmt.Errorf("read secrets of %s: %w", slug, err)
	}
	v, ok := sealed[name]
	if !ok {
		return "", fmt.Errorf("%s has no secret %s", slug, name)
	}
	plain, err := s.box.Open(v)
	if err != nil {
		return "", fmt.Errorf("open %s of %s: %w", name, slug, err)
	}
	return plain, nil
}

// ComposeText reads the app's compose file as it is on disk now.
func (s *Service) ComposeText(slug string) (string, error) {
	rec, err := s.find(slug)
	if err != nil {
		return "", ErrNoApp
	}
	b, err := s.fs.ReadFile(s.composePath(s.dirOf(rec)))
	if err != nil {
		return "", fmt.Errorf("read compose file of %s: %w", slug, err)
	}
	return string(b), nil
}

// EnvValue reads one variable of the app's .env as it is on disk now, and whether it is there. It is for plain values
// such as an app's public address; a sealed value is read with Secret.
func (s *Service) EnvValue(slug, name string) (string, bool, error) {
	rec, err := s.find(slug)
	if err != nil {
		return "", false, ErrNoApp
	}
	vars, err := s.readEnv(s.dirOf(rec))
	if err != nil {
		return "", false, fmt.Errorf("read .env of %s: %w", slug, err)
	}
	for _, v := range vars {
		if v.Name == name {
			return v.Value, true, nil
		}
	}
	return "", false, nil
}

// Project is the app's compose project name (the label its containers carry).
func (s *Service) Project(slug string) (string, error) {
	rec, err := s.find(slug)
	if err != nil {
		return "", ErrNoApp
	}
	return rec.GetString("project"), nil
}
