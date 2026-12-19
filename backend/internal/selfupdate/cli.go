// @file cli.go
// @description The `yard self-update` subcommand: parses the helper's flags, connects to the Docker socket and runs the Helper.
// Used by: cmd/yard (main.go dispatches here before PocketBase starts).
//
// Like `yard healthcheck`, it never opens the database: the Yard it replaces still holds it.
package selfupdate

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"syscall"

	"yard/internal/docker"
)

// RunCLI runs the helper with the arguments after `self-update` and returns the process exit code: 0 only when the
// new version runs.
func RunCLI(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("self-update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	h := Helper{Out: stdout}
	fs.StringVar(&h.From, "from", "", "ID or name of the Yard container to replace")
	fs.StringVar(&h.Image, "image", "", "image reference to run instead")
	fs.StringVar(&h.RollbackImage, "rollback-image", "", "temporary tag of the running image, removed when done")
	fs.StringVar(&h.JobID, "job", "", "job to log into")
	fs.StringVar(&h.LogPath, "log", "", "job log file to append to")
	fs.StringVar(&h.OutcomePath, "outcome", "", "file the outcome is written to")
	fs.StringVar(&h.HealthURL, "health-url", DefaultHealth, "URL the new Yard must answer")
	fs.DurationVar(&h.HealthTimeout, "health-timeout", DefaultHealthTimeout, "how long the new Yard has to become healthy")
	socket := fs.String("docker-socket", docker.DefaultSocket, "Docker Engine socket")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if h.From == "" || h.Image == "" {
		fmt.Fprintln(stderr, "self-update needs --from <container> and --image <reference>")
		return 2
	}
	h.Engine = docker.NewClient(*socket)
	// Stopping the old Yard must not stop the helper, but a docker stop of the helper itself should end it cleanly.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	out := h.Run(ctx)
	if out.Status != StatusSucceeded {
		return 1
	}
	return 0
}

// HealthURLFor is the health URL of the listener at addr (YARD_HTTP_ADDR): an unset or wildcard host means loopback.
func HealthURLFor(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return DefaultHealth
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/api/health"
}
