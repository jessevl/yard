// @file parse.go
// @description Pure parsers for restic's --json output: backup progress and summary, snapshots, ls, check, forget --prune, stats and restore.
// Used by: restic.go, run.go, restore.go, check.go.
//
// restic prints one JSON object per line for commands that stream (backup, restore, ls, check) and one document for
// the others (snapshots, stats, forget). Every parser tolerates lines it does not know (new message types, text from
// prune), because restic adds fields between releases; golden files in testdata pin the shapes Yard relies on.
package backups

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"time"
)

// Progress is one `status` line of backup or restore.
type Progress struct {
	Percent    float64 `json:"percent"`
	FilesDone  int64   `json:"filesDone"`
	TotalFiles int64   `json:"totalFiles"`
	BytesDone  int64   `json:"bytesDone"`
	TotalBytes int64   `json:"totalBytes"`
	Seconds    float64 `json:"seconds"`
}

// BackupSummary is the final `summary` line of `restic backup`.
type BackupSummary struct {
	SnapshotID      string `json:"snapshotId"`
	FilesNew        int64  `json:"filesNew"`
	FilesChanged    int64  `json:"filesChanged"`
	FilesUnmodified int64  `json:"filesUnmodified"`
	TotalFiles      int64  `json:"totalFiles"`
	TotalBytes      int64  `json:"totalBytes"`
	// DataAdded is what this snapshot added to the repository before compression: the "changed size" of B-5.
	DataAdded       int64   `json:"dataAdded"`
	DataAddedPacked int64   `json:"dataAddedPacked"`
	Seconds         float64 `json:"seconds"`
}

// ItemError is a file restic could not read or write; the snapshot still exists (exit code 3 for backup).
type ItemError struct {
	Item    string `json:"item"`
	Message string `json:"message"`
	During  string `json:"during"`
}

// BackupResult is everything `restic backup --json` said.
type BackupResult struct {
	Summary  *BackupSummary
	Progress Progress
	Errors   []ItemError
}

// each calls fn for every line of out that is a JSON object, with its message_type ("" when it has none). Lines that
// are not JSON (restic mixes in text on some versions) are skipped.
func each(out []byte, fn func(kind string, raw []byte)) {
	for _, line := range bytes.Split(out, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var head struct {
			Type string `json:"message_type"`
		}
		if json.Unmarshal(line, &head) != nil {
			continue
		}
		fn(head.Type, line)
	}
}

type statusLine struct {
	Seconds    float64 `json:"seconds_elapsed"`
	Percent    float64 `json:"percent_done"`
	TotalFiles int64   `json:"total_files"`
	FilesDone  int64   `json:"files_done"`
	TotalBytes int64   `json:"total_bytes"`
	BytesDone  int64   `json:"bytes_done"`
	// restore calls the done counters files_restored and bytes_restored
	FilesRestored int64 `json:"files_restored"`
	BytesRestored int64 `json:"bytes_restored"`
}

func (s statusLine) progress() Progress {
	p := Progress{Percent: s.Percent * 100, FilesDone: s.FilesDone, TotalFiles: s.TotalFiles, BytesDone: s.BytesDone, TotalBytes: s.TotalBytes, Seconds: s.Seconds}
	if s.FilesRestored > 0 {
		p.FilesDone = s.FilesRestored
	}
	if s.BytesRestored > 0 {
		p.BytesDone = s.BytesRestored
	}
	return p
}

// ParseProgress reads one output line of backup or restore and returns its progress when it is a `status` line.
func ParseProgress(line []byte) (Progress, bool) {
	var s statusLine
	var head struct {
		Type string `json:"message_type"`
	}
	if json.Unmarshal(line, &head) != nil || head.Type != "status" || json.Unmarshal(line, &s) != nil {
		return Progress{}, false
	}
	return s.progress(), true
}

