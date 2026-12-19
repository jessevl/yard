// @file fakeapps.go
// @description Gives the example box (YARD_HOST=fake) the apps records a real box Yard set up would have, one per managed compose project, so `make dev` can keep update policies and behaves like the real thing.
// Used by: Setup in server.go (fake host only).
package server

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/docker"
	"yard/internal/fakehost"
	"yard/internal/hostfs"
)

// seedFakeApps creates a deployed apps record for every managed project of the example box that has none. It is
// deterministic (the catalog is fixed) and idempotent, so a restart of `make dev` changes nothing.
func seedFakeApps(app core.App, engine docker.Engine, fsys *hostfs.FS) error {
	cs, err := engine.Containers(context.Background())
	if err != nil {
		return fmt.Errorf("list example containers: %w", err)
	}
	col, err := app.FindCachedCollectionByNameOrId("apps")
	if err != nil {
		return fmt.Errorf("apps collection: %w", err)
	}
	for _, p := range docker.Group(cs).Managed() {
		slug := p.Slug()
		if _, err := app.FindFirstRecordByData("apps", "slug", slug); err == nil {
			continue
		}
		name := prettyName(p.Name)
		for _, c := range p.Containers {
			if n := strings.TrimSpace(c.Labels["yard.name"]); n != "" {
				name = n
				break
			}
		}
		r := core.NewRecord(col)
		r.Set("name", name)
		r.Set("slug", slug)
		r.Set("source", "compose")
		r.Set("state", "deployed")
		r.Set("project", p.Name)
		r.Set("updatePolicy", "ask")
		if err := app.Save(r); err != nil {
			return fmt.Errorf("record for %s: %w", slug, err)
		}
	}
	if err := seedFakeComposeFiles(fsys); err != nil {
		return err
	}
	return seedFakeHistory(app)
}

// seedFakeComposeFiles writes a believable compose.yml (and .env) into each managed app's directory on the example box,
// so the Compose and Settings tabs show the real editor. A file that is already there is left alone: a restart keeps what
// development changed.
func seedFakeComposeFiles(fsys *hostfs.FS) error {
	if fsys == nil {
		return nil
	}
	for _, f := range append(fakehost.ExampleFiles(), fakehost.UnmanagedFiles()...) {
		dir := docker.AppsDir + "/" + f.Slug
		if f.Dir != "" {
			dir = f.Dir
		}
		if _, err := fsys.ReadFile(dir + "/compose.yml"); err == nil {
			continue
		}
		if _, err := fsys.MkdirAll("system", dir, 0o755, nil); err != nil {
			return fmt.Errorf("example app directory %s: %w", f.Slug, err)
		}
		if err := fsys.WriteFile("system", dir+"/compose.yml", []byte(f.Compose), 0o644, nil); err != nil {
			return fmt.Errorf("example compose file of %s: %w", f.Slug, err)
		}
		if f.Env != "" {
			if err := fsys.WriteFile("system", dir+"/.env", []byte(f.Env), 0o600, nil); err != nil {
				return fmt.Errorf("example .env of %s: %w", f.Slug, err)
			}
		}
	}
	return nil
}

// seedFakeHistory gives Drift one past update (2.4.0 to 2.4.1, three days ago), so History has a row and "Roll back"
// can be shown: the example box still has the 2.4.0 image. Idempotent.
func seedFakeHistory(app core.App) error {
	if _, err := app.FindFirstRecordByData("app_versions", "slug", "drift"); err == nil {
		return nil
	}
	col, err := app.FindCachedCollectionByNameOrId("app_versions")
	if err != nil {
		return fmt.Errorf("app_versions collection: %w", err)
	}
	ref := func(tag string) map[string]string {
		image := "ghcr.io/jessevl/drift:" + tag
		return map[string]string{"service": "drift", "image": image, "imageId": fakehost.ImageID(image), "digest": fakehost.ImageDigest(image)}
	}
	at := time.Now().Add(-72 * time.Hour).UTC().Truncate(time.Second)
	r := core.NewRecord(col)
	r.Set("created", at.Format("2006-01-02 15:04:05.000Z"))
	r.Set("slug", "drift")
	r.Set("kind", "update")
	r.Set("result", "updated")
	r.Set("from", []map[string]string{ref("2.4.0")})
	r.Set("to", []map[string]string{ref("2.4.1")})
	r.Set("healthy", true)
	r.Set("createdBy", "schedule:updates")
	r.Set("started", at.Format("2006-01-02 15:04:05.000Z"))
	r.Set("finished", at.Add(48*time.Second).Format("2006-01-02 15:04:05.000Z"))
	if err := app.Save(r); err != nil {
		return fmt.Errorf("example history: %w", err)
	}
	return nil
}

// prettyName turns "uptime-kuma" into "Uptime Kuma", as the apps list does for an app with no recorded name.
func prettyName(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' || r == '.' || r == ' ' })
	for i, w := range words {
		r, n := utf8.DecodeRuneInString(w)
		words[i] = string(unicode.ToUpper(r)) + w[n:]
	}
	return strings.Join(words, " ")
}
