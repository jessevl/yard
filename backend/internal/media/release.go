// @file release.go
// @description Picks the release a media app is installed on: the newest tag in the image's registry that is at least 14 days old, never below the bundled tag, never past its major version, and the bundled tag whenever the registry cannot say.
// Used by: setup.go.
//
// A tag counts as a release only when it has the same shape as the bundled tag: the digit runs become `\d+` and every
// other character must match, so `4.0.20.3014-ls1` admits `4.0.21.3100-ls7` but not `develop-4.0.21`, `nightly` or
// `4.0.21.3100-ls7-rc`. Releases are ordered by all their digit runs in turn. The major version is capped at the
// bundled one: the recipes are tested against it, so a new major version arrives only with a Yard release
// that bundles it. Plain updates still offer one.
package media

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"yard/internal/updates"
)

const (
	// minAge is how old a release must be, the rule Yard's own dependencies follow.
	minAge = 14 * 24 * time.Hour
	// maxLookups bounds the config reads for one app: LinuxServer rebuilds often, so a fortnight holds several tags.
	maxLookups = 15
	// releaseTimeout bounds all the registry calls for one app so a slow registry never holds a setup up.
	releaseTimeout = 15 * time.Second
)

// Releases is the registry as the media setup uses it; *updates.Registry satisfies it.
type Releases interface {
	Tags(ctx context.Context, ref updates.Ref) ([]string, error)
	Created(ctx context.Context, ref updates.Ref) (time.Time, error)
}

var digitRun = regexp.MustCompile(`\d+`)

// tagKey reads a tag's digit runs, or false when it is not shaped like shape.
func tagKey(shape *regexp.Regexp, tag string) ([]int, bool) {
	if !shape.MatchString(tag) {
		return nil, false
	}
	var key []int
	for _, d := range digitRun.FindAllString(tag, -1) {
		n, err := strconv.Atoi(d)
		if err != nil {
			return nil, false
		}
		key = append(key, n)
	}
	return key, true
}

func shapeOf(tag string) *regexp.Regexp {
	parts := digitRun.Split(tag, -1)
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}
	return regexp.MustCompile(`^` + strings.Join(parts, `\d+`) + `$`)
}

// candidates are the releases that may replace bundled, newest first, bundled itself excluded.
func candidates(bundled string, tags []string) []string {
	shape := shapeOf(bundled)
	floor, ok := tagKey(shape, bundled)
	if !ok {
		return nil
	}
	type rel struct {
		tag string
		key []int
	}
	var rels []rel
	seen := map[string]bool{}
	for _, t := range tags {
		k, ok := tagKey(shape, t)
		// The major cap: the first number must be the bundled one.
		if !ok || seen[t] || k[0] != floor[0] || slices.Compare(k, floor) <= 0 {
			continue
		}
		seen[t] = true
		rels = append(rels, rel{t, k})
	}
	slices.SortFunc(rels, func(a, b rel) int { return slices.Compare(b.key, a.key) })
	out := make([]string, len(rels))
	for i, r := range rels {
		out[i] = r.tag
	}
	return out
}

// chooseTag is the newest candidate built at least minAge before now, else bundled. created reads a tag's build date;
// any error ends the search with bundled, since an unknown date must not pass for an old one.
func chooseTag(bundled string, tags []string, now time.Time, created func(tag string) (time.Time, error)) (string, error) {
	cands := candidates(bundled, tags)
	if len(cands) > maxLookups {
		cands = cands[:maxLookups]
	}
	for _, t := range cands {
		at, err := created(t)
		if err != nil {
			return bundled, fmt.Errorf("date of %s: %w", t, err)
		}
		if now.Sub(at) >= minAge {
			return t, nil
		}
	}
	return bundled, nil
}

// imageLine finds the image line of a compose file; the greedy first group keeps a registry port in the repository.
var imageLine = regexp.MustCompile(`(?m)^\s*image:\s*(\S+):(\S+)[ \t]*$`)

// bundledImage reads the repository and tag the embedded compose file names.
func bundledImage(compose string) (repo, tag string, ok bool) {
	m := imageLine.FindStringSubmatch(compose)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// release returns the compose text with the chosen tag, and the tag. It never fails the setup: any trouble leaves the
// bundled tag and writes one line to the log.
func (s *Service) release(ctx context.Context, id, compose string) (string, string) {
	repo, bundled, ok := bundledImage(compose)
	if !ok || s.o.Releases == nil {
		return compose, bundled
	}
	fallback := func(err error) (string, string) {
		s.app.Logger().Warn("media: newest release not found, using the bundled one", "app", id, "tag", bundled, "error", err)
		return compose, bundled
	}
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	ref, err := updates.ParseRef(repo)
	if err != nil {
		return fallback(err)
	}
	tags, err := s.o.Releases.Tags(ctx, ref)
	if err != nil {
		return fallback(err)
	}
	tag, err := chooseTag(bundled, tags, s.o.Now(), func(t string) (time.Time, error) {
		r := ref
		r.Tag = t
		return s.o.Releases.Created(ctx, r)
	})
	if err != nil {
		return fallback(err)
	}
	if tag == bundled {
		return compose, bundled
	}
	return strings.Replace(compose, "image: "+repo+":"+bundled, "image: "+repo+":"+tag, 1), tag
}
