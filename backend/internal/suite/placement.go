// @file placement.go
// @description Puts an app's bulk files on a Files disk at a fresh install: for each path the compose file's yard.files label names, a folder "<App> files" on the Files disk, recorded and created through the folders service, and a bind mount to it written into the compose file. State stays in ./data.
// Used by: install.go, api.go.
//
// Only a fresh install is placed; an installed app's compose file is never changed here. When state and files are on
// one disk, or no other Files disk is mounted, the file is left as it is: one ./data. Every mount Yard
// writes has bind.create_host_path false (compose.AddMounts), so a missing disk stops the app instead of filling the disk
// under the mount point.
package suite

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"yard/internal/compose"
	"yard/internal/disks"
	"yard/internal/folders"
)

// Storage is the disks service as the suite needs it.
type Storage interface {
	StoragePlaces() disks.Places
	Views() []disks.View
}

// FolderStore is the folders service as the suite needs it.
type FolderStore interface {
	Ensure(actor string, in folders.Input) (folders.View, bool, error)
	List(ctx context.Context) ([]folders.View, error)
	Delete(id string) error
}

// Disk names a disk in an answer.
type Disk struct {
	Serial string `json:"serial"`
	Name   string `json:"name"`
}

// Placement is where an app's state and files live: Files is null when they sit together.
type Placement struct {
	State *Disk `json:"state"`
	Files *Disk `json:"files"`
	// FilesInState is true for an installed app whose files still sit inside its ./data:
	// the screens offer "Move them to <Files disk>" (a split, moves app-files).
	FilesInState bool `json:"filesInState"`
}

func diskOf(p *disks.Place) *Disk {
	if p == nil {
		return nil
	}
	return &Disk{Serial: p.Serial, Name: p.Name}
}

// filesPaths lists the container paths the compose file marks as files, by service.
func filesPaths(text, id string) ([]compose.Mount, error) {
	a := compose.Analyze(context.Background(), text, compose.Options{Slug: id})
	if !a.Valid {
		msg := "The bundled compose file is not valid."
		if len(a.Errors) > 0 {
			msg = a.Errors[0].Message
		}
		return nil, fmt.Errorf("%s", msg)
	}
	var out []compose.Mount
	for _, s := range a.Services {
		for _, p := range s.Files {
			out = append(out, compose.Mount{Service: s.Name, Target: p})
		}
	}
	return out, nil
}

// place decides where files go for a new install and, when they leave the state's disk, makes the folders and
// writes the mounts. undo removes the folder records this call made (never a directory, never a record that was
// there before); call it when the install fails after place succeeded.
func (s *Service) place(actor string, a App, text string, req InstallRequest) (string, Placement, func(), error) {
	noop := func() {}
	if s.opts.Storage == nil {
		return text, Placement{}, noop, nil
	}
	places := s.opts.Storage.StoragePlaces()
	plc := Placement{State: diskOf(places.Apps)}
	files, err := s.filesDisk(req, places)
	if err != nil || files == nil {
		return text, plc, noop, err
	}
	mounts, err := filesPaths(text, a.ID)
	if err != nil {
		return "", plc, noop, fmt.Errorf("read the files of %s: %w", a.Name, err)
	}
	if len(mounts) == 0 {
		return text, plc, noop, nil
	}
	var made []string
	undo := func() {
		for _, id := range made {
			_ = s.opts.Folders.Delete(id)
		}
	}
	used := map[string]bool{}
	for i := range mounts {
		seg := path.Base(mounts[i].Target)
		if used[seg] {
			undo()
			return "", plc, noop, &Problem{fmt.Sprintf("%s keeps two files folders called %s, so Yard cannot place them on another disk.", a.Name, seg)}
		}
		used[seg] = true
		name := a.Name + " files"
		if len(mounts) > 1 {
			name += " (" + seg + ")"
		}
		rel := path.Join("apps", a.ID, seg)
		v, created, err := s.opts.Folders.Ensure(actor, folders.Input{Name: name, Disk: files.ID, Path: rel})
		if err != nil {
			undo()
			var overlap *folders.OverlapError
			if errors.As(err, &overlap) {
				return "", plc, noop, &Problem{fmt.Sprintf("Yard could not make the files folder of %s on %s: the folder %q already covers that place. Remove that folder in Storage first (its files stay on the disk), then install again.", a.Name, files.Name, overlap.Folder)}
			}
			return "", plc, noop, &Problem{"Yard could not make the files folder of " + a.Name + " on " + files.Name + ". " + err.Error()}
		}
		if created {
			made = append(made, v.ID)
		}
		mounts[i].Source = folders.HostPath(files.Mount, rel)
	}
	out, err := compose.AddMounts(text, mounts)
	if err != nil {
		undo()
		return "", plc, noop, fmt.Errorf("add the files mounts of %s: %w", a.Name, err)
	}
	plc.Files = &Disk{Serial: files.Serial, Name: files.Name}
	return out, plc, undo, nil
}

