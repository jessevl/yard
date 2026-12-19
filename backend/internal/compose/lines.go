// @file lines.go
// @description Finds the line of a key in the compose text, and the line a compose-go or YAML error points at, so the editor can mark it.
// Used by: analyze.go.
//
// compose-go reports schema errors by path ("services.web.ports.0 must be…") and YAML errors by line; the editor wants
// a line either way. Lookups are best effort: 0 means the line is unknown.
package compose

import (
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// doc is the parsed compose text, kept for line lookups.
type doc struct{ root *yaml.Node }

func parseDoc(text string) (*doc, error) {
	var n yaml.Node
	if err := yaml.Unmarshal([]byte(text), &n); err != nil {
		return nil, err
	}
	if n.Kind == 0 || len(n.Content) == 0 {
		return &doc{}, nil
	}
	return &doc{root: n.Content[0]}, nil
}

// node follows a path of mapping keys and sequence indexes. It returns the deepest node it could reach and whether it
// reached the end.
func (d *doc) node(path ...string) (*yaml.Node, bool) {
	cur := d.root
	if cur == nil {
		return nil, false
	}
	for _, seg := range path {
		next := step(cur, seg)
		if next == nil {
			return cur, false
		}
		cur = next
	}
	return cur, true
}

func step(n *yaml.Node, seg string) *yaml.Node {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == seg {
				return n.Content[i+1]
			}
		}
	case yaml.SequenceNode:
		if i, err := strconv.Atoi(seg); err == nil && i >= 0 && i < len(n.Content) {
			return n.Content[i]
		}
	case yaml.AliasNode:
		if n.Alias != nil {
			return step(n.Alias, seg)
		}
	}
	return nil
}

// line is the line of the node at path (a scalar's own line, a sequence item's line); 0 when it is not there.
func (d *doc) line(path ...string) int {
	n, ok := d.node(path...)
	if !ok || n == nil {
		return 0
	}
	return n.Line
}

// keyLine is the line of the key that holds the node at path; for a sequence item it is the item's line.
func (d *doc) keyLine(path ...string) int {
	if len(path) == 0 {
		return 0
	}
	parent, ok := d.node(path[:len(path)-1]...)
	if !ok || parent == nil || parent.Kind != yaml.MappingNode {
		return d.line(path...)
	}
	for i := 0; i+1 < len(parent.Content); i += 2 {
		if parent.Content[i].Value == path[len(path)-1] {
			return parent.Content[i].Line
		}
	}
	return 0
}

// order lists the keys of the mapping at path in file order.
func (d *doc) order(path ...string) []string {
	n, ok := d.node(path...)
	if !ok || n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	var out []string
	for i := 0; i+1 < len(n.Content); i += 2 {
		out = append(out, n.Content[i].Value)
	}
	return out
}

var (
	yamlLine = regexp.MustCompile(`line (\d+)`)
	// pathInError matches the dotted paths compose-go puts in messages: services.web.ports.0
	pathInError = regexp.MustCompile(`(?:services|volumes|networks|secrets|configs)(?:\.[A-Za-z0-9_-]+)+`)
	// extraProperty matches "Additional property foo is not allowed".
	extraProperty = regexp.MustCompile(`Additional property ([A-Za-z0-9_.-]+) is not allowed`)
)

// errorLine finds the line an error message points at: a "line N" from the YAML parser, else the deepest part of a
// dotted path in the message that exists in the text.
func (d *doc) errorLine(msg string) int {
	if m := yamlLine.FindStringSubmatch(msg); m != nil {
		n, _ := strconv.Atoi(m[1])
		return n
	}
	if d == nil || d.root == nil {
		return 0
	}
	p := pathInError.FindString(msg)
	if p == "" {
		return 0
	}
	segs := strings.Split(p, ".")
	if m := extraProperty.FindStringSubmatch(msg); m != nil {
		deeper := append(append([]string{}, segs...), m[1])
		if _, ok := d.node(deeper...); ok {
			return d.keyLine(deeper...)
		}
	}
	for i := len(segs); i > 0; i-- {
		if _, ok := d.node(segs[:i]...); ok {
			return d.keyLine(segs[:i]...)
		}
	}
	return 0
}

// LineOf finds the line of text that an error message points at (a compose or YAML error as `docker compose` prints
// it), or 0 when it points nowhere Yard can find.
func LineOf(text, msg string) int {
	d, err := parseDoc(text)
	if err != nil || d == nil {
		return (&doc{}).errorLine(msg)
	}
	return d.errorLine(msg)
}

// ReferencedFiles lists the files a compose file reads relative to its own directory besides .env: env_file and
// label_file entries and build contexts. An adopted project that uses them cannot be copied without them.
func ReferencedFiles(text string) []string {
	var raw struct {
		Services map[string]struct {
			EnvFile   any `yaml:"env_file"`
			LabelFile any `yaml:"label_file"`
			Build     any `yaml:"build"`
			Extends   any `yaml:"extends"`
		} `yaml:"services"`
	}
	if yaml.Unmarshal([]byte(text), &raw) != nil {
		return nil
	}
	var out []string
	add := func(s string) {
		if s != "" && s != ".env" && s != "./.env" {
			out = append(out, s)
		}
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			add(x)
		case []any:
			for _, i := range x {
				walk(i)
			}
		case map[string]any:
			if p, ok := x["path"]; ok {
				walk(p)
			}
		}
	}
	for _, s := range raw.Services {
		walk(s.EnvFile)
		walk(s.LabelFile)
		if b, ok := s.Build.(string); ok {
			add(b)
		} else if m, ok := s.Build.(map[string]any); ok {
			if c, ok := m["context"].(string); ok {
				add(c)
			}
		}
		if s.Extends != nil {
			add("extends")
		}
	}
	sort.Strings(out)
	return slices.Compact(out)
}
