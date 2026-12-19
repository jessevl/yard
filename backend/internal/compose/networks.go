// @file networks.go
// @description Joins one service of a compose file to an external network that Yard made, and takes it out again: the service's networks list gets the name (with `default` first when the service had no list, so it keeps the project's own network), and the file's top-level networks get `<name>: external: true`. Removing undoes exactly that: when only `default` is left the service's list goes, and an empty top-level block goes too. The text is edited in place, so comments, order and quoting stay.
// Used by: internal/suite (Compass's private network).
//
// Pure like the rest of the analysis. A file written in a way that cannot be edited without guessing (flow-style lists,
// anchors) or a service that sets network_mode (which compose refuses next to networks) is refused with an error,
// never rewritten. Running it twice gives the same text.
package compose

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

var safeNetworkName = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)

// ErrNetworkMode is AddNetwork's refusal for a service that sets network_mode: it cannot join a network as well.
var ErrNetworkMode = errors.New("the service sets network_mode")

// DeclaresNetwork reports whether the file's top-level networks name the network: compose then needs it to exist,
// whichever service uses it.
func DeclaresNetwork(text, network string) bool {
	d, err := parseDoc(text)
	if err != nil || d.root == nil {
		return false
	}
	_, ok := childMap(d.root, "networks")[network]
	return ok
}

// HasNetwork reports whether the service lists the network and the file declares it at the top level.
func HasNetwork(text, service, network string) bool {
	d, err := parseDoc(text)
	if err != nil || d.root == nil {
		return false
	}
	svc := childMap(d.root, "services")[service]
	if svc == nil || !listsNetwork(step(svc, "networks"), network) {
		return false
	}
	_, ok := childMap(d.root, "networks")[network]
	return ok
}

// listsNetwork reports whether a service's networks node (list or map) names the network.
func listsNetwork(n *yaml.Node, network string) bool {
	if n == nil {
		return false
	}
	switch n.Kind {
	case yaml.SequenceNode:
		for _, it := range n.Content {
			if it.Value == network {
				return true
			}
		}
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == network {
				return true
			}
		}
	}
	return false
}

// blockNode is true for a list or map written in block style, which Yard can edit line by line.
func blockNode(n *yaml.Node) bool {
	return n != nil && (n.Kind == yaml.SequenceNode || n.Kind == yaml.MappingNode) && n.Style&yaml.FlowStyle == 0 && len(n.Content) > 0 && n.Anchor == ""
}

// indentOfLine is the leading spaces of the 1-based line.
func indentOfLine(text string, starts []int, line int) string {
	if line < 1 || line >= len(starts) {
		return ""
	}
	rest := text[starts[line]:]
	return rest[:len(rest)-len(strings.TrimLeft(rest, " "))]
}

// AddNetwork returns text with the service joined to the external network.
func AddNetwork(text, service, network string) (string, error) {
	if !safeNetworkName.MatchString(network) {
		return "", fmt.Errorf("the network name %q cannot be written into a compose file", network)
	}
	d, err := parseDoc(text)
	if err != nil || d.root == nil {
		return "", fmt.Errorf("the compose file cannot be read")
	}
	svc := childMap(d.root, "services")[service]
	if svc == nil || svc.Kind != yaml.MappingNode || len(svc.Content) == 0 {
		return "", fmt.Errorf("the compose file has no service %q", service)
	}
	if step(svc, "network_mode") != nil {
		return "", fmt.Errorf("%s: %w", service, ErrNetworkMode)
	}
	starts := lineStarts(text)
	var edits []edit
	nets := step(svc, "networks")
	switch {
	case nets == nil:
		ind := strings.Repeat(" ", svc.Content[0].Column-1)
		body := ind + "networks:\n" + ind + "  - default\n" + ind + "  - " + network + "\n"
		edits = append(edits, insertAfter(lastLine(svc), body, text, starts))
	case listsNetwork(nets, network):
	case !blockNode(nets):
		return "", fmt.Errorf("the networks of %s are written in a way Yard cannot edit safely", service)
	case nets.Kind == yaml.SequenceNode:
		ind := indentOfLine(text, starts, nets.Content[0].Line)
		edits = append(edits, insertAfter(lastLine(nets), ind+"- "+network+"\n", text, starts))
	default:
		ind := indentOfLine(text, starts, nets.Content[0].Line)
		edits = append(edits, insertAfter(lastLine(nets), ind+network+": {}\n", text, starts))
	}
	top := step(d.root, "networks")
	switch {
	case top == nil:
		body := "networks:\n  " + network + ":\n    external: true\n"
		if !strings.HasSuffix(text, "\n") {
			body = "\n" + body
		}
		edits = append(edits, edit{len(text), 0, body})
	case listsNetwork(top, network):
	case !blockNode(top) || top.Kind != yaml.MappingNode:
		return "", fmt.Errorf("the networks of the compose file are written in a way Yard cannot edit safely")
	default:
		ind := indentOfLine(text, starts, top.Content[0].Line)
		edits = append(edits, insertAfter(lastLine(top), ind+network+":\n"+ind+"  external: true\n", text, starts))
	}
	return apply(text, edits), nil
}

