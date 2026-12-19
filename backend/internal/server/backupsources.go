// @file backupsources.go
// @description Adapters that give backups the disks and folders of Storage: backup disks by serial with their mount (empty while ejected or unplugged), the folders collection as host paths, and the hook that wakes the backup scheduler when a backup disk is mounted.
// Used by: wireBackups in backups.go, wireStorage in storage.go.
package server

import (
	"context"
	"sync"

	"yard/internal/backups"
	"yard/internal/disks"
	"yard/internal/folders"
)

// backupDiskViews is what the adapter needs of the disks service.
type backupDiskViews interface {
	Views() []disks.View
}

// backupDisks lists the disks marked as backup disks (role=backup). A disk that is unplugged, ejected or not
// mounted has an empty Mount, so a USB destination can say which disk it is waiting for.
type backupDisks struct{ d backupDiskViews }

func (b backupDisks) BackupDisks(context.Context) ([]backups.Disk, error) {
	var out []backups.Disk
	for _, v := range b.d.Views() {
		if v.Role != disks.RoleBackup {
			continue
		}
		disk := backups.Disk{Serial: v.Serial, Label: v.Name, Model: v.Model, SizeBytes: int64(v.Size)}
		if v.Attached && v.Mounted && !v.Ejected {
			disk.Mount = v.Mount
			if v.Usage != nil {
				disk.SizeBytes = int64(v.Usage.Size)
				if v.Usage.Size >= v.Usage.Used {
					disk.FreeBytes = int64(v.Usage.Size - v.Usage.Used)
				}
			}
		}
		out = append(out, disk)
	}
	return out, nil
}

// folderLister is what the adapter needs of the folders service.
type folderLister interface {
	List(ctx context.Context) ([]folders.View, error)
}

// backupFolders lists the folders collection as host paths (folders.HostPath, through View.Abs).
type backupFolders struct{ f folderLister }

func (b backupFolders) Folders(ctx context.Context) ([]backups.FolderInfo, error) {
	vs, err := b.f.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]backups.FolderInfo, 0, len(vs))
	for _, v := range vs {
		if v.Abs == "" {
			continue // its disk record is gone
		}
		out = append(out, backups.FolderInfo{ID: v.ID, Name: v.Name, Path: v.Abs, Available: v.Available})
	}
	return out, nil
}

// diskReady carries "a backup disk was mounted" from the disks service, which is built first, to the backup
// scheduler, which is built later.
type diskReady struct {
	mu sync.Mutex
	fn func()
}

func (r *diskReady) set(fn func()) {
	r.mu.Lock()
	r.fn = fn
	r.mu.Unlock()
}

func (r *diskReady) fire(string) {
	r.mu.Lock()
	fn := r.fn
	r.mu.Unlock()
	if fn != nil {
		fn()
	}
}
