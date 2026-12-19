// @file edit.go
// @description Pure edits of shared host files: the "# BEGIN yard" … "# END yard" block (/etc/fstab) and one exact line in an INI section (smb.conf's include). Every byte outside the edit stays as it was.
// Used by: FS.SetBlock and FS.EnsureLine; exported so callers can preview a change before writing it.
//
// Files are handled as lines that keep their own endings, so a CRLF file stays CRLF, a file without a final newline
// keeps that, and the lines Yard adds use the ending the file already uses.
package hostfs

import (
	"fmt"
	"strings"
)

// The markers around Yard's block in a shared file.
const (
	BeginMarker = "# BEGIN yard"
	EndMarker   = "# END yard"
)

// line is one line of a file and the ending it had ("\n", "\r\n", or "" for a last line without one).
type line struct {
	text string
	eol  string
}

func splitLines(content []byte) []line {
	var out []line
	s := string(content)
	for s != "" {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			out = append(out, line{text: s})
			break
		}
		l := line{text: s[:i], eol: "\n"}
		if strings.HasSuffix(l.text, "\r") {
			l.text, l.eol = l.text[:len(l.text)-1], "\r\n"
		}
		out = append(out, l)
		s = s[i+1:]
	}
	return out
}

func joinLines(lines []line) []byte {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.text)
		b.WriteString(l.eol)
	}
	return []byte(b.String())
}

// fileEOL is the line ending the file already uses; a new or one-line file gets "\n".
func fileEOL(lines []line) string {
	for _, l := range lines {
		if l.eol != "" {
			return l.eol
		}
	}
	return "\n"
}

// terminate gives the last line an ending, so something can be appended after it.
func terminate(lines []line, eol string) {
	if n := len(lines); n > 0 && lines[n-1].eol == "" {
		lines[n-1].eol = eol
	}
}

func validLine(s string) error {
	if strings.ContainsAny(s, "\r\n") {
		return fmt.Errorf("line %q holds a line break", s)
	}
	if t := strings.TrimSpace(s); t == BeginMarker || t == EndMarker {
		return fmt.Errorf("line %q is a block marker", s)
	}
	return nil
}

// ReplaceBlock returns content with Yard's block holding exactly body. Without a block, one is appended. Markers that
// don't form exactly one BEGIN followed by one END are an error, because guessing which lines are Yard's could delete
// a person's own entries.
func ReplaceBlock(content []byte, body []string) ([]byte, error) {
	for _, b := range body {
		if err := validLine(b); err != nil {
			return nil, err
		}
	}
	lines := splitLines(content)
	var begins, ends []int
	for i, l := range lines {
		switch strings.TrimSpace(l.text) {
		case BeginMarker:
			begins = append(begins, i)
		case EndMarker:
			ends = append(ends, i)
		}
	}
	eol := fileEOL(lines)
	block := func(lastEOL string) []line {
		out := []line{{text: BeginMarker, eol: eol}}
		for _, b := range body {
			out = append(out, line{text: b, eol: eol})
		}
		return append(out, line{text: EndMarker, eol: lastEOL})
	}

	switch {
	case len(begins) == 0 && len(ends) == 0:
		terminate(lines, eol)
		return joinLines(append(lines, block(eol)...)), nil
	case len(begins) == 1 && len(ends) == 1 && begins[0] < ends[0]:
		b, e := begins[0], ends[0]
		out := append([]line{}, lines[:b]...)
		// The END line keeps its own ending, so a block at the end of a file without a final newline stays so.
		out = append(out, block(lines[e].eol)...)
		out = append(out, lines[e+1:]...)
		return joinLines(out), nil
	default:
		return nil, fmt.Errorf("%d BEGIN and %d END markers: %w", len(begins), len(ends), ErrBrokenBlock)
	}
}

// sectionName returns the name of an INI section header ("[global]" → "global").
func sectionName(text string) (string, bool) {
	t := strings.TrimSpace(text)
	if len(t) < 2 || t[0] != '[' || t[len(t)-1] != ']' {
		return "", false
	}
	return strings.TrimSpace(t[1 : len(t)-1]), true
}

// isSetting is a line that sets something: not blank, not a comment (# or ; as in smb.conf).
func isSetting(text string) bool {
	t := strings.TrimSpace(text)
	return t != "" && t[0] != '#' && t[0] != ';'
}

// EnsureLine returns content holding want, compared without surrounding whitespace. With a section, the line must be
// inside that section (matched case-insensitively, as Samba does) and is added after the section's last setting, so
// it lands before the comments that introduce the next section. Without one, it may be anywhere and is appended. A
// missing section is an error: Yard does not add sections to a person's file.
func EnsureLine(content []byte, section, want string) ([]byte, error) {
	if strings.TrimSpace(want) == "" {
		return nil, fmt.Errorf("empty line")
	}
	if err := validLine(want); err != nil {
		return nil, err
	}
	lines := splitLines(content)
	eol := fileEOL(lines)
	key := strings.TrimSpace(want)

	if section == "" {
		for _, l := range lines {
			if strings.TrimSpace(l.text) == key {
				return content, nil
			}
		}
		terminate(lines, eol)
		return joinLines(append(lines, line{text: want, eol: eol})), nil
	}

	// insertAt is the line the new one follows. Only the first occurrence of a section that appears twice moves it;
	// the line counts as present in any occurrence, since Samba merges them.
	insertAt := -1
	in, first := false, false
	for i, l := range lines {
		if name, ok := sectionName(l.text); ok {
			in = strings.EqualFold(name, section)
			first = in && insertAt < 0
			if first {
				insertAt = i
			}
			continue
		}
		if !in {
			continue
		}
		if strings.TrimSpace(l.text) == key {
			return content, nil
		}
		if first && isSetting(l.text) {
			insertAt = i
		}
	}
	if insertAt < 0 {
		return nil, fmt.Errorf("[%s]: %w", section, ErrNoSection)
	}
	// The new line takes the place of the previous line's ending, so a file without a final newline keeps that.
	prev := lines[insertAt]
	added := line{text: want, eol: prev.eol}
	if prev.eol == "" {
		lines[insertAt].eol = eol
	}
	out := append([]line{}, lines[:insertAt+1]...)
	out = append(out, added)
	out = append(out, lines[insertAt+1:]...)
	return joinLines(out), nil
}
