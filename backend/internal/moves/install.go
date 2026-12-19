// @file install.go
// @description Installing rsync on the host when it is missing: the plan says so plainly, and "Install rsync" runs `apt-get install rsync` as an audited job. Reuses the apt-get entry the disk tools and Tailscale already use; no new host binary.
// Used by: plan.go (detecting the gap); api.go (the endpoint).
package moves

import (
	"context"
	"errors"
	"strings"

	"yard/internal/hostexec"
	"yard/internal/jobs"
)

// RsyncMissingMessage is what a plan says when the host cannot run rsync.
const RsyncMissingMessage = "rsync is not installed on this server, and a move needs it. Install rsync, then plan the move again."

// problemRsyncMissing is dryRun's private marker for the gap; plan turns it into RsyncMissingMessage once per plan.
const problemRsyncMissing = "\x00rsync-missing"

// RsyncMissing says whether a failed rsync run means the binary is not on the host: nsenter and the shell both answer
// "failed to execute … No such file or directory" or "command not found", usually with exit 127 or 1.
func RsyncMissing(err error, res hostexec.Result) bool {
	var ee *hostexec.ExitError
	if !errors.As(err, &ee) {
		return false
	}
	if ee.Code == 127 {
		return true
	}
	msg := strings.ToLower(ee.Stderr + " " + string(res.Stderr))
	// "No such file or directory" alone is not enough: rsync says it about a missing source folder too.
	return strings.Contains(msg, "failed to execute") || strings.Contains(msg, "command not found") || strings.Contains(msg, "executable file not found")
}

// InstallRsync starts the job that installs rsync with apt. It uses the host:apt resource, so it waits for any other
// package job. The caller audits `move.rsync-install`.
func (s *Service) InstallRsync(actor string) (*jobs.Job, error) {
	if s.opts.Jobs == nil {
		return nil, errors.New("moves: no job runner")
	}
	return s.opts.Jobs.Start(actor, "move.rsync-install", "host:apt", func(ctx context.Context, j *jobs.Job) error {
		env := []string{"DEBIAN_FRONTEND=noninteractive"}
		run := func(args ...string) error {
			c := hostexec.Cmd{Name: "apt-get", Args: args, Env: env, Actor: actor}
			j.Logf("$ %s", c.Line())
			res, err := s.opts.Exec.Run(ctx, c)
			if out := strings.TrimSpace(string(res.Stdout) + string(res.Stderr)); out != "" {
				if len(out) > 4000 {
					out = "…" + out[len(out)-4000:]
				}
				j.Logf("%s", out)
			}
			return err
		}
		j.Progress(10, "Reading the package list")
		if err := run("update"); err != nil {
			j.Logf("apt-get update failed (%v); trying the install anyway.", err)
		}
		j.Progress(40, "Installing rsync")
		if err := run("install", "-y", "--no-install-recommends", "rsync"); err != nil {
			return err
		}
		j.Progress(100, "rsync is installed")
		return nil
	})
}
