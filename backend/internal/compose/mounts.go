// @file mounts.go
// @description Adds bind mounts on another disk to a compose file: for each (service, target, source) a long-syntax volume with bind.create_host_path false, so Docker refuses to start the container when the disk is not mounted instead of creating an empty folder under the mount point. The text is edited in place, so comments, order and quoting stay.
// Used by: internal/suite (placement at install).
//
// Pure like the rest of the analysis. It only writes plain scalars from a safe alphabet; a file it cannot edit without guessing
// (flow-style volumes, an aliased entry) is refused with an error, never rewritten. Running it again with the same
// triples gives the same text: an entry with the same target gets its source replaced, not a second entry.
package compose

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Mount is one bind mount to add: Source is an absolute host path, Target the path inside the container.
type Mount struct {
	Service string
	Target  string
	Source  string
	// ReadOnly writes read_only: true, for a folder an app may look at but never change (Drift's linked folders).
	ReadOnly bool
}

var safeMountPath = regexp.MustCompile(`^/[A-Za-z0-9._/@+-]+$`)

// AddMounts returns text with the mounts added.
func AddMounts(text string, mounts []Mount) (string, error) {
	if len(mounts) == 0 {
		return text, nil
	}
	d, err := parseDoc(text)
	if err != nil || d.root == nil {
		return "", fmt.Errorf("the compose file cannot be read")
	}
	lines := lineStarts(text)
	svcs := childMap(d.root, "services")
	byService := map[string][]Mount{}
	var order []string
	for _, m := range mounts {
		if !safeMountPath.MatchString(m.Source) || !safeMountPath.MatchString(m.Target) || strings.Contains(m.Source, "//") {
			return "", fmt.Errorf("the path %q or %q cannot be written into a compose file", m.Source, m.Target)
		}
		if svcs[m.Service] == nil || svcs[m.Service].Kind != yaml.MappingNode {
			return "", fmt.Errorf("the compose file has no service %q", m.Service)
		}
		if _, ok := byService[m.Service]; !ok {
			order = append(order, m.Service)
		}
		byService[m.Service] = append(byService[m.Service], m)
	}
	var edits []edit
	for _, name := range order {
		es, err := mountEdits(svcs[name], name, byService[name], text, lines)
		if err != nil {
			return "", err
		}
		edits = append(edits, es...)
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].off > edits[j].off })
	out := text
	for _, e := range edits {
		out = out[:e.off] + e.with + out[e.off+e.length:]
	}
	return out, nil
}

func mountEdits(svc *yaml.Node, name string, mounts []Mount, text string, lines []int) ([]edit, error) {
	var edits []edit
	var fresh []Mount
	seq := step(svc, "volumes")
	if seq != nil && seq.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("the volumes of %s are written in a way Yard cannot edit safely", name)
	}
	for _, m := range mounts {
		var found *yaml.Node
		if seq != nil {
			for _, item := range seq.Content {
				if t, ok := itemTarget(item); ok && path.Clean(t) == path.Clean(m.Target) {
					found = item
					break
				}
			}
		}
		if found == nil {
			fresh = append(fresh, m)
			continue
		}
		e, err := replaceEntry(found, m, name, text, lines)
		if err != nil {
			return nil, err
		}
		edits = append(edits, e)
	}
	if len(fresh) == 0 {
		return edits, nil
	}
	if seq == nil {
		keyCol := svc.Content[0].Column - 1
		ind := strings.Repeat(" ", keyCol)
		body := ind + "volumes:\n" + entries(ind+"  ", fresh)
		return append(edits, insertAfter(lastLine(svc), body, text, lines)), nil
	}
	if len(seq.Content) == 0 {
		return nil, fmt.Errorf("the volumes of %s are written in a way Yard cannot edit safely", name)
	}
	first := seq.Content[0]
	if first.Line < 1 || first.Line >= len(lines) {
		return nil, fmt.Errorf("the volumes of %s are written in a way Yard cannot edit safely", name)
	}
	ls := text[lines[first.Line]:]
	trim := strings.TrimLeft(ls, " ")
	if !strings.HasPrefix(trim, "- ") {
		return nil, fmt.Errorf("the volumes of %s are written in a way Yard cannot edit safely", name)
	}
	ind := strings.Repeat(" ", len(ls)-len(trim))
	return append(edits, insertAfter(lastLine(seq), entries(ind, fresh), text, lines)), nil
}