// RemoveNetwork returns text with the service taken out of the network and the network's top-level entry gone.
func RemoveNetwork(text, service, network string) (string, error) {
	d, err := parseDoc(text)
	if err != nil || d.root == nil {
		return "", fmt.Errorf("the compose file cannot be read")
	}
	starts := lineStarts(text)
	var edits []edit
	if svc := childMap(d.root, "services")[service]; svc != nil && svc.Kind == yaml.MappingNode {
		key, nets := keyOf(svc, "networks")
		if listsNetwork(nets, network) {
			if !blockNode(nets) {
				return "", fmt.Errorf("the networks of %s are written in a way Yard cannot edit safely", service)
			}
			rest := otherEntries(nets, network)
			if len(rest) == 0 || (len(rest) == 1 && rest[0] == "default") {
				edits = append(edits, cutLines(text, starts, key.Line, lastLine(nets)))
			} else {
				e, err := cutEntry(text, starts, nets, network)
				if err != nil {
					return "", err
				}
				edits = append(edits, e)
			}
		}
	}
	key, top := keyOf(d.root, "networks")
	if listsNetwork(top, network) {
		if !blockNode(top) || top.Kind != yaml.MappingNode {
			return "", fmt.Errorf("the networks of the compose file are written in a way Yard cannot edit safely")
		}
		if len(otherEntries(top, network)) == 0 {
			edits = append(edits, cutLines(text, starts, key.Line, lastLine(top)))
		} else {
			e, err := cutEntry(text, starts, top, network)
			if err != nil {
				return "", err
			}
			edits = append(edits, e)
		}
	}
	return apply(text, edits), nil
}

// keyOf returns a mapping's key node and value node for name.
func keyOf(m *yaml.Node, name string) (*yaml.Node, *yaml.Node) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == name {
			return m.Content[i], m.Content[i+1]
		}
	}
	return nil, nil
}

// otherEntries names the entries of a networks list or map other than network.
func otherEntries(n *yaml.Node, network string) []string {
	var out []string
	if n.Kind == yaml.SequenceNode {
		for _, it := range n.Content {
			if it.Value != network {
				out = append(out, it.Value)
			}
		}
		return out
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value != network {
			out = append(out, n.Content[i].Value)
		}
	}
	return out
}

// cutEntry removes the lines of one entry of a block list or map.
func cutEntry(text string, starts []int, n *yaml.Node, network string) (edit, error) {
	if n.Kind == yaml.SequenceNode {
		for _, it := range n.Content {
			if it.Value == network {
				return cutLines(text, starts, it.Line, lastLine(it)), nil
			}
		}
	} else {
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == network {
				return cutLines(text, starts, n.Content[i].Line, lastLine(n.Content[i+1])), nil
			}
		}
	}
	return edit{}, fmt.Errorf("no entry %q", network)
}

// cutLines removes whole lines from..to (1-based, inclusive).
func cutLines(text string, starts []int, from, to int) edit {
	off := starts[from]
	end := len(text)
	if to+1 < len(starts) {
		end = starts[to+1]
	}
	return edit{off, end - off, ""}
}

// apply makes the edits from the end of the text backwards, so earlier offsets stay right. Two inserts at the same
// offset land in the order they were listed.
func apply(text string, edits []edit) string {
	slices.Reverse(edits)
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].off > edits[j].off })
	for _, e := range edits {
		text = text[:e.off] + e.with + text[e.off+e.length:]
	}
	return text
}
