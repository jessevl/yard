// @file map.go
// @description The storage map read model: which parts (apps' data, folders, shares, the rest) sit on which disk, how big they are and how well each is backed up. Build is a pure function of its inputs.
// Used by: service.go (Service.Map), which feeds the Disks page, Overview, an app's panel and Backups.
package storagemap

import (
	"path"
	"sort"
	"strings"
	"time"
)

// Backup states of a part.
const (
	StateCovered   = "covered"
	StateStale     = "stale"
	StateFailing   = "failing"
	StateUncovered = "uncovered"
	StateSkipped   = "skipped"
	StateNone      = "none"
)

// Part kinds.
const (
	KindApp    = "app"
	KindFolder = "folder"
	KindShare  = "share"
	KindOther  = "other"
)

// Roles of an app part.
const (
	RoleData  = "data"
	RoleFiles = "files"
)

// Disk is a recorded disk, as the storage map needs it.
type Disk struct {
	Serial, Name, Role string
	Use                []string
	// Mount is where the disk is mounted ("/" for the system disk); the recorded mount for a disk that is away.
	Mount      string
	Size, Used uint64
	HasUsage   bool
	Attached   bool
	Mounted    bool
}

// Folder is a folder Yard knows, with its measured size.
type Folder struct {
	ID, Name, Abs string
	Bytes         *uint64
	// State and Error say why Bytes is nil: measuring, pending or failed, and the reason for a failure.
	State, Error string
	// Apps are the names of the apps that use it.
	Apps []string
}

// Place is one bind-mount path of an app with its size (nil until measured).
type Place struct {
	Path  string
	Bytes *uint64
	// Files is true when the app's yard.files label names this bind (bulk files); false is its state.
	Files bool
	// Owned marks a folder the app owns inside a files bind that other apps share (yard.files.owned). Inside a Yard folder
	// it is still shown, as a part of its own that is not counted again in the disk's totals; any other place inside a
	// Yard folder belongs to the folder.
	Owned bool
	// State and Error say why Bytes is nil: measuring, pending or failed, and the reason for a failure.
	State, Error string
}

// App is an app and the host paths it binds.
type App struct {
	Slug, Name string
	Places     []Place
}

// Share is an SMB share and the folder it serves.
type Share struct{ Name, FolderID string }

// Cover is how the backups see one app or folder (backups.CoverageItem).
type Cover struct {
	Kind, Ref        string
	JobIDs           []string
	Covered, Ignored bool
}

// Job is what the map needs to know of a backup job.
type Job struct {
	ID, Name string
	// Weekly is true for a weekly schedule; every other schedule counts as daily.
	Weekly bool
	// Failed is true when the job's last run failed (its status is failed).
	Failed bool
	// LastSuccess is the newest run that made restore points, in any destination.
	LastSuccess *time.Time
}

// Inputs is everything Build reads.
type Inputs struct {
	Disks    []Disk
	Folders  []Folder
	Apps     []App
	Shares   []Share
	Coverage []Cover
	Jobs     []Job
}

// Backup is a part's backup standing.
type Backup struct {
	State string     `json:"state"`
	Jobs  []string   `json:"jobs"`
	Last  *time.Time `json:"last"`
	// failing are the names of the covering jobs whose last run failed, for the summary.
	failing []string
}

// Part is something on a disk.
type Part struct {
	Kind string `json:"kind"`
	// Role tells an app's state ("data") from its bulk files ("files"); set on app parts only.
	Role  string   `json:"role,omitempty"`
	Ref   string   `json:"ref"`
	Label string   `json:"label"`
	Apps  []string `json:"apps"`
	Path  string   `json:"path"`
	Bytes *uint64  `json:"bytes"`
	// State and Error are there only while Bytes is null: measuring, pending or failed, and why it failed.
	State  string `json:"state,omitempty"`
	Error  string `json:"error,omitempty"`
	Backup Backup `json:"backup"`
	// InFolder is set on an app part that lies inside a Yard folder (the app owns that part of a shared folder). Its bytes
	// are part of the folder's, so the disk's "everything else" does not subtract them again.
	InFolder *FolderRef `json:"inFolder,omitempty"`
	// who is the name the sentences use ("Drift's files", "the Family share", "Media").
	who    string
	plural bool
}

// FolderRef names the Yard folder a part lies inside.
type FolderRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// DiskMap is one disk with its parts.
type DiskMap struct {
	Serial   string   `json:"serial"`
	Name     string   `json:"name"`
	Role     string   `json:"role"`
	Use      []string `json:"use"`
	Bytes    uint64   `json:"bytes"`
	Free     uint64   `json:"free"`
	Attached bool     `json:"attached"`
	Mounted  bool     `json:"mounted"`
	Parts    []Part   `json:"parts"`
	IfLost   string   `json:"ifLost"`
}

