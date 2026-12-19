// @file tags.go
// @description Reads version numbers out of image tags and finds newer ones of the same shape (newer semver tags for pinned versions).
// Used by: check.go.
//
// "Same shape" means the same optional "v" prefix, the same number of dotted parts and the same suffix ("-alpine",
// "-cuda"), so 1.27 never suggests 1.27.3 or 1.28-alpine. Pre-release tags have a different suffix and never match
// a release.
package updates

import (
	"regexp"
	"slices"
	"strconv"
)

var versionRe = regexp.MustCompile(`^(v?)(\d+(?:\.\d+)*)([-_.a-zA-Z0-9]*)$`)

// Version is a tag read as a version number.
type Version struct {
	Prefix string
	Parts  []int
	Suffix string
	Tag    string
}

// ParseVersion reads a tag like "v2.18.4" or "16-alpine"; ok is false for "latest", "stable" and similar.
func ParseVersion(tag string) (Version, bool) {
	m := versionRe.FindStringSubmatch(tag)
	if m == nil {
		return Version{}, false
	}
	var parts []int
	start := 0
	num := m[2]
	for i := 0; i <= len(num); i++ {
		if i == len(num) || num[i] == '.' {
			n, err := strconv.Atoi(num[start:i])
			if err != nil {
				return Version{}, false
			}
			parts = append(parts, n)
			start = i + 1
		}
	}
	// A suffix must start with a separator, so "1.2.3beta" and "20240101abc" are not versions.
	if s := m[3]; s != "" && s[0] != '-' && s[0] != '_' {
		return Version{}, false
	}
	return Version{Prefix: m[1], Parts: parts, Suffix: m[3], Tag: tag}, true
}

// Compare orders versions of the same shape by their numbers.
func (v Version) Compare(o Version) int { return slices.Compare(v.Parts, o.Parts) }

func (v Version) sameShape(o Version) bool {
	return v.Prefix == o.Prefix && v.Suffix == o.Suffix && len(v.Parts) == len(o.Parts)
}

// Newer is the newest tag of each size of step above the current one; empty when there is none.
type Newer struct {
	// Patch keeps the first two numbers (1.2.3 → 1.2.9). With one or two parts it is always empty: "16" and "1.27"
	// float on their own, so there is nothing to pin forward.
	Patch string `json:"patch,omitempty"`
	// Minor keeps the first number (1.2.3 → 1.9.0).
	Minor string `json:"minor,omitempty"`
	// Major is anything newer.
	Major string `json:"major,omitempty"`
}

// Any is true when some newer tag exists.
func (n Newer) Any() bool { return n.Patch != "" || n.Minor != "" || n.Major != "" }

// NewerTags finds, among tags, the newest above current for each step. A current tag that is not a version has none.
func NewerTags(current string, tags []string) Newer {
	cur, ok := ParseVersion(current)
	if !ok {
		return Newer{}
	}
	var patch, minor, major *Version
	pick := func(slot **Version, v Version) {
		if *slot == nil || v.Compare(**slot) > 0 {
			c := v
			*slot = &c
		}
	}
	for _, t := range tags {
		v, ok := ParseVersion(t)
		if !ok || !cur.sameShape(v) || v.Compare(cur) <= 0 {
			continue
		}
		switch {
		case len(cur.Parts) >= 3 && v.Parts[0] == cur.Parts[0] && v.Parts[1] == cur.Parts[1]:
			pick(&patch, v)
		case v.Parts[0] == cur.Parts[0]:
			pick(&minor, v)
		default:
			pick(&major, v)
		}
	}
	var n Newer
	if patch != nil {
		n.Patch = patch.Tag
	}
	if minor != nil {
		n.Minor = minor.Tag
	}
	if major != nil {
		n.Major = major.Tag
	}
	return n
}
