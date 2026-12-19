// @file imagetag.go
// @description Reads and changes the tag of one service's `image:` line in the person's compose text: the only line Yard edits when it moves an app to a newer version. A narrow line edit, not a re-encode, so every other byte stays as it was, comments and line endings included. It refuses whenever the line cannot be found unambiguously.
// Used by: internal/updates (version moves and their rollback).
//
// Refused: the service or its image is an alias or a merge key (`<<`), the image key is repeated, the value is not a
// plain or quoted one-line string, it holds a variable (`${TAG}`), it is pinned by digest, or the YAML around it is in
// flow style on the same line. The caller then tells the person to change the tag by hand.
package compose

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// ErrImageLine: the service's image line cannot be found or edited without guessing; the message says why.
var ErrImageLine = errors.New("cannot edit the image line")

var tagRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

// imageNode finds the value node of services.<service>.image and checks it is safe to edit in place.
func imageNode(text, service string) (*yaml.Node, error) {
	fail := func(why string) (*yaml.Node, error) {
		return nil, fmt.Errorf("%w of %s: %s", ErrImageLine, service, why)
	}
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(text), &root); err != nil || len(root.Content) == 0 {
		return fail("the file does not parse")
	}
	d := &doc{root: root.Content[0]}
	svc, ok := d.node("services", service)
	if !ok || svc.Kind != yaml.MappingNode {
		return fail("the service is not written out in this file")
	}
	var val *yaml.Node
	for i := 0; i+1 < len(svc.Content); i += 2 {
		switch k := svc.Content[i]; {
		case k.Value == "<<":
			return fail("the service uses a merge key")
		case k.Value == "image":
			if val != nil {
				return fail("the image is set twice")
			}
			val = svc.Content[i+1]
		}
	}
	switch {
	case val == nil:
		return fail("the service has no image line")
	case val.Kind != yaml.ScalarNode || val.Anchor != "" || val.Tag != "!!str":
		return fail("the image is not a plain text value")
	case strings.Contains(val.Value, "$"):
		return fail("the image uses a variable")
	case val.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
		return fail("the image is a block value")
	}
	return val, nil
}

// ImageOf is the image reference the service's line spells.
func ImageOf(text, service string) (string, error) {
	n, err := imageNode(text, service)
	if err != nil {
		return "", err
	}
	return n.Value, nil
}

// withTag returns ref with its tag replaced (or added); a digest-pinned reference has no tag to change.
func withTag(ref, tag string) (string, error) {
	if strings.Contains(ref, "@") {
		return "", fmt.Errorf("%w: %s is pinned by digest", ErrImageLine, ref)
	}
	if !tagRe.MatchString(tag) {
		return "", fmt.Errorf("%w: %q is not a tag", ErrImageLine, tag)
	}
	slash := strings.LastIndex(ref, "/")
	if colon := strings.LastIndex(ref, ":"); colon > slash {
		return ref[:colon+1] + tag, nil
	}
	return ref + ":" + tag, nil
}

// SetImageTag changes the tag in the service's image line and nothing else. It returns the new text.
func SetImageTag(text, service, tag string) (string, error) {
	n, err := imageNode(text, service)
	if err != nil {
		return "", err
	}
	next, err := withTag(n.Value, tag)
	if err != nil {
		return "", err
	}
	lines := strings.SplitAfter(text, "\n")
	if n.Line < 1 || n.Line > len(lines) {
		return "", fmt.Errorf("%w of %s: the line is not where the parser says", ErrImageLine, service)
	}
	line := lines[n.Line-1]
	runes := []rune(line)
	if n.Column < 1 || n.Column-1 > len(runes) {
		return "", fmt.Errorf("%w of %s: the value is not where the parser says", ErrImageLine, service)
	}
	head, rest := string(runes[:n.Column-1]), string(runes[n.Column-1:])
	quote := ""
	switch {
	case n.Style&yaml.DoubleQuotedStyle != 0:
		quote = `"`
	case n.Style&yaml.SingleQuotedStyle != 0:
		quote = `'`
	}
	old := quote + n.Value + quote
	tail, ok := strings.CutPrefix(rest, old)
	if !ok || (tail != "" && !strings.ContainsAny(tail[:1], " \t\r\n#")) {
		return "", fmt.Errorf("%w of %s: the value is not on one line of its own", ErrImageLine, service)
	}
	lines[n.Line-1] = head + quote + next + quote + tail
	out := strings.Join(lines, "")
	// Safety net: the result must read back as the same file with only this tag changed.
	if got, err := ImageOf(out, service); err != nil || got != next {
		return "", fmt.Errorf("%w of %s: the edit did not read back", ErrImageLine, service)
	}
	return out, nil
}
