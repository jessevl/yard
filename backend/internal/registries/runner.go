// @file runner.go
// @description A hostexec.Runner that points docker commands at Yard's own sign-ins: DOCKER_CONFIG goes into Cmd.Env while any registry sign-in is stored.
// Used by: internal/server (the runner deploy and updates drive `docker compose` through).
package registries

import (
	"context"
	"strings"

	"yard/internal/hostexec"
)

// Runner adds DOCKER_CONFIG to docker commands so `docker compose pull` and `up` can pull private images. Other
// commands, and docker commands that already name a config, pass through unchanged. The variable holds a path, not a
// secret, and Cmd.Line() (what is logged and audited) never shows Env.
type Runner struct {
	Inner hostexec.Runner
	Dir   interface{ ConfigDir() string }
}

// Run implements hostexec.Runner.
func (r Runner) Run(ctx context.Context, c hostexec.Cmd) (hostexec.Result, error) {
	if c.Name == "docker" {
		if dir := r.Dir.ConfigDir(); dir != "" && !hasConfig(c.Env) {
			c.Env = append(append([]string(nil), c.Env...), "DOCKER_CONFIG="+dir)
		}
	}
	return r.Inner.Run(ctx, c)
}

func hasConfig(env []string) bool {
	for _, e := range env {
		if strings.HasPrefix(e, "DOCKER_CONFIG=") {
			return true
		}
	}
	return false
}
