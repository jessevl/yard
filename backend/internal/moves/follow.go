// @file follow.go
// @description Following one rsync pass: reading the unit's log from an offset, splitting it into lines, and keeping what the move needs from it (the last progress, the closing line, error lines, the itemized differences).
// Used by: run.go.
//
// Yard's data directory is the same path in its container and on the host, so the file a unit appends to is a file
// Yard can read. rsync redraws its progress with carriage returns, so lines end at \r or \n.
package moves

import (
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxDiffs = 1000
	maxErrs  = 20
)

type follower struct {
	path    string
	off     int64
	partial string

	progress     RsyncProgress
	haveProgress bool
	finished     bool
	code         int
	errs         []string
	diffs        []Diff
	diffCount    int
}

var reCode = regexp.MustCompile(`\(code (\d+)\) at `)

// poll reads what was appended since the last poll and feeds it.
func (f *follower) poll() error {
	file, err := os.Open(f.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // the unit has not written yet
		}
		return err
	}
	defer file.Close()
	if _, err := file.Seek(f.off, io.SeekStart); err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	for {
		n, err := file.Read(buf)
		if n > 0 {
			f.off += int64(n)
			f.feed(string(buf[:n]))
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// feed processes the complete lines of chunk and keeps the unfinished tail for the next one.
func (f *follower) feed(chunk string) {
	text := f.partial + chunk
	cut := strings.LastIndexAny(text, "\r\n")
	if cut < 0 {
		f.partial = text
		f.tail()
		return
	}
	f.partial = text[cut+1:]
	for _, line := range splitLines(text[:cut+1]) {
		f.line(line)
	}
	f.tail()
}

// tail reads the line rsync is still drawing when it is already whole (it ends in the to-chk parenthesis): rsync redraws
// once a second, and waiting for the next carriage return would show progress a second late.
func (f *follower) tail() {
	if t := strings.TrimSpace(f.partial); strings.HasSuffix(t, ")") {
		if p, ok := ParseProgress(t); ok {
			f.progress, f.haveProgress = p, true
		}
	}
}

func (f *follower) line(line string) {
	if p, ok := ParseProgress(line); ok {
		f.progress, f.haveProgress = p, true
		return
	}
	if strings.HasPrefix(line, "total size is ") {
		f.finished = true
		return
	}
	if strings.HasPrefix(line, "rsync: ") || strings.HasPrefix(line, "rsync error: ") || strings.HasPrefix(line, "rsync warning: ") {
		if len(f.errs) < maxErrs {
			f.errs = append(f.errs, line)
		}
		if m := reCode.FindStringSubmatch(line); m != nil {
			f.code, _ = strconv.Atoi(m[1])
		}
		return
	}
	for _, d := range ParseItemize(line) {
		f.diffCount++
		if len(f.diffs) < maxDiffs {
			f.diffs = append(f.diffs, d)
		}
	}
}
