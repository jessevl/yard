// @file records.go
// @description Joins the apps collection (written by internal/deploy, migration 009) to what Docker shows, so a deployed or adopted app is managed, keeps its recorded name, icon, pin and web port, and still appears while it has no containers.
// Used by: service.go (List, Get and every grouping by slug), model.go (split, buildApp).
//
// The collection name and field names are repeated here instead of imported because internal/deploy imports this
// package. Docker stays the truth for what runs; the record only says what Yard knows about the app.
package apps

import (
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/docker"
)

// recordsCollection is the PocketBase collection internal/deploy writes.
const recordsCollection = "apps"

// Deploy states the record keeps (the `state` field): the last deploy's outcome.
const (
	deployDeploying = "deploying"
	deployDeployed  = "deployed"
	deployFailed    = "failed"
	deployRemoving  = "removing"
)

// record is what the apps collection says about one app.
type record struct {
	slug, name, source, project, dir, icon, deployState string
	glyph, hue                                          string // the picture chosen in Settings: a Lucide name and a hue
	webPort                                             int    // a container port, as the compose analysis chose it
	pinned                                              bool
}

// records reads the apps collection. A missing collection or a failed read gives none: the list then comes from
// Docker alone, as it did before deploy existed.
func (s *Service) records() []record {
	if s.app == nil {
		return nil
	}
	recs, err := s.app.FindAllRecords(recordsCollection)
	if err != nil {
		return nil
	}
	out := make([]record, 0, len(recs))
	for _, r := range recs {
		out = append(out, recordOf(r))
	}
	return out
}

func recordOf(r *core.Record) record {
	return record{
		slug: r.GetString("slug"), name: r.GetString("name"), source: r.GetString("source"), project: r.GetString("project"),
		dir: r.GetString("dir"), icon: r.GetString("icon"), deployState: r.GetString("state"), glyph: r.GetString("iconGlyph"), hue: r.GetString("iconHue"),
		webPort: r.GetInt("webPort"), pinned: r.GetBool("pinned"),
	}
}

// Collections and job kinds written by internal/updates and internal/jobs, repeated for the same reason as above.
const (
	updatesCollection = "app_updates"
	jobsCollection    = "jobs"
	jobUpdate         = "app.update"
	jobRollback       = "app.rollback"
)

// updateSignals are what internal/updates says about apps: which have a newer image (the latest check) and which an
// update or rollback job holds right now.
type updateSignals struct{ available, updating map[string]bool }

func (s *Service) updateSignals() updateSignals {
	u := updateSignals{available: map[string]bool{}, updating: map[string]bool{}}
	if s.app == nil {
		return u
	}
	if recs, err := s.app.FindAllRecords(updatesCollection, dbx.HashExp{"available": true}); err == nil {
		for _, r := range recs {
			u.available[r.GetString("slug")] = true
		}
	}
	if recs, err := s.app.FindAllRecords(jobsCollection, dbx.In("kind", jobUpdate, jobRollback), dbx.In("status", "queued", "running")); err == nil {
		for _, r := range recs {
			u.updating[strings.TrimPrefix(r.GetString("resource"), "app:")] = true
		}
	}
	return u
}

// split groups containers with this service's records and update signals.
func (s *Service) split(cs []docker.Container) ([]*group, []docker.Container) {
	groups, system := split(cs, s.records())
	sig := s.updateSignals()
	for _, g := range groups {
		g.guard = s.guard
		if g.managed {
			g.updateAvailable, g.updating = sig.available[g.slug], sig.updating[g.slug]
		}
	}
	return groups, system
}