// filesDisk is the disk the files go to, or nil to keep them with the state. An explicit choice must be usable.
func (s *Service) filesDisk(req InstallRequest, places disks.Places) (*disks.View, error) {
	if req.KeepFilesWithState {
		return nil, nil
	}
	serial := req.FilesDisk
	if serial == "" {
		if places.Files == nil {
			return nil, nil
		}
		serial = places.Files.Serial
	}
	var v *disks.View
	for _, d := range s.opts.Storage.Views() {
		if d.Serial == serial {
			d := d
			v = &d
		}
	}
	explicit := req.FilesDisk != ""
	switch {
	case v == nil:
		if explicit {
			return nil, &Problem{"That disk is not known to Yard."}
		}
		return nil, nil
	case explicit && (!v.Mounted || v.Ejected || !v.Attached):
		return nil, &Problem{fmt.Sprintf("Disk %s is not ready. Connect it, then try again.", v.Name)}
	case explicit && !slices.Contains(v.Use, disks.UseFiles):
		return nil, &Problem{fmt.Sprintf("Disk %s is not in use for files. Choose another disk, or set it to Files in Storage.", v.Name)}
	case v.Role != disks.RoleData:
		// The system disk is where ./data already is.
		if explicit && (places.Apps == nil || places.Apps.Serial != v.Serial) {
			return nil, &Problem{"Choose a data disk for the files."}
		}
		return nil, nil
	case places.Apps != nil && places.Apps.Serial == v.Serial:
		return nil, nil
	}
	return v, nil
}

// placementOf is where an installed app's state and files are now, read from its compose file; for an app that is not
// installed it is where an install would put them.
func (s *Service) placementOf(a App) Placement {
	if s.opts.Storage == nil {
		return Placement{}
	}
	places := s.opts.Storage.StoragePlaces()
	plc := Placement{State: diskOf(places.Apps)}
	if a.Media {
		plc.Files = s.mediaFilesDisk(a, places.Files)
		return plc
	}
	if _, installed := s.deploy.State(a.ID); !installed {
		if v, _ := s.filesDisk(InstallRequest{}, places); v != nil {
			plc.Files = &Disk{Serial: v.Serial, Name: v.Name}
		}
		return plc
	}
	text, err := s.deploy.ComposeText(a.ID)
	if err != nil {
		return plc
	}
	an := compose.Analyze(context.Background(), text, compose.Options{Slug: a.ID})
	state, files := disksOfCompose(an, a.ID, s.diskUnder)
	if state != nil {
		plc.State = state
	}
	plc.Files = files
	plc.FilesInState = files == nil && len(SplitsOf(text, a.ID)) > 0
	return plc
}

// disksOfCompose says which disk an installed app's state and files are on, from its analysed compose file: the disk under
// the source of a bind outside the app's folder, files for a target the yard.files label names and state for any other
// (a state move to another Apps disk writes one). A nil state means the state is where Yard keeps apps, ./data.
func disksOfCompose(an compose.Analysis, id string, under func(string) *Disk) (state, files *Disk) {
	isFiles := func(t string) bool {
		for _, svc := range an.Services {
			if slices.Contains(svc.Files, t) {
				return true
			}
		}
		return false
	}
	for _, fo := range an.Folders {
		if fo.InApp || fo.ReadOnly || fo.Kind != "folder" {
			continue
		}
		d := under(fo.Path)
		if d == nil {
			continue
		}
		for _, t := range fo.Targets {
			switch {
			case isFiles(t) && files == nil:
				files = d
			case !isFiles(t) && state == nil && strings.Contains(fo.Path, "/apps/"+id+"/"):
				state = d
			}
		}
	}
	return state, files
}

// diskUnder is the disk whose recorded mount is the longest prefix of p.
func (s *Service) diskUnder(p string) *Disk {
	var best *disks.View
	for _, v := range s.opts.Storage.Views() {
		if v.Mount == "" || v.Mount == "/" || !(p == v.Mount || strings.HasPrefix(p, strings.TrimSuffix(v.Mount, "/")+"/")) {
			continue
		}
		if best == nil || len(v.Mount) > len(best.Mount) {
			v := v
			best = &v
		}
	}
	if best == nil {
		return nil
	}
	return &Disk{Serial: best.Serial, Name: best.Name}
}

// PlacementOf is where the app's state and files live (or would go for a new install), for the catalogue's list.
func (s *Service) PlacementOf(id string) Placement {
	a, ok := Find(id)
	if !ok {
		return Placement{}
	}
	return s.placementOf(a)
}

// SplitsOf says which of a suite app's files paths still sit inside another bind of its installed compose file: the files
// of an app that keeps everything in one ./data. It is empty for an app that is not a suite app, whose files
// already have a bind of their own, or whose compose file cannot be read.
func SplitsOf(text, id string) []compose.FilesSplit {
	a, ok := Find(id)
	if !ok {
		return nil
	}
	bundled, err := a.Compose()
	if err != nil {
		return nil
	}
	want, err := filesPaths(bundled, id)
	if err != nil {
		return nil
	}
	return compose.FindSplits(compose.Analyze(context.Background(), text, compose.Options{Slug: id}), want)
}

// FilesPaths lists the container paths a compose file marks as files (yard.files), for the catalogue.
func FilesPaths(text, id string) ([]string, error) {
	ms, err := filesPaths(text, id)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Target)
	}
	return out, nil
}
