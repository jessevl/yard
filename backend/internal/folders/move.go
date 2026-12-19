// @file move.go
// @description What a mass move (internal/moves) needs from the folders registry: reading one folder and pointing it at another disk once its files were copied there.
// Used by: internal/moves (through its Folders interface).
package folders

import (
	"fmt"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/disks"
)

// Get returns one folder.
func (s *Service) Get(id string) (View, error) {
	rec, err := s.app.FindRecordById(Collection, id)
	if err != nil {
		return View{}, ErrNotFound
	}
	disk, _ := s.app.FindRecordById(disks.Collection, rec.GetString("disk"))
	return s.viewOf(rec, disk, nil), nil
}

// Repoint changes where a folder is: the disk and the path on it. Its files are not touched; a move calls this after it copied
// them, so shares and backups that point at the folder follow it. The rules of Create apply to the new place.
func (s *Service) Repoint(id, diskID, path string) (View, error) {
	rec, err := s.app.FindRecordById(Collection, id)
	if err != nil {
		return View{}, ErrNotFound
	}
	rel, err := CleanPath(path)
	if err != nil {
		return View{}, err
	}
	disk, err := s.diskOf(diskID)
	if err != nil {
		return View{}, err
	}
	switch disk.GetString("role") {
	case disks.RoleData, disks.RoleBackup:
	case disks.RoleSystem:
		if rel != "srv" && !hasDirPrefix(rel, "srv") {
			return View{}, invalid("On the system disk, folders live under srv/ (for example srv/data).")
		}
	default:
		return View{}, invalid("Folders can be on data, backup and system disks.")
	}
	if recs := s.otherAt(id, disk.Id, rel); recs != "" {
		return View{}, conflict("%s is already a folder (%s).", rel, recs)
	}
	if other := s.overlapExcept(id, disk.Id, rel); other != "" {
		return View{}, &OverlapError{Folder: other}
	}
	rec.Set("disk", disk.Id)
	rec.Set("path", rel)
	if err := s.app.Save(rec); err != nil {
		return View{}, fmt.Errorf("save folder: %w", err)
	}
	return s.viewOf(rec, disk, nil), nil
}

func (s *Service) onDisk(diskID string) []*core.Record {
	recs, _ := s.app.FindAllRecords(Collection, dbx.HashExp{"disk": diskID})
	return recs
}

// otherAt names another folder at exactly this place, or "".
func (s *Service) otherAt(id, diskID, rel string) string {
	for _, r := range s.onDisk(diskID) {
		if r.Id != id && r.GetString("path") == rel {
			return r.GetString("name")
		}
	}
	return ""
}

// overlapExcept is overlap that ignores the folder being moved.
func (s *Service) overlapExcept(id, diskID, rel string) string {
	for _, r := range s.onDisk(diskID) {
		o := r.GetString("path")
		if r.Id != id && (hasDirPrefix(rel, o) || hasDirPrefix(o, rel)) {
			return r.GetString("name")
		}
	}
	return ""
}

func hasDirPrefix(p, dir string) bool {
	return len(p) > len(dir) && p[:len(dir)] == dir && p[len(dir)] == '/'
}
