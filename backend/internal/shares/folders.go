// @file folders.go
// @description Where a share's folder is on the host, and who can be given access: the folder source (the `folders` collection of the disks work, or the example folders of the fake box) and the people list (the `users` collection).
// Used by: Service (service.go) and the options endpoint.
//
// Why an interface: tests and the missing-folder case swap the source. A folder's path in the `folders` collection is
// relative to its disk's mount point; folders.HostPath turns it into the host path, the same way the folders feature
// does, so shares never guess a folder's place on their own.
package shares

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/accounts"

	"yard/internal/folders"
)

// Folder is a named path on one disk, as a share needs it.
type Folder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Disk names the disk the folder is on, for the picker.
	Disk string `json:"disk"`
	// Path is where the folder is on the host.
	Path string `json:"path"`
	// UsedBytes is the folder's size when the source already knows it (the fake box); nil means measure it.
	UsedBytes *int64 `json:"-"`
}

// Folders lists the folders shares can point at.
type Folders interface {
	List(ctx context.Context) ([]Folder, error)
}

// RecordFolders reads the `folders` and `disks` collections.
type RecordFolders struct{ App core.App }

// List implements Folders. Without a folders collection there are no folders.
func (r RecordFolders) List(context.Context) ([]Folder, error) {
	if _, err := r.App.FindCollectionByNameOrId("folders"); err != nil {
		return nil, nil
	}
	recs, err := r.App.FindRecordsByFilter("folders", "id != ''", "name", 0, 0)
	if err != nil {
		return nil, fmt.Errorf("list folders: %w", err)
	}
	mounts, names := map[string]string{}, map[string]string{}
	if _, err := r.App.FindCollectionByNameOrId("disks"); err == nil {
		disks, err := r.App.FindRecordsByFilter("disks", "id != ''", "", 0, 0)
		if err != nil {
			return nil, fmt.Errorf("list disks: %w", err)
		}
		for _, d := range disks {
			mounts[d.Id] = d.GetString("mount")
			names[d.Id] = d.GetString("name")
		}
	}
	out := make([]Folder, 0, len(recs))
	for _, rec := range recs {
		disk := rec.GetString("disk")
		mount := mounts[disk]
		p := rec.GetString("path")
		// A folder path is relative to its disk's mount (folders.CleanPath); a stored path that is not is ignored.
		if mount == "" || strings.HasPrefix(p, "/") {
			continue
		}
		p = folders.HostPath(mount, p)
		label := names[disk]
		if label == "" {
			label = mount
		}
		out = append(out, Folder{ID: rec.Id, Name: rec.GetString("name"), Disk: label, Path: path.Clean(p)})
	}
	return out, nil
}

// Person is an account that can be given access to a share.
type Person struct {
	ID        string `json:"id"`
	LinuxName string `json:"linuxName"`
	Role      string `json:"role"`
	// Samba is the state of the person's Samba user (accounts.PersonSamba.Samba). Only "ok" and "changed" people can open a
	// share; "" means unknown (no people source), which counts as ok.
	Samba string `json:"samba"`
	// SambaName is the Samba user the person opens shares as: the hidden share account (yp-<name>) or an adopted
	// Linux user. Empty means the person's name (the stand-in people source and tests).
	SambaName string `json:"-"`
}

// sambaName is the name Samba's valid users, read list and write list use for the person.
func (p Person) sambaName() string {
	if p.SambaName != "" {
		return p.SambaName
	}
	return p.LinuxName
}

// People lists the accounts, admins and shares-only, by Linux name.
func People(app core.App) ([]Person, error) {
	recs, err := app.FindRecordsByFilter("users", "linuxName != ''", "linuxName", 0, 0)
	if err != nil {
		return nil, fmt.Errorf("list people: %w", err)
	}
	out := make([]Person, 0, len(recs))
	for _, r := range recs {
		out = append(out, Person{ID: r.Id, LinuxName: r.GetString("linuxName"), Role: r.GetString("role")})
	}
	return out, nil
}

// PeopleSource is what the shares need from the people feature (accounts.Service): who exists and whether each
// person's Samba user is in place. Access only reaches `valid users` for people whose Samba user works.
type PeopleSource interface {
	ListPeople(ctx context.Context) ([]accounts.PersonSamba, error)
}

// sambaReady is true for the Samba states in which a person can open a share.
func sambaReady(state string) bool { return state == "" || state == "ok" || state == "changed" }

// people lists the accounts to offer and to build access from: through the people feature when it is wired (with
// their Samba state), straight from the users collection otherwise.
func (s *Service) people(ctx context.Context) ([]Person, error) {
	if s.opts.People == nil {
		return People(s.app)
	}
	ps, err := s.opts.People.ListPeople(ctx)
	if err != nil {
		return nil, fmt.Errorf("list people: %w", err)
	}
	out := make([]Person, 0, len(ps))
	for _, p := range ps {
		out = append(out, Person{ID: p.ID, LinuxName: p.LinuxName, Role: p.Role, Samba: p.Samba, SambaName: p.SambaName})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LinuxName < out[j].LinuxName })
	return out, nil
}
