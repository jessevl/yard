// @file appsdisk.go
// @description The two questions the box-wide Apps disk asks the host: is any app installed, and is /srv/yard/apps a mount point, both on the host and in Yard's own container.
// Used by: storage.go (wiring of disks.Options).
//
// The container sees the host's bind only when /srv/yard is mounted rslave (deploy/docker-compose.yml). Without it the host
// has the bind and Yard still writes to the folder underneath, so a mount that only one side sees counts as not mounted.
package server

import (
	"context"
	"errors"
	"io/fs"
	"os"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/docker"
	"yard/internal/metrics"
)

// appsInstalled says whether Yard has a record of an app or anything lives in /srv/yard/apps: either would be hidden by a bind.
func appsInstalled(app core.App) func(ctx context.Context) (bool, error) {
	return func(context.Context) (bool, error) {
		n, err := app.CountRecords("apps")
		if err != nil {
			return false, err
		}
		if n > 0 {
			return true, nil
		}
		entries, err := os.ReadDir(docker.AppsDir)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return len(entries) > 0, nil
	}
}

// isMountPoint says path is mounted in PID 1's table (the host) and in this process's own (Yard's container).
func isMountPoint(path string) bool {
	return inMountTable("/proc/1/mounts", path) && inMountTable("/proc/self/mounts", path)
}

func inMountTable(file, path string) bool {
	raw, err := os.ReadFile(file)
	if err != nil {
		return false
	}
	for _, m := range metrics.ParseMounts(raw) {
		if m.Point == path {
			return true
		}
	}
	return false
}
