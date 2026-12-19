// @file splice.go
// @description Writes a changed compose tree back into the person's own text without disturbing the rest of the file: only the blocks of services that changed are re-encoded, indented like the file, and spliced over their old lines; every other byte (other services, top-level keys, blank lines, comments between blocks, line endings) stays as it was. Pure functions over text. When a block cannot be spliced safely (flow style, anchors or aliases, document markers) or the spliced text does not parse to the same tree as the changed one, the caller falls back to encoding the whole document.
// Used by: ApplySettings in settings.go.
package compose

import (
	"bytes"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

var docMarker = regexp.MustCompile(`^(---|\.\.\.)(\s|$)`)

// encodeNode writes a node as YAML with the given indent unit (the encoder accepts 2 to 9).
func encodeNode(n *yaml.Node, unit int) (string, error) {
	if unit < 2 || unit > 9 {
		unit = 2
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(unit)
	if err := enc.Encode(n); err != nil {
		return "", err
	}
	if err := enc.Close(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// serviceSpan remembers where one service's block is in the original text, taken before any change touches the tree.
type serviceSpan struct {
	name        string
	node        *yaml.Node // the service's mapping node
	start, end  int        // line indexes [start, end) of the block, after the `name:` line
	blockIndent int
	unit        int
	before      string // the block encoded before the changes, to tell whether it changed at all
	ok          bool
}

// spansOf measures the blocks of the named services in the original text. A service whose block cannot be spliced has ok == false.
func spansOf(lines []string, doc, services *yaml.Node, names []string) map[string]*serviceSpan {
	out := map[string]*serviceSpan{}
	root := doc.Content[0]
	// The block of the last service ends where the next top-level key begins.
	limit := len(lines)
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i+1] == services && i+2 < len(root.Content) {
			limit = root.Content[i+2].Line - 1
		}
	}
	for _, name := range names {
		sp := &serviceSpan{name: name}
		out[name] = sp
		for i := 0; i+1 < len(services.Content); i += 2 {
			key, val := services.Content[i], services.Content[i+1]
			if key.Value != name {
				continue
			}
			if val.Kind != yaml.MappingNode || val.Style&yaml.FlowStyle != 0 || val.Anchor != "" || len(val.Content) == 0 || val.Line <= key.Line || key.Style&yaml.FlowStyle != 0 {
				break
			}
			end := limit
			if i+2 < len(services.Content) {
				end = services.Content[i+2].Line - 1
			}
			sp.node = val
			sp.start = key.Line // index of the line after the key's line (lines are 0-based, Line is 1-based)
			sp.end = end
			sp.blockIndent = val.Content[0].Column - 1
			sp.unit = sp.blockIndent - (key.Column - 1)
			if sp.unit < 2 || sp.unit > 9 {
				sp.unit = 2
			}
			if sp.blockIndent <= key.Column-1 || sp.end > len(lines) || sp.start > sp.end {
				break
			}
			// Trailing blank lines and comments left of the block belong to what follows it.
			for sp.end > sp.start {
				t := strings.TrimSpace(lines[sp.end-1])
				if t == "" || (strings.HasPrefix(t, "#") && indentOf(lines[sp.end-1]) < sp.blockIndent) {
					sp.end--
					continue
				}
				break
			}
			if enc, err := encodeNode(val, sp.unit); err == nil {
				sp.before = enc
				sp.ok = true
			}
			break
		}
	}
	return out
}

func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " \t"))
}

// splice replaces the blocks of the changed services in text. It returns false when it cannot do so safely.
func splice(text string, spans map[string]*serviceSpan, doc *yaml.Node) (string, bool) {
	lines := splitLines(text)
	var changed []*serviceSpan
	for _, sp := range spans {
		if !sp.ok {
			return "", false
		}
		after, err := encodeNode(sp.node, sp.unit)
		if err != nil {
			return "", false
		}
		if after != sp.before {
			sp.before = after
			changed = append(changed, sp)
		}
	}
	// Last block first, so the earlier line numbers stay true.
	sort.Slice(changed, func(i, j int) bool { return changed[i].start > changed[j].start })
	for _, sp := range changed {
		eol := "\n"
		if sp.start > 0 && strings.HasSuffix(lines[sp.start-1], "\r\n") {
			eol = "\r\n"
		}
		block := sp.before
		prefix := strings.Repeat(" ", sp.blockIndent)
		var b strings.Builder
		for _, l := range strings.SplitAfter(block, "\n") {
			if l == "" {
				continue
			}
			if strings.TrimSpace(l) != "" {
				b.WriteString(prefix)
			}
			b.WriteString(strings.TrimSuffix(l, "\n"))
			b.WriteString(eol)
		}
		repl := b.String()
		if sp.end > 0 && sp.end <= len(lines) && !strings.HasSuffix(lines[sp.end-1], "\n") {
			// The file ends without a line break after this block: keep it that way.
			repl = strings.TrimSuffix(strings.TrimSuffix(repl, "\n"), "\r")
		}
		head := append([]string{}, lines[:sp.start]...)
		head = append(head, repl)
		lines = append(head, lines[sp.end:]...)
	}
	out := strings.Join(lines, "")
	// The result must parse to the tree the changes produced.
	var again yaml.Node
	if err := yaml.Unmarshal([]byte(out), &again); err != nil {
		return "", false
	}
	want, err1 := encodeNode(doc, 2)
	got, err2 := encodeNode(&again, 2)
	if err1 != nil || err2 != nil || want != got {
		return "", false
	}
	return out, true
}

// spliceable reports whether the text is simple enough to splice: a block-style `services` mapping and no document markers after the first line of content.
func spliceable(text string, services *yaml.Node) bool {
	if services.Style&yaml.FlowStyle != 0 || services.Anchor != "" {
		return false
	}
	for _, l := range strings.Split(text, "\n") {
		if docMarker.MatchString(l) {
			return false
		}
	}
	return true
}

// splitLines cuts text into lines that keep their own line endings.
func splitLines(text string) []string {
	lines := strings.SplitAfter(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