// entries writes the long-syntax items, each starting with "- " at ind.
func entries(ind string, ms []Mount) string {
	var b strings.Builder
	for _, m := range ms {
		b.WriteString(ind + "- " + entryText(ind+"  ", m) + "\n")
	}
	return b.String()
}

// entryText is one long-syntax item without its "- ": the first line bare, the others at ind.
func entryText(ind string, m Mount) string {
	lines := []string{"type: bind", "source: " + m.Source, "target: " + m.Target}
	if m.ReadOnly {
		lines = append(lines, "read_only: true")
	}
	lines = append(lines, "bind:", "  create_host_path: false")
	return strings.Join(lines, "\n"+ind)
}

// itemTarget is the container path of a volume item, short or long syntax.
func itemTarget(item *yaml.Node) (string, bool) {
	switch item.Kind {
	case yaml.ScalarNode:
		parts := strings.Split(item.Value, ":")
		if len(parts) < 2 {
			return "", false
		}
		return parts[1], true
	case yaml.MappingNode:
		if t := step(item, "target"); t != nil && t.Kind == yaml.ScalarNode {
			return t.Value, true
		}
	}
	return "", false
}

// replaceEntry points an existing entry at the new source. A short entry becomes the long form; a long bind entry
// only gets its source replaced; anything else (a named volume in long form, an alias) is refused.
func replaceEntry(item *yaml.Node, m Mount, name, text string, lines []int) (edit, error) {
	cant := fmt.Errorf("the volume of %s that mounts %s cannot be edited safely", name, m.Target)
	if item.Alias != nil || item.Anchor != "" || item.Kind == yaml.AliasNode {
		return edit{}, cant
	}
	switch item.Kind {
	case yaml.ScalarNode:
		if item.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
			return edit{}, cant
		}
		whole := item.Value
		off, ok := scalarOffset(item, whole, text, lines)
		if !ok {
			return edit{}, cant
		}
		return edit{off, len(whole), entryText(strings.Repeat(" ", item.Column-1), m)}, nil
	case yaml.MappingNode:
		srcNode, src := bindSource(item)
		if srcNode == nil {
			return edit{}, cant
		}
		if m.ReadOnly {
			// Rewrite the whole item so read_only and create_host_path are what the caller asked for. Only an entry
			// Yard could have written itself (these keys and nothing else) is rewritten.
			if !onlyKeys(item, "type", "source", "target", "read_only", "bind") || item.Line < 1 || item.Column < 1 || lastLine(item) >= len(lines) {
				return edit{}, cant
			}
			start := lines[item.Line] + item.Column - 1
			end := len(text)
			if next := lastLine(item) + 1; next < len(lines) {
				end = lines[next] - 1
			}
			return edit{start, end - start, entryText(strings.Repeat(" ", item.Column-1), m)}, nil
		}
		off, ok := scalarOffset(srcNode, src, text, lines)
		if !ok {
			return edit{}, cant
		}
		return edit{off, len(src), m.Source}, nil
	}
	return edit{}, cant
}

// lastLine is the line on which the node's text ends, as far as the parser tells.
func lastLine(n *yaml.Node) int {
	last := n.Line
	if n.Kind == yaml.ScalarNode {
		if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
			last += strings.Count(strings.TrimRight(n.Value, "\n"), "\n") + 1
		} else {
			last += strings.Count(n.Value, "\n")
		}
	}
	for _, c := range n.Content {
		if l := lastLine(c); l > last {
			last = l
		}
	}
	return last
}

// insertAfter puts body after the end of line.
func insertAfter(line int, body, text string, lines []int) edit {
	if line+1 < len(lines) {
		return edit{lines[line+1], 0, body}
	}
	if !strings.HasSuffix(text, "\n") {
		body = "\n" + body[:len(body)-1]
	}
	return edit{len(text), 0, body}
}

