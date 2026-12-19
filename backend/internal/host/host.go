// @file host.go
// @description Opens the host Yard manages: the real box (nsenter, D-Bus, docker.sock, /host) or the fake example box, with every gateway auditing into the audit log.
// Used by: internal/server (wiring); feature packages receive the pieces they need from the Host it returns.
//
// This is the one place that decides real versus fake (YARD_HOST), so no feature package ever branches on it.
package host

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/config"
	"yard/internal/confirm"
	"yard/internal/docker"
	"yard/internal/fakehost"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/sysbus"
)

// Host holds the gateways to the managed box and its Docker engine.
type Host struct {
	Exec hostexec.Runner
	// Local runs the binaries bundled in Yard's image (docker compose, restic) without nsenter.
	Local hostexec.Runner
	// Shell starts the admin host shell under a PTY; the same runner as Exec.
	Shell  hostexec.Starter
	Bus    sysbus.Bus
	Docker docker.Engine
	FS     *hostfs.FS
	// Confirm issues and checks the tokens destructive host commands need (userdel; disk erase).
	Confirm *confirm.Store
	// Fake is true for the example box, so the UI can say so.
	Fake bool
	// Registry answers the update checker's registry requests on the example box (no internet); nil on a real host.
	Registry http.RoundTripper
	// FakeMounts lists the filesystems the example box mounted after it started; nil on a real host.
	FakeMounts func() []fakehost.Mounted
	// FakeGraphics is the example box's graphics card, and FakeBoot makes the box look freshly restarted; nil on a real host.
	FakeGraphics *fakehost.Graphics
	FakeBoot     func()
}

// Close releases the D-Bus connection.
func (h *Host) Close() error {
	if h.Bus == nil {
		return nil
	}
	return h.Bus.Close()
}

// Open connects to the host cfg names. Destructive host commands are accepted only with a token from Host.Confirm,
// which a feature issues only after the person typed the confirmation.
func Open(ctx context.Context, app core.App, cfg config.Config, now func() time.Time) (*Host, error) {
	if cfg.Host == config.HostFake {
		return openFake(app, cfg, now)
	}
	fsys, err := hostfs.New(hostfs.Options{Root: cfg.HostRoot, Audit: fsAudit(app)})
	if err != nil {
		return nil, fmt.Errorf("host files: %w", err)
	}
	tokens := confirm.New(now)
	bus, err := sysbus.Connect(ctx, sysbus.Options{Audit: busAudit(app), Confirm: busConfirm(tokens)})
	if err != nil {
		return nil, fmt.Errorf("host d-bus: %w", err)
	}
	ns := hostexec.NewNsenter(hostexec.Options{Audit: execAudit(app), Confirm: tokens.Check})
	return &Host{
		Exec:    ns,
		Shell:   ns,
		Local:   hostexec.NewLocal(hostexec.Options{Audit: execAudit(app)}),
		Bus:     bus,
		Docker:  docker.NewClient(docker.DefaultSocket),
		FS:      fsys,
		Confirm: tokens,
	}, nil
}

func openFake(app core.App, cfg config.Config, now func() time.Time) (*Host, error) {
	tokens := confirm.New(now)
	box := fakehost.New(now, hostexec.Options{Audit: execAudit(app), Confirm: tokens.Check})
	// The fake box's files live in a scratch directory beside the data, never under a real /host.
	root := filepath.Join(filepath.Dir(app.DataDir()), "fakehost-root")
	if cfg.DataRoot != "" {
		root = filepath.Join(cfg.DataRoot, "fakehost-root")
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("fake host root: %w", err)
	}
	// /etc exists on every real host; Yard edits /etc/fstab in it.
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		return nil, fmt.Errorf("fake host root: %w", err)
	}
	fsys, err := hostfs.New(hostfs.Options{Root: root, Audit: fsAudit(app)})
	if err != nil {
		return nil, fmt.Errorf("fake host files: %w", err)
	}
	if err := seedFakePackages(root); err != nil {
		return nil, fmt.Errorf("fake host packages: %w", err)
	}
	box.UseFiles(fsys.ReadFile)
	if err := box.UseAccounts(root); err != nil {
		return nil, fmt.Errorf("fake host accounts: %w", err)
	}
	bus := sysbus.NewFake(sysbus.Options{Audit: busAudit(app), Confirm: busConfirm(tokens)})
	slow := time.Duration(0)
	if cfg.Dev {
		// Long enough to see a setup run.
		slow = 8 * time.Second
	}
	running, err := box.Graphics.Use(root, cfg.FakeGraphics, slow)
	if err != nil {
		return nil, fmt.Errorf("fake host graphics: %w", err)
	}
	boot := func() {
		box.Graphics.Boot()
		bus.Boot(now())
	}
	if running {
		boot()
	}
	return &Host{
		FakeGraphics: box.Graphics,
		FakeBoot:     boot,

		Exec:       box.Exec,
		Local:      box.Local,
		Bus:        bus,
		Shell:      box.Exec,
		Docker:     box.Docker,
		FS:         fsys,
		Confirm:    tokens,
		Fake:       true,
		Registry:   box.Docker.Registry(),
		FakeMounts: box.Disks.MountedData,
	}, nil
}

// logAudit writes one entry. A failed audit write can't fail the change that already happened, so it is logged loudly.
func logAudit(app core.App, e audit.Entry) {
	if e.Actor == "" {
		e.Actor = "system"
	}
	if err := audit.Log(app, e); err != nil {
		app.Logger().Error("audit write failed", "action", e.Action, "error", err)
	}
}

func execAudit(app core.App) func(hostexec.AuditRecord) {
	return func(r hostexec.AuditRecord) {
		logAudit(app, audit.Entry{Actor: r.Actor, Action: "host.run", Target: r.Line, Detail: map[string]any{
			"exitCode": r.ExitCode, "error": r.Err, "ms": r.Duration.Milliseconds(),
		}})
	}
}

func busAudit(app core.App) func(sysbus.Record) {
	return func(r sysbus.Record) {
		logAudit(app, audit.Entry{Actor: r.Actor, Action: r.Action, Target: r.Target, Detail: map[string]any{
			"error": r.Err, "ms": r.Duration.Milliseconds(),
		}})
	}
}

func fsAudit(app core.App) func(hostfs.Record) {
	return func(r hostfs.Record) {
		logAudit(app, audit.Entry{Actor: r.Actor, Action: "host." + r.Action, Target: r.Path, Detail: map[string]any{
			"hash": r.Hash, "error": r.Err,
		}})
	}
}

// seedFakePackages gives the example box the files host updates reads: its dpkg status, os-release and running kernel.
// Files that already exist are left alone, so a restart keeps whatever development changed.
func seedFakePackages(root string) error {
	files := map[string]string{
		"var/lib/dpkg/status":       fakehost.DpkgStatus,
		"etc/os-release":            "PRETTY_NAME=\"Ubuntu 24.04.3 LTS\"\nID=ubuntu\nVERSION_CODENAME=noble\n",
		"proc/sys/kernel/osrelease": "6.8.0-85-generic\n",
	}
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if _, err := os.Stat(p); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// busConfirm lets reboot and power-off through only with a live token for the host target (confirm.TargetHost), which
// internal/power issues after the person typed the host's name, or for a restart a setting or an update asked for.
func busConfirm(tokens *confirm.Store) func(token, action string) bool {
	return func(token, action string) bool { return tokens.Valid(token, action, confirm.TargetHost) }
}
