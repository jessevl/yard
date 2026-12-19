// @file browse.go
// @description GET /api/yard/moves/browse: the child folders of a path on a mounted, recorded disk, so a person can pick what to copy in.
// Used by: api.go (Routes).
//
// Names and a quick count of what is one level down, never recursive sizes: walking a USB backup with millions of files
// to draw a list would take minutes (the plan gives sizes). `..` and any path that resolves outside the disk's mount are refused.
package moves

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
)

// maxBrowse caps one listing; Truncated says when a folder had more.
const maxBrowse = 500

// BrowseFolder is one child folder.
type BrowseFolder struct {
	Name string `json:"name"`
	// Entries is how many files and folders are directly inside it.
	Entries int `json:"entries"`
}

// Listing is the answer of browse.
type Listing struct {
	Disk      string         `json:"disk"`
	Path      string         `json:"path"`
	Folders   []BrowseFolder `json:"folders"`
	Truncated bool           `json:"truncated"`
}

func (s *Service) browse(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	q := e.Request.URL.Query()
	l, err := s.Browse(q.Get("disk"), q.Get("path"))
	if err != nil {
		return fail(e, err, "Could not read the disk's folders.")
	}
	return e.JSON(http.StatusOK, l)
}

// Browse lists the folders directly under rel on the disk with the given serial.
func (s *Service) Browse(serial, rel string) (Listing, error) {
	v, ok := s.diskBySerial(serial)
	if !ok {
		return Listing{}, invalid("That disk is not one Yard knows.")
	}
	if !v.Mounted || v.Mount == "" {
		return Listing{}, conflict("The disk %s is not ready.", v.Name)
	}
	if strings.ContainsRune(rel, 0) || slicesHas(strings.Split(rel, "/"), "..") {
		return Listing{}, invalid("A path may not use \"..\".")
	}
	clean := strings.Trim(path.Clean("/"+rel), "/")
	host := path.Join(v.Mount, clean)
	root, err := s.opts.FS.Resolve(v.Mount)
	if err != nil {
		return Listing{}, err
	}
	dir, err := s.opts.FS.Resolve(host)
	if err != nil {
		return Listing{}, invalid("That folder is not on the disk.")
	}
	if dir != root && !strings.HasPrefix(dir, strings.TrimSuffix(root, "/")+"/") {
		return Listing{}, invalid("That folder is not on the disk.")
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return Listing{}, ErrNotFound
		}
		return Listing{}, err
	}
	l := Listing{Disk: serial, Path: clean, Folders: []BrowseFolder{}}
	for _, en := range ents {
		if !en.IsDir() || en.Type()&os.ModeSymlink != 0 || (clean == "" && en.Name() == "lost+found") {
			continue
		}
		if len(l.Folders) >= maxBrowse {
			l.Truncated = true
			break
		}
		n := 0
		if sub, err := os.ReadDir(filepath.Join(dir, en.Name())); err == nil {
			n = len(sub)
		}
		l.Folders = append(l.Folders, BrowseFolder{Name: en.Name(), Entries: n})
	}
	sort.Slice(l.Folders, func(i, j int) bool { return strings.ToLower(l.Folders[i].Name) < strings.ToLower(l.Folders[j].Name) })
	return l, nil
}

func slicesHas(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}
