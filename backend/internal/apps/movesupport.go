// @file movesupport.go
// @description What a mass move needs from an app: recreate it after its compose file changed, and ask whether it came back healthy.
// Used by: internal/server (the moves adapter); internal/moves holds only an interface.
package apps

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// RecreateApp runs `docker compose up -d --force-recreate` for a managed app and returns when compose does. It refuses an app
// whose bind sources sit on a disk that is not mounted, as the recreate endpoint does. No job and no activity entry is made
// here: the caller (a move's switch) reports.
func (a *Actions) RecreateApp(ctx context.Context, slug, actor string) error {
	g, err := a.svc.find(ctx, slug)
	if err != nil {
		return fmt.Errorf("find app %s: %w", slug, err)
	}
	if !g.managed || g.project == "" || a.opts.Local == nil {
		return errors.New("only apps that Yard manages can be recreated")
	}
	if err := a.opts.DiskGuard.Check(a.bindPaths(g)); err != nil {
		return err
	}
	return a.composeUp(ctx, g, "", actor, func(string, ...any) {})
}

// Health says whether every container of the app is running and none has a failing or unfinished health check; why names
// the first container that is not.
func (s *Service) Health(ctx context.Context, slug string) (ok bool, why string, err error) {
	app, err := s.Get(ctx, slug)
	if err != nil {
		return false, "", err
	}
	if len(app.Containers) == 0 {
		return false, "the app has no containers", nil
	}
	var bad []string
	for _, c := range app.Containers {
		switch {
		case c.Condition != Running:
			bad = append(bad, fmt.Sprintf("%s is %s", c.Name, c.Condition))
		case c.Health == "unhealthy" || c.Health == "starting":
			bad = append(bad, fmt.Sprintf("%s is %s", c.Name, c.Health))
		}
	}
	if len(bad) > 0 {
		return false, strings.Join(bad, ", "), nil
	}
	return true, "", nil
}
