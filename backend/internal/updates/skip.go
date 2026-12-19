// @file skip.go
// @description "Skip this version": the person tells Yard an update is not wanted. The digest the registry has now is kept per service in the app's record (apps.skippedUpdate); the check then reports the image as not available until the registry has a different digest. Undoing it clears the record and the update shows again at once, with no registry call.
// Used by: the skip-update endpoint.
package updates

import (
	"fmt"
)

// skippedDigests is service → the digest the person skipped; empty when none.
func (c *Checker) skippedDigests(slug string) map[string]string {
	out := map[string]string{}
	if rec, err := c.appRecord(slug); err == nil {
		_ = rec.UnmarshalJSONField("skippedUpdate", &out)
	}
	if out == nil {
		out = map[string]string{}
	}
	return out
}

// SetSkipped skips (true) the updates the stored check shows, or brings them back (false). It rewrites the stored check
// from what it already knows, so the answer is instant. ErrNoRecord when Yard keeps no record of the app.
func (c *Checker) SetSkipped(slug string, skip bool) (State, error) {
	rec, err := c.appRecord(slug)
	if err != nil {
		return State{}, err
	}
	st, err := c.State(slug)
	if err != nil {
		return State{}, err
	}
	kept := map[string]string{}
	if skip {
		for _, i := range st.Images {
			if i.Available {
				kept[i.Service] = i.updateKey()
			}
			if i.Major != "" {
				kept[i.Service+majorKey] = i.Major
			}
		}
	}
	for n := range st.Images {
		i := &st.Images[n]
		switch {
		case skip && i.Available:
			i.Available, i.SkippedVersion = false, true
		case !skip && i.SkippedVersion:
			i.Available, i.SkippedVersion = true, false
		}
		i.MajorSkipped = skip && i.Major != ""
	}
	st.Available = false
	for _, i := range st.Images {
		st.Available = st.Available || i.Available
	}
	if len(kept) == 0 {
		rec.Set("skippedUpdate", nil)
	} else {
		rec.Set("skippedUpdate", kept)
	}
	if err := c.app.Save(rec); err != nil {
		return State{}, fmt.Errorf("save skipped update of %s: %w", slug, err)
	}
	if row, err := c.record(slug); err == nil {
		row.Set("images", st.Images)
		row.Set("available", st.Available)
		if err := c.app.Save(row); err != nil {
			return State{}, fmt.Errorf("save update state of %s: %w", slug, err)
		}
	}
	return st, nil
}
