// @file main.go
// @description Yard entry point: loads config and wires PocketBase, migrations and the server package.
//
// Only wiring lives here; feature code goes under backend/internal/<area>/.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase"
	"ganigeorgiev.com/pocketbase/pocketbase/cmd"
	"ganigeorgiev.com/pocketbase/pocketbase/plugins/migratecmd"

	"yard/internal/backups"
	"yard/internal/config"
	"yard/internal/selfupdate"
	"yard/internal/server"
	"yard/internal/web"

	// Migrations register themselves in init().
	_ "yard/migrations"
)

// Version is set at build time with -ldflags "-X main.Version=...".
var Version = "dev"

func main() {
	cfg := config.Load(os.LookupEnv)

	// The image's HEALTHCHECK runs every 30 seconds; it must not open the database, so it never reaches PocketBase.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		if err := healthcheck(healthURL(cfg.HTTPAddr)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	// The update helper runs in a container from the new image, beside the Yard it replaces: it must not open the
	// database either (internal/selfupdate).
	if len(os.Args) > 1 && os.Args[1] == "self-update" {
		os.Exit(selfupdate.RunCLI(os.Args[2:], os.Stdout, os.Stderr))
	}

	// `go run` builds into a go-build directory under the temp dir; treat that as development so automigrate and the
	// dashboard work out of the box. Only that exact case: Drift checks for any binary under the temp dir, but a Yard
	// binary started from /tmp on a server must not open the dashboard.
	cfg.Dev = cfg.Dev || isGoRun(os.Args[0], os.TempDir())

	applyPendingRestore(cfg)

	app := pocketbase.NewWithConfig(pocketbase.Config{DefaultDev: cfg.Dev, DefaultDataDir: cfg.PBDataDir()})

	migratecmd.MustRegister(app, app.RootCmd, migratecmd.Config{
		Dir:         "migrations",
		Automigrate: cfg.Dev,
	})

	// app.Start() would add these too, but with PocketBase's default address (127.0.0.1:8090). Registering them here
	// makes YARD_HTTP_ADDR the default of --http, so `yard serve` needs no flags in the image.
	serve := cmd.NewServeCommand(app, true)
	if err := setFlagDefault(serve.PersistentFlags().Lookup("http"), cfg.HTTPAddr); err != nil {
		log.Fatal(err)
	}
	app.RootCmd.AddCommand(serve, cmd.NewSuperuserCommand(app))

	server.Setup(app, cfg, Version, web.FS())

	if err := app.Execute(); err != nil {
		log.Fatal(err)
	}
}

// isGoRun reports whether the binary at exe was built by `go run`, which places it in <tmp>/go-build<digits>/.../exe.
func isGoRun(exe, tmp string) bool {
	rel, err := filepath.Rel(tmp, exe)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	first := strings.SplitN(filepath.ToSlash(rel), "/", 2)[0]
	return strings.HasPrefix(first, "go-build")
}

// applyPendingRestore swaps in a settings backup that was staged from the backups page. It runs before
// PocketBase opens its database. A failure is logged and Yard starts with what it has: a broken restore must never
// keep the box from booting.
func applyPendingRestore(cfg config.Config) {
	if cfg.DataRoot == "" {
		return
	}
	key := cfg.SecretKeyFile
	if key == "" {
		key = filepath.Join(cfg.DataRoot, "secret.key")
	}
	applied, err := backups.ApplyPendingRestore(backups.PendingOptions{
		RecoveryDir: filepath.Join(cfg.DataRoot, "restore-pending"), PBDataDir: cfg.PBDataDir(), KeyFile: key,
		AppsDir: filepath.ToSlash(filepath.Join(cfg.DataRoot, "apps")),
	})
	switch {
	case err != nil:
		log.Printf("yard: restoring the staged settings backup failed: %v", err)
	case applied:
		log.Printf("yard: restored the settings backup (the previous database and key were kept beside the new ones)")
	}
}
