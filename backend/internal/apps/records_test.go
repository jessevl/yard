// @file records_test.go
// @description Tests for the join of the apps collection with Docker: a recorded app is managed (also when adopted by link), keeps its recorded fields, and shows without containers while it deploys or after a failed deploy.
package apps

import (
	"context"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func addRecord(t *testing.T, h *harness, fields map[string]any) {
	t.Helper()
	col, err := h.srv.App.FindCollectionByNameOrId(recordsCollection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(col)
	r.Set("source", "compose")
	r.Set("state", "deployed")
	for k, v := range fields {
		r.Set(k, v)
	}
	if err := h.srv.App.Save(r); err != nil {
		t.Fatal(err)
	}
}

func TestAnAppAdoptedByLinkIsManaged(t *testing.T) {
	h := newHarness(t)
	addRecord(t, h, map[string]any{"slug": "portainer", "name": "Docker admin", "project": "portainer", "source": "adopted",
		"dir": "/opt/portainer", "pinned": true, "icon": "https://example.test/p.png", "webPort": 9443})
	var l List
	h.getJSON(t, "/api/yard/apps", &l)
	po := byslug(t, l, "portainer")
	if !po.Managed || po.Adoptable || po.Kind != "compose" || po.Source != "adopted" || po.Name != "Docker admin" || !po.Pinned ||
		po.Icon.Image != "https://example.test/p.png" || po.WebPort != 9443 || po.DeployState != "deployed" || po.WorkingDir != "/opt/portainer" {
		t.Errorf("portainer = %+v", po)
	}
	if want := (Counts{All: 10, Running: 8, Attention: 1, Stopped: 1, Unmanaged: 1}); l.Counts != want {
		t.Errorf("counts = %+v, want %+v", l.Counts, want)
	}
	if l.Apps[0].Name != "AdGuard Home" || !l.Apps[0].Managed || l.Apps[10].Name != "Watchtower" {
		t.Errorf("order = %s … %s", l.Apps[0].Name, l.Apps[10].Name)
	}
	// The detail view and the Docker pages agree.
	var one App
	h.getJSON(t, "/api/yard/apps/portainer", &one)
	if !one.Managed || len(one.Containers) != 1 {
		t.Errorf("detail = %+v", one)
	}
}

func TestARecordedAppKeepsItsRecordedFields(t *testing.T) {
	h := newHarness(t)
	addRecord(t, h, map[string]any{"slug": "drift", "name": "Drift Notes", "project": "drift", "source": "single", "pinned": true})
	a, err := h.svc.Get(context.Background(), "drift")
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Drift Notes" || a.Source != "single" || !a.Pinned || !a.Managed || len(a.Containers) != 2 || a.Icon.Initials != "DN" {
		t.Errorf("drift = %+v", a)
	}
	// Apps without a record are listed without its fields.
	if im, _ := h.svc.Get(context.Background(), "immich"); im.Source != "" || im.Pinned || im.DeployState != "" || !im.Managed {
		t.Errorf("immich = %+v", im)
	}
}

func TestARecordWithoutContainersStillAppears(t *testing.T) {
	h := newHarness(t)
	addRecord(t, h, map[string]any{"slug": "notes", "name": "Notes", "project": "notes", "state": "deploying"})
	addRecord(t, h, map[string]any{"slug": "broken", "name": "Broken", "project": "broken", "state": "failed"})
	addRecord(t, h, map[string]any{"slug": "idle", "name": "Idle", "project": "idle", "state": "deployed"})
	var l List
	h.getJSON(t, "/api/yard/apps", &l)
	for slug, want := range map[string]State{"notes": Deploying, "broken": Failed, "idle": Stopped} {
		a := byslug(t, l, slug)
		if a.State != want || !a.Managed || len(a.Containers) != 0 || a.Containers == nil || a.WorkingDir != "/srv/yard/apps/"+slug || a.Version != "" {
			t.Errorf("%s = %+v", slug, a)
		}
	}
	if byslug(t, l, "notes").DeployState != "deploying" {
		t.Error("deployState is the record's")
	}
	// Failed needs attention; all three count in All, containers add nothing.
	if l.Counts.All != 12 || l.Counts.Attention != 2 || l.Counts.Stopped != 2 || l.Totals.Containers != 17 {
		t.Errorf("counts = %+v totals %+v", l.Counts, l.Totals)
	}
	if _, err := h.svc.Get(context.Background(), "notes"); err != nil {
		t.Errorf("Get(notes) = %v", err)
	}
}

func TestRecordedWebPortIsLookedUpAmongPublishedPorts(t *testing.T) {
	cs := []Container{{Ports: []Port{{Private: 80, Public: 8080, Proto: "tcp"}, {Private: 3000, Proto: "tcp"}}}}
	if got := recordedWebPort(&record{webPort: 80}, cs); got != 8080 {
		t.Errorf("published = %d, want 8080", got)
	}
	if got := recordedWebPort(&record{webPort: 3000}, cs); got != 0 {
		t.Errorf("unpublished = %d, want 0 (the guess stands)", got)
	}
	if got := recordedWebPort(&record{}, cs); got != 0 {
		t.Errorf("none = %d", got)
	}
}

func addUpdateRow(t *testing.T, h *harness, slug string, available bool) {
	t.Helper()
	col, err := h.srv.App.FindCollectionByNameOrId(updatesCollection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(col)
	r.Set("slug", slug)
	r.Set("available", available)
	if err := h.srv.App.Save(r); err != nil {
		t.Fatal(err)
	}
}

func addJob(t *testing.T, h *harness, kind, resource, status string) {
	t.Helper()
	col, err := h.srv.App.FindCollectionByNameOrId(jobsCollection)
	if err != nil {
		t.Fatal(err)
	}
	r := core.NewRecord(col)
	r.Set("kind", kind)
	r.Set("resource", resource)
	r.Set("status", status)
	if err := h.srv.App.Save(r); err != nil {
		t.Fatal(err)
	}
}

func TestUpdatesAreCountedAndAnUpdateJobMarksTheApp(t *testing.T) {
	h := newHarness(t)
	addUpdateRow(t, h, "immich", true)
	addUpdateRow(t, h, "drift", false)
	addUpdateRow(t, h, "portainer", true) // unmanaged: not counted
	addJob(t, h, "app.update", "app:jellyfin", "running")
	addJob(t, h, "app.rollback", "app:vaultwarden", "queued")
	addJob(t, h, "app.update", "app:adguard", "succeeded") // finished: no longer holds the app
	addJob(t, h, "app.stop", "app:uptime-kuma", "running") // another kind of job
	var l List
	h.getJSON(t, "/api/yard/apps", &l)
	if l.Counts.Updates != 1 || !byslug(t, l, "immich").UpdateAvailable || byslug(t, l, "drift").UpdateAvailable || byslug(t, l, "portainer").UpdateAvailable {
		t.Errorf("updates = %d, immich %v", l.Counts.Updates, byslug(t, l, "immich").UpdateAvailable)
	}
	for slug, want := range map[string]State{"jellyfin": Updating, "vaultwarden": Updating, "adguard": Running, "uptime-kuma": Running} {
		if got := byslug(t, l, slug).State; got != want {
			t.Errorf("%s = %s, want %s", slug, got, want)
		}
	}
	// A crash still outranks the update.
	addJob(t, h, "app.update", "app:paperless", "running")
	if a, _ := h.svc.Get(context.Background(), "paperless"); a.State != Restarting {
		t.Errorf("paperless = %s, want restarting", a.State)
	}
}