// Summary is the one sentence under the bars, and the worst state behind it.
type Summary struct {
	Sentence string `json:"sentence"`
	Worst    string `json:"worst"`
}

// Map is the storage map.
type Map struct {
	Disks   []DiskMap `json:"disks"`
	Summary Summary   `json:"summary"`
}

const (
	otherSystem = "Ubuntu, Docker and other files"
	otherDisk   = "Other files"
)

// stale thresholds: a job is stale when its newest success is older than twice its interval. Custom schedules count as daily.
const (
	dailyInterval  = 24 * time.Hour
	weeklyInterval = 7 * 24 * time.Hour
)

func within(p, root string) bool {
	return p == root || strings.HasPrefix(p, strings.TrimSuffix(root, "/")+"/")
}

// Build places every part on a disk and works out its backup state and the sentences. It does no I/O.
func Build(in Inputs, now time.Time) Map {
	cov := map[string]Cover{}
	for _, c := range in.Coverage {
		cov[c.Kind+":"+c.Ref] = c
	}
	jobs := map[string]Job{}
	for _, j := range in.Jobs {
		jobs[j.ID] = j
	}
	// diskOf is the disk whose mount is the longest prefix of the path.
	diskOf := func(p string) int {
		best, bl := -1, -1
		for i, d := range in.Disks {
			if d.Mount != "" && within(p, d.Mount) && len(d.Mount) > bl {
				best, bl = i, len(d.Mount)
			}
		}
		return best
	}
	parts := make([][]Part, len(in.Disks))
	shareOf := map[string]string{}
	for _, s := range in.Shares {
		if cur, ok := shareOf[s.FolderID]; !ok || s.Name < cur {
			shareOf[s.FolderID] = s.Name
		}
	}

	for _, f := range in.Folders {
		i := diskOf(f.Abs)
		if i < 0 {
			continue
		}
		p := Part{Kind: KindFolder, Ref: f.ID, Label: f.Name, Apps: nonNil(f.Apps), Path: f.Abs, Bytes: f.Bytes, who: f.Name}
		if f.Bytes == nil {
			p.State, p.Error = f.State, f.Error
		}
		if sh, ok := shareOf[f.ID]; ok {
			p.Kind, p.Label, p.who = KindShare, sh, "the "+sh+" share"
		}
		p.Backup = backupOf(cov["folder:"+path.Clean(f.Abs)], jobs, now)
		parts[i] = append(parts[i], p)
	}

	for _, a := range in.Apps {
		type group struct {
			files bool
			path  string
			bytes *uint64
			// state and why explain a nil bytes: measuring beats pending beats failed.
			state, why string
		}
		// One part per disk and role: an app's data and its files on the same disk are two parts.
		// A part inside a Yard folder is one more key: folder is the folder's id, "" for the others.
		type gkey struct {
			disk   int
			files  bool
			folder string
		}
		groups := map[gkey]*group{}
		var order []gkey
		for _, pl := range a.Places {
			fi := insideFolder(pl.Path, in.Folders)
			if fi >= 0 && !pl.Owned {
				continue
			}
			i := diskOf(pl.Path)
			if i < 0 {
				continue
			}
			k := gkey{disk: i, files: pl.Files}
			if fi >= 0 {
				k.folder = in.Folders[fi].ID
			}
			g, ok := groups[k]
			if !ok {
				g = &group{path: pl.Path, files: pl.Files}
				groups[k] = g
				order = append(order, k)
				var zero uint64
				g.bytes = &zero
			} else if pl.Path < g.path {
				g.path = pl.Path
			}
			if pl.Bytes == nil {
				g.bytes = nil
				g.state, g.why = worse(g.state, g.why, pl.State, pl.Error)
			} else if g.bytes != nil {
				*g.bytes += *pl.Bytes
			}
		}
		for _, k := range order {
			g := groups[k]
			role := RoleData
			if g.files {
				role = RoleFiles
			}
			p := Part{Kind: KindApp, Role: role, Ref: a.Slug, Label: a.Name, Apps: []string{a.Name}, Path: g.path, Bytes: g.bytes,
				State: g.state, Error: g.why, Backup: backupOf(cov["app:"+a.Slug], jobs, now), who: a.Name + "'s files", plural: true}
			if k.folder != "" {
				for _, f := range in.Folders {
					if f.ID == k.folder {
						p.InFolder = &FolderRef{ID: f.ID, Name: f.Name}
						// Files inside a folder that a job includes are backed up with it, whatever the app's own coverage says.
						if p.Backup.State == StateUncovered {
							if fb := backupOf(cov["folder:"+path.Clean(f.Abs)], jobs, now); fb.State != StateUncovered {
								p.Backup = fb
							}
						}
					}
				}
			}
			parts[k.disk] = append(parts[k.disk], p)
		}
	}

	out := Map{Disks: []DiskMap{}}
	var all []Part
	for i, d := range in.Disks {
		ps := parts[i]
		sort.SliceStable(ps, func(a, b int) bool {
			ba, bb := size(ps[a]), size(ps[b])
			if ba != bb {
				return ba > bb
			}
			return ps[a].Label < ps[b].Label
		})
		if d.Mounted && d.HasUsage {
			var known uint64
			for _, p := range ps {
				if p.InFolder == nil { // its bytes are in the folder's already
					known += size(p)
				}
			}
			if d.Used > known {
				label := otherDisk
				if d.Role == "system" {
					label = otherSystem
				}
				o := d.Used - known
				ps = append(ps, Part{Kind: KindOther, Ref: d.Serial, Label: label, Apps: []string{}, Path: d.Mount, Bytes: &o, Backup: Backup{State: StateNone, Jobs: []string{}}})
			}
		}
		dm := DiskMap{Serial: d.Serial, Name: d.Name, Role: d.Role, Use: nonNil(d.Use), Bytes: d.Size, Attached: d.Attached, Mounted: d.Mounted, Parts: ps}
		if dm.Parts == nil {
			dm.Parts = []Part{}
		}
		if d.HasUsage && d.Size > d.Used {
			dm.Free = d.Size - d.Used
		}
		// A part inside a folder is judged with the folder: the sentences name each thing once.
		var judged []Part
		for _, p := range ps {
			if p.InFolder == nil {
				judged = append(judged, p)
			}
		}
		dm.IfLost = IfLost(judged, now)
		out.Disks = append(out.Disks, dm)
		all = append(all, judged...)
	}
	out.Summary = summarize(all, now)
	return out
}

