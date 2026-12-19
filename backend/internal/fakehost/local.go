// @file local.go
// @description The example box's local runner: answers `docker compose` the way a real engine would change the box, so deploy and recreate work in development.
// Used by: internal/host (fake wiring), handler tests that need a believable compose.
package fakehost

import (
	"context"
	"slices"
	"strings"

	"yard/internal/hostexec"
)

// newLocal builds the fake local runner. It understands `docker compose -p <project> … up -d [--force-recreate]
// [service]` (start, or restart, the project's containers) and answers other compose subcommands with empty output.
func newLocal(d *Docker, opts hostexec.Options) *hostexec.Fake {
	if opts.Allow == nil {
		opts.Allow = hostexec.LocalDefault()
	}
	f := hostexec.NewFake(opts)
	f.Handle(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		if c.Name != "docker" || len(c.Args) == 0 || c.Args[0] != "compose" {
			return hostexec.Answer{}, false
		}
		in := parseCompose(c.Args)
		project := in.project
		if project != "" && slices.Contains(c.Args, "down") {
			d.composeDown(project)
			return hostexec.Answer{Stderr: " Container removed\n"}, true
		}
		if project != "" && slices.Contains(c.Args, "pull") {
			d.pull(project)
			return hostexec.Answer{Stderr: " Image pulled\n"}, true
		}
		if i := slices.Index(c.Args, "up"); i >= 0 && project != "" {
			recreate := slices.Contains(c.Args, "--force-recreate")
			service := upService(c.Args[i+1:])
			if service == "" {
				if msg, code, ok := d.composeProjectUp(context.Background(), in, slices.Contains(c.Args, "--remove-orphans"), recreate); ok {
					return hostexec.Answer{Stderr: msg, ExitCode: code}, true
				}
			}
			d.composeUp(context.Background(), project, service, recreate)
		}
		return hostexec.Answer{Stderr: " Container started\n"}, true
	})
	return f
}

func argAfter(args []string, flag string) string {
	if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

// composeUp starts every container of the project (or one service), and restarts them first when recreate is set.
func (d *Docker) composeUp(ctx context.Context, project, service string, recreate bool) {
	for _, s := range d.list() {
		if s.project != project || (service != "" && s.service != service) {
			continue
		}
		if recreate || s.down() {
			_ = d.StartContainer(ctx, s.name)
		}
	}
}

// upFlagsWithValue are the `up` flags whose next argument is a value, not a service.
var upFlagsWithValue = []string{"--wait-timeout", "-t", "--timeout", "--scale", "--pull"}

// upService is the service named after `up`, or "" when the command is for the whole project.
func upService(rest []string) string {
	var service string
	for i := 0; i < len(rest); i++ {
		switch {
		case slices.Contains(upFlagsWithValue, rest[i]):
			i++
		case !strings.HasPrefix(rest[i], "-"):
			service = rest[i]
		}
	}
	return service
}