// ParseBackup reads the output of `restic backup --json`. A missing summary is an error: the snapshot was not made.
func ParseBackup(out []byte) (BackupResult, error) {
	var res BackupResult
	each(out, func(kind string, raw []byte) {
		switch kind {
		case "status":
			if p, ok := ParseProgress(raw); ok {
				res.Progress = p
			}
		case "error":
			var e struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
				During string `json:"during"`
				Item   string `json:"item"`
			}
			if json.Unmarshal(raw, &e) == nil {
				res.Errors = append(res.Errors, ItemError{Item: e.Item, Message: e.Error.Message, During: e.During})
			}
		case "summary":
			var s struct {
				FilesNew        int64   `json:"files_new"`
				FilesChanged    int64   `json:"files_changed"`
				FilesUnmodified int64   `json:"files_unmodified"`
				DataAdded       int64   `json:"data_added"`
				DataAddedPacked int64   `json:"data_added_packed"`
				TotalFiles      int64   `json:"total_files_processed"`
				TotalBytes      int64   `json:"total_bytes_processed"`
				Duration        float64 `json:"total_duration"`
				SnapshotID      string  `json:"snapshot_id"`
			}
			if json.Unmarshal(raw, &s) == nil {
				res.Summary = &BackupSummary{SnapshotID: s.SnapshotID, FilesNew: s.FilesNew, FilesChanged: s.FilesChanged,
					FilesUnmodified: s.FilesUnmodified, TotalFiles: s.TotalFiles, TotalBytes: s.TotalBytes,
					DataAdded: s.DataAdded, DataAddedPacked: s.DataAddedPacked, Seconds: s.Duration}
			}
		}
	})
	if res.Summary == nil {
		return res, fmt.Errorf("restic backup printed no summary")
	}
	return res, nil
}

// Snapshot is one restore point in a repository.
type Snapshot struct {
	ID       string    `json:"id"`
	ShortID  string    `json:"shortId"`
	Time     time.Time `json:"time"`
	Hostname string    `json:"hostname"`
	Paths    []string  `json:"paths"`
	Tags     []string  `json:"tags"`
	// Bytes is the size of everything the snapshot holds, when restic reports it (0.17+).
	Bytes int64 `json:"bytes,omitempty"`
	// Added is what the snapshot added to the repository, when restic reports it.
	Added int64 `json:"added,omitempty"`
}

// ParseSnapshots reads `restic snapshots --json`, oldest first.
func ParseSnapshots(out []byte) ([]Snapshot, error) {
	var raw []struct {
		ID       string    `json:"id"`
		ShortID  string    `json:"short_id"`
		Time     time.Time `json:"time"`
		Hostname string    `json:"hostname"`
		Paths    []string  `json:"paths"`
		Tags     []string  `json:"tags"`
		Summary  *struct {
			TotalBytes int64 `json:"total_bytes_processed"`
			DataAdded  int64 `json:"data_added"`
		} `json:"summary"`
	}
	out = bytes.TrimSpace(out)
	if len(out) == 0 {
		return []Snapshot{}, nil
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("read snapshots: %w", err)
	}
	snaps := make([]Snapshot, 0, len(raw))
	for _, r := range raw {
		s := Snapshot{ID: r.ID, ShortID: r.ShortID, Time: r.Time, Hostname: r.Hostname, Paths: r.Paths, Tags: r.Tags}
		if s.ShortID == "" && len(s.ID) >= 8 {
			s.ShortID = s.ID[:8]
		}
		if r.Summary != nil {
			s.Bytes, s.Added = r.Summary.TotalBytes, r.Summary.DataAdded
		}
		snaps = append(snaps, s)
	}
	slices.SortStableFunc(snaps, func(a, b Snapshot) int { return a.Time.Compare(b.Time) })
	return snaps, nil
}

// Node is one entry of a snapshot's file tree.
type Node struct {
	Name  string    `json:"name"`
	Type  string    `json:"type"` // file, dir, symlink, ...
	Path  string    `json:"path"`
	Size  int64     `json:"size"`
	MTime time.Time `json:"mtime"`
}

