// @file resolve.go
// @description Picks the release a new suite install starts on: the newest plain release tag in the app's registry, never lower than the bundled minimum (versions.json). When the registry cannot be asked, answers an error or has nothing newer, the bundled minimum is used and the install says so.
// Used by: install.go.
//
// The tag written into the compose file is always an exact version, never `latest`, so nothing about an installed app
// changes by itself; later updates go through Yard's manual update flow.
package suite

import (
	"context"
	"fmt"
	"time"

	"yard/internal/updates"
)

// resolveTimeout bounds the registry lookup so a slow registry never holds an install up.
const resolveTimeout = 5 * time.Second

// plainRelease reads tags like 0.1.1: no "v" prefix, no suffix (so no pre-releases, sha tags or "latest"), three numbers.
func plainRelease(tag string) (updates.Version, bool) {
	v, ok := updates.ParseVersion(tag)
	if !ok || v.Prefix != "" || v.Suffix != "" || len(v.Parts) != 3 {
		return updates.Version{}, false
	}
	return v, true
}

// newest is the highest plain release in tags that is not below min, or "" when there is none.
func newest(tags []string, min string) string {
	floor, ok := plainRelease(min)
	if !ok {
		return ""
	}
	best := ""
	var bestV updates.Version
	for _, t := range tags {
		v, ok := plainRelease(t)
		if !ok || v.Compare(floor) < 0 {
			continue
		}
		if best == "" || v.Compare(bestV) > 0 {
			best, bestV = t, v
		}
	}
	return best
}

// Resolve returns the release tag a new install of the app starts on and a sentence for the person when it fell
// back to the bundled minimum.
func (s *Service) Resolve(ctx context.Context, a App) (tag, note string, err error) {
	min, err := a.Version()
	if err != nil {
		return "", "", err
	}
	fallback := func(why string) (string, string, error) {
		return min, fmt.Sprintf("Could not find the newest %s release (%s), so Yard installed %s, the version it ships with. Update it from Apps when you like.", a.Name, why, min), nil
	}
	if s.opts.Registry == nil {
		return fallback("no registry to ask")
	}
	ref, err := updates.ParseRef(s.repo(a))
	if err != nil {
		return "", "", fmt.Errorf("read image of %s: %w", a.ID, err)
	}
	ctx, cancel := context.WithTimeout(ctx, resolveTimeout)
	defer cancel()
	tags, err := s.opts.Registry.Tags(ctx, ref)
	if err != nil {
		s.app.Logger().Warn("suite: list releases", "app", a.ID, "error", err)
		return fallback("the registry did not answer")
	}
	if best := newest(tags, min); best != "" {
		return best, "", nil
	}
	return fallback("the registry lists nothing newer")
}
