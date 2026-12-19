// @file restore.go
// @description Disks after a settings restore: the restored database names disks by serial; on a new box a disk that is present is matched by its filesystem UUID, Yard's fstab block is rewritten from the records, and only the disks that are present get mounted. The rest stay known and wait for their disk.
// Used by: internal/server (the restore step after a restart).
//
// Writing the block for disks that are not here is safe: every line has nofail (fstab.go), so the boot goes on without
// them. Nothing outside Yard's block is touched, and nothing is formatted or erased.
package disks

import (
	"context"
	"fmt"
	"sort"
)

// RestoredDisks says what a restore did to the disk records.
type RestoredDisks struct {
	// Rebound are disks whose serial changed (a different enclosure or adapter) but whose filesystem UUID matched.
	Rebound []string `json:"rebound"`
	// Waiting are known disks that are not attached, by name.
	Waiting []string `json:"waiting"`
}

func (d Device) hasUUID(uuid string) bool {
	if uuid == "" {
		return false
	}
	if d.UUID == uuid {
		return true
	}
	for _, c := range d.Children {
		if c.UUID == uuid {
			return true
		}
	}
	return false
}

// RestoreRecords matches the restored disk records to the disks on this box, rewrites Yard's fstab block and mounts
// what is present.
func (s *Service) RestoreRecords(ctx context.Context, actor string) (RestoredDisks, error) {
	out := RestoredDisks{Rebound: []string{}, Waiting: []string{}}
	if err := s.Refresh(ctx); err != nil {
		return out, fmt.Errorf("read the disks: %w", err)
	}
	s.mu.Lock()
	devs := append([]Device(nil), s.devs...)
	s.mu.Unlock()
	attached, bound := map[string]bool{}, map[string]bool{}
	for _, d := range devs {
		attached[diskKey(d)] = true
	}
	recs, err := s.app.FindAllRecords(Collection)
	if err != nil {
		return out, fmt.Errorf("read disk records: %w", err)
	}
	for _, rec := range recs {
		key := rec.GetString("serial")
		if attached[key] || rec.GetString("role") == RoleSystem {
			continue
		}
		matched := false
		for _, d := range devs {
			if dk := diskKey(d); !bound[dk] && s.record(dk) == nil && d.hasUUID(rec.GetString("uuid")) {
				rec.Set("serial", dk)
				if err := s.app.Save(rec); err != nil {
					return out, fmt.Errorf("rebind %s: %w", rec.GetString("name"), err)
				}
				bound[dk] = true
				out.Rebound = append(out.Rebound, rec.GetString("name"))
				matched = true
				break
			}
		}
		if !matched {
			out.Waiting = append(out.Waiting, rec.GetString("name"))
		}
	}
	sort.Strings(out.Rebound)
	sort.Strings(out.Waiting)
	if err := s.SyncFstab(actor); err != nil {
		return out, err
	}
	// Refresh mounts every present, managed disk that is not ejected (automount); absent ones are skipped.
	if err := s.Refresh(ctx); err != nil {
		return out, fmt.Errorf("mount the disks that are here: %w", err)
	}
	return out, nil
}