// onlyKeys reports whether the mapping has no key outside names.
func onlyKeys(n *yaml.Node, names ...string) bool {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if !slices.Contains(names, n.Content[i].Value) {
			return false
		}
	}
	return true
}

// ListMounts returns the long-syntax bind mounts of a service whose target is under dir (not dir itself), in file
// order. Entries it cannot read as a bind with a source are left out.
func ListMounts(text, service, dir string) ([]Mount, error) {
	d, err := parseDoc(text)
	if err != nil || d.root == nil {
		return nil, fmt.Errorf("the compose file cannot be read")
	}
	svc := childMap(d.root, "services")[service]
	if svc == nil || svc.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("the compose file has no service %q", service)
	}
	var out []Mount
	seq := step(svc, "volumes")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return nil, nil
	}
	for _, item := range seq.Content {
		t, ok := itemTarget(item)
		if !ok || item.Kind != yaml.MappingNode || !strings.HasPrefix(path.Clean(t), strings.TrimSuffix(dir, "/")+"/") {
			continue
		}
		if _, src := bindSource(item); src != "" {
			ro := step(item, "read_only")
			out = append(out, Mount{Service: service, Target: path.Clean(t), Source: src, ReadOnly: ro != nil && ro.Value == "true"})
		}
	}
	return out, nil
}

// RemoveMounts takes the entries of a service out of its volumes: every one whose target is under dir and not in
// keep. It never empties the list (an app with no volumes left is a mistake) and refuses an entry it cannot cut out
// whole.
func RemoveMounts(text, service, dir string, keep []string) (string, error) {
	d, err := parseDoc(text)
	if err != nil || d.root == nil {
		return "", fmt.Errorf("the compose file cannot be read")
	}
	svc := childMap(d.root, "services")[service]
	if svc == nil || svc.Kind != yaml.MappingNode {
		return "", fmt.Errorf("the compose file has no service %q", service)
	}
	seq := step(svc, "volumes")
	if seq == nil || seq.Kind != yaml.SequenceNode {
		return text, nil
	}
	lines := lineStarts(text)
	var edits []edit
	for _, item := range seq.Content {
		t, ok := itemTarget(item)
		if !ok || !strings.HasPrefix(path.Clean(t), strings.TrimSuffix(dir, "/")+"/") || slices.Contains(keep, path.Clean(t)) {
			continue
		}
		last := lastLine(item)
		if item.Kind != yaml.MappingNode || item.Line < 1 || last >= len(lines) || item.Alias != nil || item.Anchor != "" {
			return "", fmt.Errorf("the volume of %s that mounts %s cannot be edited safely", service, t)
		}
		end := len(text)
		if last+1 < len(lines) {
			end = lines[last+1]
		}
		edits = append(edits, edit{lines[item.Line], end - lines[item.Line], ""})
	}
	if len(edits) == 0 {
		return text, nil
	}
	if len(edits) == len(seq.Content) {
		return "", fmt.Errorf("the volumes of %s would be left empty", service)
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].off > edits[j].off })
	out := text
	for _, e := range edits {
		out = out[:e.off] + e.with + out[e.off+e.length:]
	}
	return out, nil
}

// RemoveMount takes the one volume of a service that mounts target out of the file, leaving every other volume as it is: the
// reverse of the split (split.go), when the files go back into the folder another bind already carries. The yard.files label is not
// touched.
func RemoveMount(text, service, target string) (string, error) {
	d, err := parseDoc(text)
	if err != nil || d.root == nil {
		return "", fmt.Errorf("the compose file cannot be read")
	}
	svc := childMap(d.root, "services")[service]
	if svc == nil || svc.Kind != yaml.MappingNode {
		return "", fmt.Errorf("the compose file has no service %q", service)
	}
	target = path.Clean(target)
	dir := path.Dir(target)
	var keep []string
	found := false
	if seq := step(svc, "volumes"); seq != nil && seq.Kind == yaml.SequenceNode {
		for _, item := range seq.Content {
			t, ok := itemTarget(item)
			if !ok {
				continue
			}
			if path.Clean(t) == target {
				found = true
			} else {
				keep = append(keep, path.Clean(t))
			}
		}
	}
	if !found {
		return text, nil
	}
	return RemoveMounts(text, service, dir, keep)
}
