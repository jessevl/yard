// @file proxy.go
// @description The yard-proxy helper container: a Yard-owned compose file and `docker compose up -d` through the command gateway.
// Used by: Service (start-up and the first route).
//
// Why a separate container: routes keep working while Yard restarts or updates. Why host networking: it holds 80 and
// 443 on the host, reaches Yard at 127.0.0.1:7080 and the apps at their bridge addresses, and exposes Caddy's admin
// API on the host's loopback where only Yard (also on the host network) can reach it.
//
// The compose file is Yard's own and is rewritten whenever its content changes; the data directory is the only state
// (local CA, certificates, ACME accounts), so the container itself can be recreated freely.
package network

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"yard/internal/hostexec"
)

// CaddyImage is Yard's own proxy image: Caddy 2.11.7 plus the twelve DNS-provider modules, built from
// proxy/Dockerfile and published by the release workflow. The tag is the Caddy version and the image revision, and must
// equal proxy/VERSION (a test checks it); a published tag is never overwritten, so a change to the build is a new tag.
// Bump Caddy deliberately, with a release at least two weeks old.
const CaddyImage = "ghcr.io/jessevl/yard-proxy:2.11.7-1"

// ProxyName is the container's name; internal/apps already keeps it out of the app list.
const ProxyName = "yard-proxy"

// composeFile renders the proxy's compose file. dataDir is the host path (the same inside Yard) mounted at /data.
func composeFile(dataDir string) string {
	return fmt.Sprintf(`# @file compose.yml
# @description yard-proxy, written by Yard. Changes are overwritten; routes live in Yard, not here.
name: yard-proxy
services:
  yard-proxy:
    image: %s
    container_name: %s
    restart: unless-stopped
    network_mode: host
    # --resume restarts with the config Yard last pushed, so routes survive a restart of this container on its own.
    command: ["caddy", "run", "--resume"]
    labels:
      yard.system: "true"
    volumes:
      - %s:/data
`, CaddyImage, ProxyName, dataDir)
}

// Proxy manages the yard-proxy container.
type Proxy struct {
	run     hostexec.Runner
	dataDir string
}

// NewProxy returns a manager. run must be the runner that may call `docker compose` (the local runner);
// dataDir is <data root>/proxy.
func NewProxy(run hostexec.Runner, dataDir string) *Proxy { return &Proxy{run: run, dataDir: dataDir} }

// ComposePath is where the compose file lives.
func (p *Proxy) ComposePath() string { return filepath.Join(p.dataDir, "compose.yml") }

// DataDir is the directory mounted into the container; Caddy's files appear under <DataDir>/caddy.
func (p *Proxy) DataDir() string { return filepath.Join(p.dataDir, "data") }

// Stale reports whether the compose file on disk differs from the one this build writes, e.g. after a Caddy bump.
// A running proxy never learns about a new image on its own, so the caller runs EnsureRunning then too.
func (p *Proxy) Stale() bool {
	have, err := os.ReadFile(p.ComposePath())
	return err != nil || string(have) != composeFile(p.DataDir())
}

// Restart restarts the proxy container. It comes back with the config Yard last pushed (--resume) and an empty
// certificate cache: Caddy keeps a valid certificate in memory across config loads, so a changed issuer (the home
// domain's move from the staging CA to production) only takes effect after a restart. actor is recorded by the audit hook.
func (p *Proxy) Restart(ctx context.Context, actor string) error {
	if _, err := p.run.Run(ctx, hostexec.Cmd{
		Name:  "docker",
		Args:  []string{"compose", "-p", ProxyName, "-f", p.ComposePath(), "restart"},
		Actor: actor,
	}); err != nil {
		return fmt.Errorf("restart %s: %w", ProxyName, err)
	}
	return nil
}

// EnsureRunning writes the compose file and runs `docker compose up -d`, which creates the container, starts it, or
// leaves it alone when it already matches. actor is recorded by the runner's audit hook.
func (p *Proxy) EnsureRunning(ctx context.Context, actor string) error {
	if err := os.MkdirAll(p.DataDir(), 0o755); err != nil {
		return fmt.Errorf("proxy data directory: %w", err)
	}
	want := composeFile(p.DataDir())
	if have, err := os.ReadFile(p.ComposePath()); err != nil || string(have) != want {
		if err := os.WriteFile(p.ComposePath(), []byte(want), 0o644); err != nil {
			return fmt.Errorf("write proxy compose file: %w", err)
		}
	}
	if _, err := p.run.Run(ctx, hostexec.Cmd{
		Name:  "docker",
		Args:  []string{"compose", "-p", ProxyName, "-f", p.ComposePath(), "up", "-d"},
		Actor: actor,
	}); err != nil {
		return fmt.Errorf("start %s: %w", ProxyName, err)
	}
	return nil
}
