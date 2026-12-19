// @file accessapps.go
// @description Apps outside the suite that sit behind Yard's sign-in: which of them the Access matrix lists (one column each, "Can open" or "No access"), and the clean-up of a column's ticks once the app's last route with Yard's sign-in is gone.
// Used by: internal/suite (matrix columns), Service.Reconcile (prune).
package network

import (
	"slices"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// ForwardAuthApps are the slugs of the apps that are not suite apps and have at least one route with Yard's sign-in on
// (at home or public), sorted. A route without an app slug has no column: only admins open it.
func ForwardAuthApps(app core.App, isSuite func(string) bool) []string {
	recs, err := app.FindRecordsByFilter("routes", "forwardAuth = true && app != ''", "app", 0, 0)
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range recs {
		slug := r.GetString("app")
		if !isSuite(slug) && !slices.Contains(out, slug) {
			out = append(out, slug)
		}
	}
	slices.Sort(out)
	return out
}

// pruneAccess deletes the matrix ticks of apps that no longer have a column. The ticks are removed rather than kept so a
// later route that happens to reuse the app's name does not open to people ticked long ago. Suite apps' rows are the
// suite's own and are never touched here.
func (s *Service) pruneAccess() {
	rows, err := s.app.FindRecordsByFilter("person_apps", "id != ''", "", 0, 0)
	if err != nil {
		return
	}
	keep := ForwardAuthApps(s.app, s.isSuite)
	for _, r := range rows {
		slug := r.GetString("app")
		if s.isSuite(slug) || slices.Contains(keep, slug) {
			continue
		}
		if err := s.app.Delete(r); err != nil {
			s.app.Logger().Error("prune access row", "app", slug, "error", err)
		}
	}
}