// ParseLs reads `restic ls --json` and returns the direct children of dir, directories first then by name. Older
// restic lists the whole subtree; entries deeper than one level are dropped so both behave the same.
func ParseLs(out []byte, dir string) []Node {
	dir = path.Clean("/" + dir)
	nodes := []Node{}
	each(out, func(kind string, raw []byte) {
		var n struct {
			Struct string    `json:"struct_type"`
			Name   string    `json:"name"`
			Type   string    `json:"type"`
			Path   string    `json:"path"`
			Size   int64     `json:"size"`
			MTime  time.Time `json:"mtime"`
		}
		if json.Unmarshal(raw, &n) != nil || n.Path == "" || (n.Struct != "node" && kind != "node") {
			return
		}
		if path.Dir(n.Path) != dir || n.Path == dir {
			return
		}
		nodes = append(nodes, Node{Name: n.Name, Type: n.Type, Path: n.Path, Size: n.Size, MTime: n.MTime})
	})
	slices.SortStableFunc(nodes, func(a, b Node) int {
		if (a.Type == "dir") != (b.Type == "dir") {
			if a.Type == "dir" {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return nodes
}

// CheckResult is what `restic check --json` found.
type CheckResult struct {
	OK     bool   `json:"ok"`
	Errors int    `json:"errors"`
	Detail string `json:"detail,omitempty"`
}

// ParseCheck reads `restic check --json` output together with the command's exit code. restic's exit code is the
// verdict; the output only adds the count of problems and the first lines of detail.
func ParseCheck(out []byte, exitCode int) CheckResult {
	res := CheckResult{OK: exitCode == 0}
	var text []string
	counted, messages := 0, 0
	each(out, func(kind string, raw []byte) {
		var m struct {
			Errors int    `json:"num_errors"`
			Msg    string `json:"message"`
			Error  struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &m) != nil {
			return
		}
		counted += m.Errors
		if m.Error.Message != "" {
			text = append(text, m.Error.Message)
			messages++
		} else if kind == "error" && m.Msg != "" {
			text = append(text, m.Msg)
		}
	})
	// The summary counts the same problems the error lines name; take the larger, not the sum.
	res.Errors = max(counted, messages)
	if !res.OK && res.Errors == 0 {
		res.Errors = 1
	}
	if len(text) > 3 {
		text = text[:3]
	}
	res.Detail = strings.Join(text, "; ")
	return res
}

// ForgetResult is what `restic forget --prune --json` removed.
type ForgetResult struct {
	Kept    int `json:"kept"`
	Removed int `json:"removed"`
	// Freed is the space prune gave back, when restic reports it.
	Freed int64 `json:"freed,omitempty"`
}

// ParseForget reads `restic forget --json` (an array of groups, each with keep and remove lists), followed on
// `--prune` by prune's own lines.
func ParseForget(out []byte) (ForgetResult, error) {
	var res ForgetResult
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var v json.RawMessage
		if err := dec.Decode(&v); err == io.EOF {
			break
		} else if err != nil {
			// Text after the JSON (prune's progress on some versions) is not an error.
			break
		}
		if len(v) > 0 && v[0] == '[' {
			var groups []struct {
				Keep   []json.RawMessage `json:"keep"`
				Remove []json.RawMessage `json:"remove"`
			}
			if err := json.Unmarshal(v, &groups); err != nil {
				return res, fmt.Errorf("read forget result: %w", err)
			}
			for _, g := range groups {
				res.Kept += len(g.Keep)
				res.Removed += len(g.Remove)
			}
			continue
		}
		var m struct {
			Type    string `json:"message_type"`
			Freed   int64  `json:"bytes_freed"`
			Removed int64  `json:"bytes_removed"`
		}
		if json.Unmarshal(v, &m) == nil && m.Type == "summary" {
			res.Freed = max(m.Freed, m.Removed)
		}
	}
	return res, nil
}

// Stats is the size of a repository.
type Stats struct {
	// Bytes is the space the repository's data takes (raw-data mode), after deduplication and compression.
	Bytes     int64 `json:"bytes"`
	Snapshots int   `json:"snapshots"`
}

// ParseStats reads `restic stats --json --mode raw-data`.
func ParseStats(out []byte) (Stats, error) {
	var s struct {
		TotalSize int64 `json:"total_size"`
		Snapshots int   `json:"snapshots_count"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &s); err != nil {
		return Stats{}, fmt.Errorf("read stats: %w", err)
	}
	return Stats{Bytes: s.TotalSize, Snapshots: s.Snapshots}, nil
}

// RestoreSummary is the final line of `restic restore --json`.
type RestoreSummary struct {
	FilesRestored int64 `json:"filesRestored"`
	FilesSkipped  int64 `json:"filesSkipped"`
	BytesRestored int64 `json:"bytesRestored"`
}

// ParseRestore reads `restic restore --json`. Without a summary line (older versions) the last progress is used.
func ParseRestore(out []byte) RestoreSummary {
	var res RestoreSummary
	sawSummary := false
	each(out, func(kind string, raw []byte) {
		var s struct {
			statusLine
			Skipped int64 `json:"files_skipped"`
		}
		if json.Unmarshal(raw, &s) != nil {
			return
		}
		switch kind {
		case "summary":
			sawSummary = true
			res = RestoreSummary{FilesRestored: s.FilesRestored, FilesSkipped: s.Skipped, BytesRestored: s.BytesRestored}
		case "status":
			if !sawSummary {
				res.FilesRestored, res.BytesRestored = max(s.FilesRestored, s.FilesDone), max(s.BytesRestored, s.BytesDone)
			}
		}
	})
	return res
}
