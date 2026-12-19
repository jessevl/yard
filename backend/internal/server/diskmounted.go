// @file diskmounted.go
// @description A late-bound hook between the disks service (built first) and the apps actions (built later): when a data or backup disk becomes mounted, apps that it stopped start again.
// Used by: server.go and storage.go (wiring).
package server

import (
	"context"
	"sync"

	"yard/internal/apps"
	"yard/internal/disks"
)

// diskMounted holds the function the disks service calls from OnDiskReady.
type diskMounted struct {
	mu sync.Mutex
	fn func(v disks.View)
}

func (m *diskMounted) set(fn func(v disks.View)) {
	m.mu.Lock()
	m.fn = fn
	m.mu.Unlock()
}

func (m *diskMounted) fire(v disks.View) {
	m.mu.Lock()
	fn := m.fn
	m.mu.Unlock()
	if fn != nil {
		fn(v)
	}
}

// startAppsOnDisk starts again what a returned disk had kept from starting. It works in the background: the disks
// service calls it from its inventory, which must not wait for Docker.
func startAppsOnDisk(act *apps.Actions, log func(msg string, args ...any)) func(v disks.View) {
	return func(v disks.View) {
		if v.Mount == "" || v.Mount == "/" {
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), apps.DiskReturnedTimeout)
			defer cancel()
			// The Apps disk's apps bind /srv/yard/apps/<slug>, which is not under the disk's own mount point.
			mounts := []string{v.Mount}
			if v.AppsBound {
				mounts = append(mounts, disks.AppsDir)
			}
			for _, m := range mounts {
				if err := act.DiskReturned(ctx, v.Name, m); err != nil {
					log("start apps after disk returned", "disk", v.Name, "error", err)
				}
			}
		}()
	}
}
