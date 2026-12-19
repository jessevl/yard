// @file parse.go
// @description Pure parsers of rsync's output: the --stats totals of a plan, the --info=progress2 lines of a copy, and the --itemize-changes lines of a verify.
// Used by: plan.go, follow.go.
//
// Golden files in testdata come from real rsync 3.4.1 runs on small trees; the *_synthetic ones copy rsync's format at
// multi-terabyte scale, where the digits and the hour counts get long. Numbers carry thousands separators, rates use 1024-based units.
package moves

import (
	"bufio"
	"regexp"
	"strconv"
	"strings"
)

// Stats are the totals of a dry run (`rsync --dry-run --stats`).
type Stats struct {
	Files          int64 `json:"files"`
	Regular        int64 `json:"regular"`
	Dirs           int64 `json:"dirs"`
	CreatedRegular int64 `json:"createdRegular"`
	// Transferred counts regular files that would be sent: new ones and ones that exist and differ.
	Transferred int64 `json:"transferred"`
	TotalBytes  int64 `json:"totalBytes"`
	// TransferBytes is what would be sent.
	TransferBytes int64 `json:"transferBytes"`
	// Conflicts is how many files that would be sent already exist at the destination (a lower bound: rsync's --stats does not separate hardlinks).
	Conflicts int64 `json:"conflicts"`
}

var (
	reNumber      = `([0-9]+(?:,[0-9]{3})*)`
	reFiles       = regexp.MustCompile(`^Number of files: ` + reNumber + `(?: \(reg: ` + reNumber + `)?(?:, dir: ` + reNumber + `)?`)
	reCreated     = regexp.MustCompile(`^Number of created files: ` + reNumber + `(?: \(reg: ` + reNumber + `)?`)
	reTransferred = regexp.MustCompile(`^Number of regular files transferred: ` + reNumber)
	reTotal       = regexp.MustCompile(`^Total file size: ` + reNumber + ` bytes`)
	reTotalXfer   = regexp.MustCompile(`^Total transferred file size: ` + reNumber + ` bytes`)
)

func num(s string) int64 {
	n, _ := strconv.ParseInt(strings.ReplaceAll(s, ",", ""), 10, 64)
	return n
}

// ParseStats reads rsync's --stats block. ok is false when it holds no totals (the run failed before listing files).
func ParseStats(out string) (s Stats, ok bool) {
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if m := reFiles.FindStringSubmatch(line); m != nil {
			s.Files, s.Regular, s.Dirs, ok = num(m[1]), num(m[2]), num(m[3]), true
			if m[2] == "" { // an rsync without the breakdown: every entry counts as a file
				s.Regular = s.Files
			}
		} else if m := reCreated.FindStringSubmatch(line); m != nil {
			s.CreatedRegular = num(m[2])
			if m[2] == "" {
				s.CreatedRegular = num(m[1])
			}
		} else if m := reTransferred.FindStringSubmatch(line); m != nil {
			s.Transferred = num(m[1])
		} else if m := reTotal.FindStringSubmatch(line); m != nil {
			s.TotalBytes = num(m[1])
		} else if m := reTotalXfer.FindStringSubmatch(line); m != nil {
			s.TransferBytes = num(m[1])
		}
	}
	if s.Transferred > s.CreatedRegular {
		s.Conflicts = s.Transferred - s.CreatedRegular
	}
	return s, ok
}

// RsyncProgress is one --info=progress2 reading: the whole run so far, not one file.
type RsyncProgress struct {
	Bytes int64 `json:"bytes"`
	// Percent is rsync's own 0 to 100; with --no-inc-recursive it counts the whole file list.
	Percent int `json:"percent"`
	// Rate is bytes per second.
	Rate int64 `json:"rate"`
	// ETASeconds is rsync's estimate; -1 when it prints none.
	ETASeconds int64 `json:"etaSeconds"`
	// Files is the number of files transferred so far (xfr#); Left and Total come from to-chk.
	Files int64 `json:"files"`
	Left  int64 `json:"left"`
	Total int64 `json:"total"`
}

var reProgress = regexp.MustCompile(`^\s*` + reNumber + `\s+(\d+)%\s+([0-9.]+)([kMGT]?)B/s\s+(\d+):(\d\d):(\d\d)(?:\s+\(xfr#(\d+), (?:to|ir)-chk=(\d+)/(\d+)\))?`)

var rateUnit = map[string]float64{"": 1, "k": 1 << 10, "M": 1 << 20, "G": 1 << 30, "T": 1 << 40}

// ParseProgress finds the last progress line in chunk (rsync redraws one line with carriage returns, so a chunk holds many).
func ParseProgress(chunk string) (RsyncProgress, bool) {
	var last RsyncProgress
	found := false
	for _, line := range splitLines(chunk) {
		m := reProgress.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		rate, _ := strconv.ParseFloat(m[3], 64)
		pct, _ := strconv.Atoi(m[2])
		h, _ := strconv.ParseInt(m[5], 10, 64)
		mi, _ := strconv.ParseInt(m[6], 10, 64)
		se, _ := strconv.ParseInt(m[7], 10, 64)
		p := RsyncProgress{Bytes: num(m[1]), Percent: pct, Rate: int64(rate * rateUnit[m[4]]), ETASeconds: (h*60+mi)*60 + se}
		if m[8] != "" {
			p.Files, p.Left, p.Total = num(m[8]), num(m[9]), num(m[10])
		}
		last, found = p, true
	}
	return last, found
}

// splitLines splits on \n and \r, dropping empty pieces.
func splitLines(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' })
}

// Diff is one line of a verify: a path that is not the same at the destination.
type Diff struct {
	Path string `json:"path"`
	// Flags are rsync's eleven itemize characters, ">fcst......".
	Flags string `json:"flags"`
	// Kind says what is wrong: "missing" (not at the destination), "content" (different bytes or size), "metadata" (same bytes, different time, owner or permissions) or "link" (a hardlink not made).
	Kind string `json:"kind"`
}

var reItemize = regexp.MustCompile(`^([<>ch.*][fdLDS][^ ]{9}) (.+)$`)

// ParseItemize reads `--itemize-changes` lines. Lines that are not itemized (rsync's messages) are skipped; the follower (follow.go) keeps rsync's error lines.
func ParseItemize(out string) []Diff {
	var diffs []Diff
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		m := reItemize.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		flags, path := m[1], m[2]
		// A hardlink reads "a.txt => b.txt": the path that is wrong is the new name.
		if _, after, ok := strings.Cut(path, " => "); ok && flags[0] == 'h' {
			path = after
		}
		d := Diff{Path: path, Flags: flags, Kind: "metadata"}
		switch {
		case strings.Contains(flags[2:], "+"):
			d.Kind = "missing"
		case flags[0] == 'h':
			d.Kind = "link"
		case flags[2] == 'c' || flags[3] == 's':
			d.Kind = "content"
		}
		diffs = append(diffs, d)
	}
	return diffs
}
