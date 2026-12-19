// @file textedit.go
// @description Small helpers for editing a compose file's text in place: byte offsets of lines, the offset of a scalar the parser found, and a replacement record. They keep comments, order and quoting because only the edited scalar changes.
// Used by: mounts.go.
//
// Pure: they read the text and the YAML nodes, never the host.
package compose

import (
	"strings"

	"go.yaml.in/yaml/v3"
)

// edit is one replacement in the compose text.
type edit struct {
	off, length int
	with        string
}

func childMap(n *yaml.Node, key string) map[string]*yaml.Node {
	out := map[string]*yaml.Node{}
	if n == nil {
		return out
	}
	m := step(n, key)
	if m == nil || m.Kind != yaml.MappingNode {
		return out
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		out[m.Content[i].Value] = m.Content[i+1]
	}
	return out
}

// lineStarts gives the byte offset at which each line (1-based, index 0 unused) starts.
func lineStarts(text string) []int {
	starts := []int{0, 0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// scalarOffset finds src inside the scalar node in the text. It only answers for a plain or single-line quoted
// scalar whose text really starts with src at the position the parser gave; anything else is not edited.
func scalarOffset(n *yaml.Node, src, text string, starts []int) (int, bool) {
	if n.Line < 1 || n.Line >= len(starts) || n.Column < 1 || n.Alias != nil || n.Anchor != "" {
		return 0, false
	}
	if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
		return 0, false
	}
	off := starts[n.Line] + n.Column - 1
	if n.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
		off++
	}
	if off < 0 || off+len(src) > len(text) || text[off:off+len(src)] != src {
		return 0, false
	}
	return off, true
}

// bindSource returns the scalar that holds a volume item's host source and its text, when the item is a bind mount by
// path (./x, ../x, /x); named volumes and anything else come back nil.
func bindSource(item *yaml.Node) (*yaml.Node, string) {
	switch item.Kind {
	case yaml.ScalarNode:
		src, _, ok := strings.Cut(item.Value, ":")
		if !ok || !pathSource(src) {
			return nil, ""
		}
		return item, src
	case yaml.MappingNode:
		typ := step(item, "type")
		srcNode := step(item, "source")
		if srcNode == nil || srcNode.Kind != yaml.ScalarNode || !pathSource(srcNode.Value) {
			return nil, ""
		}
		if typ != nil && typ.Value != "bind" {
			return nil, ""
		}
		return srcNode, srcNode.Value
	}
	return nil, ""
}

func pathSource(s string) bool {
	return strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") || strings.HasPrefix(s, "/") || s == "."
}
