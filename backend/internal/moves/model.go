// @file model.go
// @description The types of a mass move: the request, the plan, the progress and report, the record in the `moves` collection and the view the API returns.
// Used by: every file in this package; docs/api/moves.md is the contract.
package moves

import (
	"path"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// Collection is the PocketBase collection moves are stored in; Topic is the realtime topic changes are sent on.
const (
	Collection = "moves"
	Topic      = "moves"
)

// Kinds of move.
const (
	KindCopyIn   = "copy-in"
	KindFolder   = "folder"
	KindAppFiles = "app-files"
	// KindAppState moves what an app keeps in its own folders (databases, settings) that the app's files do not cover. It runs the
	// same phases as app-files; only what it picks up and where it may go differ (plan.go).
	KindAppState = "app-state"
)

// States of a move.
const (
	StatePlanned   = "planned"
	StateQueued    = "queued"
	StateRunning   = "running"
	StatePaused    = "paused"
	StateVerifying = "verifying"
	StateSwitching = "switching"
	StateDone      = "done"
	StateFailed    = "failed"
	StateCancelled = "cancelled"
)

// Phases, in the order a kind goes through them. The phase is saved on the record, so a resumed or re-attached move
// carries on where it was.
const (
	PhasePrepare   = "prepare"
	PhaseCopy      = "copy"
	PhaseCopyAgain = "copy-again"
	PhaseStopApp   = "stop-app"
	PhaseLastPass  = "last-pass"
	PhaseVerify    = "verify"
	PhaseSwitch    = "switch"
	PhaseFinish    = "finish"
)

// PlanTTL is how long a plan can be started.
const PlanTTL = 30 * time.Minute

// Choices are what the person chose for a move.
type Choices struct {
	// VerifyChecksum compares contents (a second full read of both sides); off compares size and time.
	VerifyChecksum bool `json:"verifyChecksum"`
	// LowPriority runs rsync at Nice 10 and idle disk priority.
	LowPriority bool `json:"lowPriority"`
	// NewFolder names a folder to register at a copy-in's destination when it is a plain place on a disk.
	NewFolder string `json:"newFolder,omitempty"`
}

// Request is the body of POST /api/yard/moves/plan.
type Request struct {
	Kind string `json:"kind"`
	// Sources are host paths: the folders to copy in, or the app's bind sources to move. Not used by a folder move.
	Sources []string `json:"sources"`
	// DestFolder (a folder id) and Subpath, or DestDisk (a serial) and DestPath (relative to the disk), say where to.
	DestFolder string `json:"destFolder"`
	Subpath    string `json:"subpath"`
	DestDisk   string `json:"destDisk"`
	DestPath   string `json:"destPath"`
	// Folder is the folder id of a folder move; App is the slug of an app-files move.
	Folder  string   `json:"folder"`
	App     string   `json:"app"`
	Options *Choices `json:"options"`
}

// Item is one source and where it lands.
type Item struct {
	Source    string `json:"source"`
	Dest      string `json:"dest"`
	Files     int64  `json:"files"`
	Bytes     int64  `json:"bytes"`
	Conflicts int64  `json:"conflicts"`
	// TotalBytes is the whole size of the source, which an old copy gives back when it is removed.
	TotalBytes int64 `json:"totalBytes"`
	// Missing marks a source the app has not made yet: nothing is copied from it (missing.go).
	Missing bool `json:"missing,omitempty"`
}

// DiskSpace is one disk's free space before and after.
type DiskSpace struct {
	Serial string `json:"serial"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Size   uint64 `json:"size"`
	// FreeBefore and FreeAfter are bytes free now and once the copy is done (the source disk loses nothing yet).
	FreeBefore uint64 `json:"freeBefore"`
	FreeAfter  uint64 `json:"freeAfter"`
	// FreeAfterRemoval is what the source disk would have once the old copy is removed; equal to FreeAfter otherwise.
	FreeAfterRemoval uint64 `json:"freeAfterRemoval"`
	Role             string `json:"role"` // "source" or "destination"
	Fits             bool   `json:"fits"`
}

// Plan is the dry run's answer.
type Plan struct {
	Items     []Item `json:"items"`
	Files     int64  `json:"files"`
	Bytes     int64  `json:"bytes"`
	Conflicts int64  `json:"conflicts"`
	// TotalBytes is the size of every source together.
	TotalBytes int64       `json:"totalBytes"`
	Disks      []DiskSpace `json:"disks"`
	// EstimateSeconds is "about": the bytes at a fixed rate for the slower disk's kind.
	EstimateSeconds int64 `json:"estimateSeconds"`
	// AppStops names the apps a move stops, and ConfirmName is the word that must be typed to remove the old copy.
	AppStops    []string `json:"appStops"`
	ConfirmName string   `json:"confirmName"`
	Problems    []string `json:"problems"`
	// Repoints are the apps a folder move points at the new place (shared.go): the move stops them for the last pass, rewrites
	// their mounts at the switch and recreates them. They live in the plan, so a move that Yard resumes after a restart has them.
	Repoints []Repoint `json:"repoints"`
	// UseFolder is set when the files of an app move are inside a folder Yard lists: moving that folder moves every app that uses it.
	UseFolder *UseFolder `json:"useFolder,omitempty"`
	// Reuses names the old copies of earlier moves this move lands on and brings up to date (reuse.go).
	Reuses []Reuse `json:"reuses"`
	// Notes are plain sentences about what the move does that the person should read, such as an app that has no files yet.
	Notes []string `json:"notes"`
	// RsyncMissing is true when the host has no rsync: the problem says so and the page offers to install it.
	RsyncMissing bool      `json:"rsyncMissing"`
	OK           bool      `json:"ok"`
	Expires      time.Time `json:"expires"`
}

// Repoint is one app a folder move points at the new place.
type Repoint struct {
	App    string         `json:"app"` // the slug
	Name   string         `json:"name"`
	Mounts []RepointMount `json:"mounts"`
}

// RepointMount is one mount of an app's compose file that changes: its host folder From becomes To.
type RepointMount struct {
	Service string `json:"service"`
	Target  string `json:"target"`
	From    string `json:"from"`
	To      string `json:"to"`
}

// UseFolder names the folder whose move is the safe way to move files that other things use too.
type UseFolder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Progress is stored on the record at most every five seconds.
type Progress struct {
	Bytes      int64     `json:"bytes"`
	Rate       int64     `json:"rate"`
	Percent    int       `json:"percent"`
	Files      int64     `json:"files"`
	ETASeconds int64     `json:"etaSeconds"`
	UpdatedAt  time.Time `json:"updatedAt"`
	// Item is the index of the source being copied; Inflight marks a unit started and not yet processed; LogOffset is where
	// that pass's output starts in the log. They let Yard find a pass again after it restarts.
	Item      int   `json:"item"`
	Inflight  bool  `json:"inflight"`
	LogOffset int64 `json:"logOffset"`
	// Done is the bytes of the sources before Item, so the percentage covers the whole move.
	Done int64 `json:"done"`
}

// Report is what a move leaves behind.
type Report struct {
	CopiedBytes   int64  `json:"copiedBytes"`
	CopiedFiles   int64  `json:"copiedFiles"`
	Verified      bool   `json:"verified"`
	VerifyMode    string `json:"verifyMode,omitempty"` // checksum or size-and-time
	Differences   []Diff `json:"differences"`
	DifferenceCnt int    `json:"differenceCount"`
	// Repairing marks the copy pass that follows a failed check: it names only the listed files (Differences), by content.
	Repairing     bool      `json:"repairing,omitempty"`
	Warnings      []string  `json:"warnings"`
	Seconds       int64     `json:"seconds"`
	AverageRate   int64     `json:"averageRate"`
	AppStopped    bool      `json:"appStopped,omitempty"`
	SwitchedAt    time.Time `json:"switchedAt,omitempty"`
	RolledBack    bool      `json:"rolledBack,omitempty"`
	SourceRemoved bool      `json:"sourceRemoved"`
	Removing      bool      `json:"removing,omitempty"`
	RemoveError   string    `json:"removeError,omitempty"`
	FreedBytes    int64     `json:"freedBytes,omitempty"`
	// SourceReused marks an old copy that a later move took back into use (reuse.go): it is live data, not an old copy.
	// NoOldCopy marks a move whose source never appeared: nothing was left behind, so there is nothing to remove.
	NoOldCopy    bool      `json:"noOldCopy,omitempty"`
	SourceReused bool      `json:"sourceReused,omitempty"`
	ReusedBy     string    `json:"reusedBy,omitempty"`
	ReusedAt     time.Time `json:"reusedAt,omitempty"`
}

// Move is a move as the API returns it.
type Move struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	Sources     []string   `json:"sources"`
	Destination string     `json:"destination"`
	SourceDisk  string     `json:"sourceDisk"`
	DestDisk    string     `json:"destDisk"`
	App         string     `json:"app"`
	Folder      string     `json:"folder"`
	Options     Choices    `json:"options"`
	Plan        *Plan      `json:"plan"`
	State       string     `json:"state"`
	Phase       string     `json:"phase"`
	Progress    *Progress  `json:"progress"`
	Report      *Report    `json:"report"`
	Error       string     `json:"error"`
	Unit        string     `json:"unit"`
	Actor       string     `json:"actor"`
	Created     time.Time  `json:"created"`
	Started     *time.Time `json:"started"`
	Finished    *time.Time `json:"finished"`
	// Pairs are the source and destination of each pass; derived from the kind, not stored.
	Pairs []Pair `json:"pairs"`
}

// Pair is one rsync source and destination.
type Pair struct {
	Src string `json:"src"`
	Dst string `json:"dst"`
}

// moveOf reads a record.
func moveOf(rec *core.Record) Move {
	m := Move{ID: rec.Id, Kind: rec.GetString("kind"), Destination: rec.GetString("destination"), SourceDisk: rec.GetString("sourceDisk"),
		DestDisk: rec.GetString("destDisk"), App: rec.GetString("app"), Folder: rec.GetString("folder"), State: rec.GetString("state"),
		Phase: rec.GetString("phase"), Error: rec.GetString("error"), Unit: rec.GetString("unit"), Actor: rec.GetString("actor"),
		Created: rec.GetDateTime("created").Time(), Sources: []string{}}
	_ = rec.UnmarshalJSONField("sources", &m.Sources)
	_ = rec.UnmarshalJSONField("options", &m.Options)
	var p Plan
	if rec.UnmarshalJSONField("plan", &p) == nil && !p.Expires.IsZero() {
		m.Plan = &p
	}
	var pr Progress
	if rec.UnmarshalJSONField("progress", &pr) == nil && !pr.UpdatedAt.IsZero() {
		m.Progress = &pr
	}
	var rp Report
	if rec.UnmarshalJSONField("report", &rp) == nil && (rp.Verified || rp.CopiedBytes > 0 || rp.Seconds > 0 || len(rp.Warnings) > 0 || rp.AppStopped || rp.SourceRemoved || rp.Removing || rp.SourceReused || rp.NoOldCopy || rp.DifferenceCnt > 0 || rp.RolledBack) {
		m.Report = &rp
	}
	if t := rec.GetDateTime("started").Time(); !t.IsZero() {
		m.Started = &t
	}
	if t := rec.GetDateTime("finished").Time(); !t.IsZero() {
		m.Finished = &t
	}
	m.Pairs = m.pairs()
	return m
}

// pairs says where each source lands: a folder move copies its one source's contents into the destination; the others put
// each source in a directory of its own name under the destination, so two sources never mix.
func (m Move) pairs() []Pair {
	if m.Kind == KindFolder && len(m.Sources) == 1 {
		return []Pair{{m.Sources[0], m.Destination}}
	}
	out := make([]Pair, 0, len(m.Sources))
	for i, s := range m.Sources {
		p := Pair{s, path.Join(m.Destination, path.Base(s))}
		// The plan fixed where each source lands; the files of an app that go back into its state land in a folder
		// that is not named after the source (unsplit.go).
		if m.Plan != nil && len(m.Plan.Items) == len(m.Sources) && m.Plan.Items[i].Source == s && m.Plan.Items[i].Dest != "" {
			p.Dst = m.Plan.Items[i].Dest
		}
		out = append(out, p)
	}
	return out
}

// isApp says the kind stops, rewrites and recreates an app: files and state share the whole flow.
func isApp(kind string) bool { return kind == KindAppFiles || kind == KindAppState }

// stopsApps says the move stops apps for its last pass and recreates them at the switch: an app move, or a folder move that
// repoints the apps using the folder.
func (m Move) stopsApps() bool {
	return isApp(m.Kind) || (m.Kind == KindFolder && m.Plan != nil && len(m.Plan.Repoints) > 0)
}

// appSlugs are the apps the move stops and recreates.
func (m Move) appSlugs() []string {
	switch {
	case isApp(m.Kind):
		return []string{m.App}
	case m.stopsApps():
		out := make([]string, 0, len(m.Plan.Repoints))
		for _, r := range m.Plan.Repoints {
			out = append(out, r.App)
		}
		return out
	}
	return nil
}

// phasesFor lists the phases of a move in order. A folder move that repoints apps stops them like an app move does.
func phasesFor(m Move) []string {
	switch {
	case m.stopsApps():
		return []string{PhasePrepare, PhaseCopy, PhaseCopyAgain, PhaseStopApp, PhaseLastPass, PhaseVerify, PhaseSwitch, PhaseFinish}
	case m.Kind == KindFolder:
		return []string{PhasePrepare, PhaseCopy, PhaseCopyAgain, PhaseVerify, PhaseSwitch, PhaseFinish}
	}
	return []string{PhasePrepare, PhaseCopy, PhaseVerify, PhaseFinish}
}

func nextPhase(m Move, phase string) string {
	ps := phasesFor(m)
	for i, p := range ps {
		if p == phase && i+1 < len(ps) {
			return ps[i+1]
		}
	}
	return PhaseFinish
}

// stateOfPhase is the state a move shows while it is in a phase.
func stateOfPhase(phase string) string {
	switch phase {
	case PhaseVerify:
		return StateVerifying
	case PhaseStopApp, PhaseLastPass, PhaseSwitch:
		return StateSwitching
	}
	return StateRunning
}

// confirmName is the word typed to remove the old copy: the last segment of the first source.
func confirmName(sources []string) string {
	if len(sources) == 0 {
		return ""
	}
	return path.Base(strings.TrimRight(sources[0], "/"))
}
