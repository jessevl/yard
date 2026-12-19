/**
 * @file managed.go
 * @description Which compose projects are Yard's apps, as internal/apps decides it: a project with a record in the apps collection (deployed or adopted by link, whatever directory it runs from), or else a project in /srv/yard/apps/<slug>. Gives the update flow the app's real project name and directory.
 * Used by: check.go (projects), flow.go (snapshot, preflight, compose).
 *
 * Repeats the join in internal/apps/records.go instead of importing it: internal/apps imports this package for the
 * update signals. The two must agree, so a test in apps and one here cover the adopted-by-link case.
 */
package updates

import (
	"os"
	"path/filepath"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/docker"
)

// target is what compose needs to act on one app.
type target struct {
	slug    string
	project string // the compose project name, `-p`
	dir     string // the project directory, `--project-directory`
}

// managedApp is a managed app that has containers.
type managedApp struct {
	target
	containers []docker.Container
}

// managedApps lists the managed apps among cs. appsDir is where an app without a recorded directory lives.
func managedApps(app core.App, cs []docker.Container, appsDir string) []managedApp {
	byProject := map[string]*core.Record{}
	slugs := map[string]bool{}
	if recs, err := app.FindAllRecords(AppsCollection); err == nil {
		for _, r := range recs {
			byProject[r.GetString("project")] = r
			slugs[r.GetString("slug")] = true
		}
	}
	var out []managedApp
	for _, p := range docker.Group(cs).Projects {
		if r := byProject[p.Name]; r != nil {
			slug := r.GetString("slug")
			dir := r.GetString("dir")
			if dir == "" {
				dir = filepath.Join(appsDir, slug)
			}
			out = append(out, managedApp{target{slug, p.Name, dir}, p.Containers})
			continue
		}
		if p.Managed && !slugs[p.Slug()] {
			out = append(out, managedApp{target{p.Slug(), p.Name, filepath.Join(appsDir, p.Slug())}, p.Containers})
		}
	}
	return out
}

// composeFileNames are the names `docker compose` looks for, in its order.
var composeFileNames = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// composeFile returns the compose file in dir, or "" when there is none.
func composeFile(dir string) string {
	for _, n := range composeFileNames {
		p := filepath.Join(dir, n)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// resolve finds the target of slug: a managed app with containers, else the app's record (still deploying, or all
// containers gone), else the default directory when the slug is a valid name. ok is false for a name that is no app.
func resolve(app core.App, cs []docker.Container, appsDir, slug string) (target, bool) {
	for _, m := range managedApps(app, cs, appsDir) {
		if m.slug == slug {
			return m.target, true
		}
	}
	if r, err := app.FindFirstRecordByData(AppsCollection, "slug", slug); err == nil {
		dir := r.GetString("dir")
		if dir == "" {
			dir = filepath.Join(appsDir, slug)
		}
		return target{slug, r.GetString("project"), dir}, true
	}
	return target{slug, slug, filepath.Join(appsDir, slug)}, serviceRe.MatchString(slug)
}