// worse picks which of two unmeasured states a group of paths shows: measuring, then pending, then failed.
func worse(a, aWhy, b, bWhy string) (string, string) {
	rank := func(s string) int {
		switch s {
		case "measuring":
			return 3
		case "pending":
			return 2
		case "failed":
			return 1
		}
		return 0
	}
	if rank(b) > rank(a) {
		return b, bWhy
	}
	return a, aWhy
}

// insideFolder is the index of the folder p lies inside (the deepest one), or -1.
func insideFolder(p string, fs []Folder) int {
	best := -1
	for i, f := range fs {
		if within(p, f.Abs) && (best < 0 || len(f.Abs) > len(fs[best].Abs)) {
			best = i
		}
	}
	return best
}

func size(p Part) uint64 {
	if p.Bytes == nil {
		return 0
	}
	return *p.Bytes
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// backupOf is the backup state of one app or folder. Skipped wins over everything, so a part marked "that's fine" stays
// skipped even if a job covers it later; a part in no job is uncovered; a part in jobs is failing when any of them
// failed, stale when the newest success is older than twice the job's interval (or there is none), else covered.
func backupOf(c Cover, jobs map[string]Job, now time.Time) Backup {
	b := Backup{Jobs: []string{}}
	var newest *time.Time
	stale := true
	for _, id := range c.JobIDs {
		j, ok := jobs[id]
		if !ok {
			continue
		}
		b.Jobs = append(b.Jobs, j.Name)
		if j.Failed {
			b.failing = append(b.failing, j.Name)
		}
		if j.LastSuccess != nil {
			if newest == nil || j.LastSuccess.After(*newest) {
				t := *j.LastSuccess
				newest = &t
			}
		}
	}
	b.Last = newest
	switch {
	case c.Ignored:
		b.State = StateSkipped
	case len(b.Jobs) == 0:
		b.State = StateUncovered
	case len(b.failing) > 0:
		b.State = StateFailing
	default:
		// The longest interval among the covering jobs counts: one weekly job is enough for a weekly promise.
		interval := dailyInterval
		for _, id := range c.JobIDs {
			if jobs[id].Weekly {
				interval = weeklyInterval
			}
		}
		stale = newest == nil || now.Sub(*newest) > 2*interval
		if stale {
			b.State = StateStale
		} else {
			b.State = StateCovered
		}
	}
	return b
}
