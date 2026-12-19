// @file migrations_test.go
// @description Runs every migration on a fresh app and checks the schema they leave behind.
package migrations_test

import (
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/testutil"
	"yard/migrations"
)

func TestUsersFields(t *testing.T) {
	app := testutil.NewApp(t)
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"role", "linuxName"} {
		if users.Fields.GetByName(name) == nil {
			t.Errorf("users has no %q field", name)
		}
	}
}

func TestSessionsCollection(t *testing.T) {
	app := testutil.NewApp(t)
	sessions, err := app.FindCollectionByNameOrId("sessions")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"user", "created", "lastSeen", "ip", "userAgent", "revoked", "expires"} {
		if sessions.Fields.GetByName(name) == nil {
			t.Errorf("sessions has no %q field", name)
		}
	}
	if rel, ok := sessions.Fields.GetByName("user").(*core.RelationField); !ok || !rel.CascadeDelete {
		t.Error("sessions.user must be a relation that cascades on delete")
	}
	// No API rules: nil means superusers only, so PocketBase's record API never serves sessions to a person.
	for name, rule := range map[string]*string{"list": sessions.ListRule, "view": sessions.ViewRule, "create": sessions.CreateRule, "update": sessions.UpdateRule, "delete": sessions.DeleteRule} {
		if rule != nil {
			t.Errorf("sessions %s rule is %q, want none", name, *rule)
		}
	}
}

func TestJobsCollection(t *testing.T) {
	app := testutil.NewApp(t)
	jobs, err := app.FindCollectionByNameOrId("jobs")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"kind", "resource", "status", "progress", "message", "logPath", "actor", "started", "finished", "error"} {
		if jobs.Fields.GetByName(name) == nil {
			t.Errorf("jobs has no %q field", name)
		}
	}
	// No API rules: jobs are read through Yard's own endpoints only.
	if jobs.ListRule != nil || jobs.ViewRule != nil || jobs.CreateRule != nil || jobs.UpdateRule != nil || jobs.DeleteRule != nil {
		t.Error("jobs has an API rule")
	}
}

func TestAlertsAndSettingsCollections(t *testing.T) {
	app := testutil.NewApp(t)
	for name, fields := range map[string][]string{
		"alert_rules": {"key", "enabled", "thresholds", "forSeconds"},
		"alerts":      {"rule", "key", "level", "title", "detail", "link", "opened", "resolved", "notified", "acked"},
		"settings": {"emailEnabled", "emailTo", "emailQuiet", "ntfyEnabled", "ntfyServer", "ntfyTopic", "ntfyToken", "ntfyQuiet", "notifyResolved",
			"smtpPassword", "webhookEnabled", "webhookUrl", "webhookSecret", "webhookQuiet", "wizard", "power"},
	} {
		col, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fields {
			if col.Fields.GetByName(f) == nil {
				t.Errorf("%s has no %q field", name, f)
			}
		}
		// No API rules: read and written through Yard's own endpoints only.
		if col.ListRule != nil || col.ViewRule != nil || col.CreateRule != nil || col.UpdateRule != nil || col.DeleteRule != nil {
			t.Errorf("%s has API rules", name)
		}
	}
	if n, _ := app.CountRecords("alert_rules"); n != 8 {
		t.Errorf("%d seeded alert rules, want 8", n)
	}
	if n, _ := app.CountRecords("settings"); n != 1 {
		t.Errorf("%d settings records, want 1", n)
	}
}

func TestEventsCollection(t *testing.T) {
	app := testutil.NewApp(t)
	events, err := app.FindCollectionByNameOrId("events")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"created", "updated", "kind", "level", "title", "detail", "link", "actor", "count", "key"} {
		if events.Fields.GetByName(name) == nil {
			t.Errorf("events has no %q field", name)
		}
	}
	// No API rules: the feed is read through Yard's own endpoint only.
	if events.ListRule != nil || events.ViewRule != nil || events.CreateRule != nil || events.UpdateRule != nil || events.DeleteRule != nil {
		t.Error("events has an API rule")
	}
}

func TestSettingsSecretsAreHidden(t *testing.T) {
	app := testutil.NewApp(t)
	col, err := app.FindCollectionByNameOrId("settings")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ntfyToken", "smtpPassword", "webhookSecret"} {
		if f := col.Fields.GetByName(name); f == nil || !f.GetHidden() {
			t.Errorf("settings %s is not a hidden field", name)
		}
	}
	rec, err := app.FindFirstRecordByFilter(col, "id != ''")
	if err != nil || rec.GetString("webhookQuiet") == "" || rec.GetString("webhookQuiet") == "null" {
		t.Fatalf("the webhook quiet time is not seeded: %v", err)
	}
}

func TestAppsCollection(t *testing.T) {
	app := testutil.NewApp(t)
	apps, err := app.FindCollectionByNameOrId("apps")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"name", "slug", "source", "state", "updatePolicy", "icon", "skippedUpdate", "iconGlyph", "iconHue", "webPort", "pinned", "project", "dir", "secrets", "lastJob"} {
		if apps.Fields.GetByName(name) == nil {
			t.Errorf("apps has no %q field", name)
		}
	}
	if f, ok := apps.Fields.GetByName("secrets").(*core.JSONField); !ok || !f.Hidden {
		t.Error("apps.secrets must be a hidden field")
	}
	if apps.ListRule != nil || apps.ViewRule != nil || apps.CreateRule != nil || apps.UpdateRule != nil || apps.DeleteRule != nil {
		t.Error("apps has API rules; only Yard's endpoints may serve it")
	}
	if !slugIsUnique(apps) {
		t.Error("apps.slug has no unique index")
	}
}

func slugIsUnique(c *core.Collection) bool {
	for _, idx := range c.Indexes {
		if strings.Contains(idx, "UNIQUE") && strings.Contains(idx, "slug") {
			return true
		}
	}
	return false
}

func TestUpdateCollections(t *testing.T) {
	app := testutil.NewApp(t)
	want := map[string][]string{
		"app_updates":  {"slug", "checkedAt", "available", "images", "error"},
		"app_versions": {"slug", "kind", "result", "from", "to", "restorePoint", "healthy", "createdBy", "jobId", "error", "started", "finished"},
	}
	for name, fields := range want {
		col, err := app.FindCollectionByNameOrId(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fields {
			if col.Fields.GetByName(f) == nil {
				t.Errorf("%s has no %q field", name, f)
			}
		}
		// No API rules: read through Yard's own endpoints only.
		if col.ListRule != nil || col.ViewRule != nil || col.CreateRule != nil || col.UpdateRule != nil || col.DeleteRule != nil {
			t.Errorf("%s has API rules", name)
		}
	}
}

func TestUpdatePolicyMovesToApps(t *testing.T) {
	app := testutil.NewApp(t)
	col, err := app.FindCollectionByNameOrId("app_updates")
	if err != nil {
		t.Fatal(err)
	}
	if col.Fields.GetByName("policy") != nil {
		t.Fatal("app_updates still has a policy field after the migrations")
	}
	// A database that ran 011 before 012: the field is back, with a policy set for one app that has a record.
	col.Fields.Add(&core.TextField{Name: "policy"})
	if err := app.Save(col); err != nil {
		t.Fatal(err)
	}
	apps, _ := app.FindCollectionByNameOrId("apps")
	for _, slug := range []string{"immich", "drift"} {
		r := core.NewRecord(apps)
		r.Set("name", slug)
		r.Set("slug", slug)
		r.Set("source", "compose")
		r.Set("state", "deployed")
		r.Set("project", slug)
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
		u := core.NewRecord(col)
		u.Set("slug", slug)
		u.Set("policy", map[string]string{"immich": "patch", "drift": "ask"}[slug])
		if err := app.Save(u); err != nil {
			t.Fatal(err)
		}
	}
	orphan := core.NewRecord(col)
	orphan.Set("slug", "unmanaged")
	orphan.Set("policy", "off")
	if err := app.Save(orphan); err != nil {
		t.Fatal(err)
	}
	if err := migrations.MovePolicyToApps(app); err != nil {
		t.Fatal(err)
	}
	for slug, want := range map[string]string{"immich": "patch", "drift": ""} {
		r, err := app.FindFirstRecordByData("apps", "slug", slug)
		if err != nil || r.GetString("updatePolicy") != want {
			t.Errorf("%s updatePolicy = %q (%v), want %q", slug, r.GetString("updatePolicy"), err, want)
		}
	}
	col, _ = app.FindCollectionByNameOrId("app_updates")
	if col.Fields.GetByName("policy") != nil {
		t.Error("the policy field is still there")
	}
	if err := migrations.MovePolicyToApps(app); err != nil {
		t.Errorf("second run: %v", err)
	}
}

func TestUsersPeopleFields(t *testing.T) {
	app := testutil.NewApp(t)
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"uid", "sshEnabled", "sshKeys", "sudo", "note", "externalChange", "pwFingerprint", "smbChanged", "smbPending", "adopted"} {
		if users.Fields.GetByName(name) == nil {
			t.Errorf("users has no %q field", name)
		}
	}
	// The baselines that detect outside changes are never served to clients.
	for _, name := range []string{"pwFingerprint", "smbChanged", "totpSecret"} {
		if !users.Fields.GetByName(name).GetHidden() {
			t.Errorf("users.%s must be hidden", name)
		}
	}
}

func TestDisksAndFoldersCollections(t *testing.T) {
	app := testutil.NewApp(t)
	disks, err := app.FindCollectionByNameOrId("disks")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"name", "serial", "model", "role", "mount", "fs", "uuid", "smartBaseline", "schedule", "ejected"} {
		if disks.Fields.GetByName(name) == nil {
			t.Errorf("disks has no %q field", name)
		}
	}
	folders, err := app.FindCollectionByNameOrId("folders")
	if err != nil {
		t.Fatal(err)
	}
	if rel, ok := folders.Fields.GetByName("disk").(*core.RelationField); !ok || rel.CollectionId != disks.Id {
		t.Error("folders.disk must relate to disks")
	}
	for _, name := range []string{"name", "path"} {
		if folders.Fields.GetByName(name) == nil {
			t.Errorf("folders has no %q field", name)
		}
	}
	if disks.ListRule != nil || folders.ListRule != nil {
		t.Error("disks and folders must have no API rules")
	}
}

func TestWizardIsFinishedOnlyOnABoxThatIsAlreadySetUp(t *testing.T) {
	app := testutil.NewApp(t)
	rec, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		t.Fatal(err)
	}
	// A fresh box has no account: the migration leaves the wizard open.
	if err := migrations.FinishWizardOnSetUpBox(app); err != nil {
		t.Fatal(err)
	}
	rec, _ = app.FindRecordById("settings", rec.Id)
	if rec.GetString("wizard") != "" && rec.GetString("wizard") != "null" {
		t.Fatalf("wizard on a fresh box = %s", rec.GetString("wizard"))
	}
	users, _ := app.FindCollectionByNameOrId("users")
	u := core.NewRecord(users)
	u.Set("linuxName", "jelle")
	u.Set("role", "admin")
	u.SetPassword("a long password for jelle")
	if err := app.Save(u); err != nil {
		t.Fatal(err)
	}
	if err := migrations.FinishWizardOnSetUpBox(app); err != nil {
		t.Fatal(err)
	}
	rec, _ = app.FindRecordById("settings", rec.Id)
	if got := rec.GetString("wizard"); !strings.Contains(got, `"finished":true`) {
		t.Fatalf("wizard on a box with an admin = %s", got)
	}
}

func TestPeopleAccountsFields(t *testing.T) {
	app := testutil.NewApp(t)
	users, err := app.FindCollectionByNameOrId("users")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"owner", "linuxUser", "login", "linuxPending", "sambaUser", "totpPending"} {
		if users.Fields.GetByName(name) == nil {
			t.Errorf("users has no %q field", name)
		}
	}
	role, _ := users.Fields.GetByName("role").(*core.SelectField)
	if role == nil || strings.Join(role.Values, ",") != "admin,member" {
		t.Errorf("role values = %v", role)
	}
	if users.AuthRule == nil || !strings.Contains(*users.AuthRule, "member") {
		t.Errorf("auth rule = %v", users.AuthRule)
	}
	// Per-app roles for the access matrix: created now, with no behaviour yet.
	pa, err := app.FindCollectionByNameOrId("person_apps")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"person", "app", "role"} {
		if pa.Fields.GetByName(name) == nil {
			t.Errorf("person_apps has no %q field", name)
		}
	}
	if rel, ok := pa.Fields.GetByName("person").(*core.RelationField); !ok || !rel.CascadeDelete {
		t.Error("person_apps.person must cascade on delete")
	}
	if pa.ListRule != nil || pa.ViewRule != nil || pa.CreateRule != nil || pa.UpdateRule != nil || pa.DeleteRule != nil {
		t.Error("person_apps has API rules; it is for Yard's endpoints only")
	}
}

func TestRecreateIntentsCollection(t *testing.T) {
	app := testutil.NewApp(t)
	c, err := app.FindCollectionByNameOrId("recreate_intents")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"slug", "project", "dir", "files", "op", "wasRunning", "actor", "before", "started"} {
		if c.Fields.GetByName(name) == nil {
			t.Errorf("recreate_intents has no %q field", name)
		}
	}
	if c.ListRule != nil || c.ViewRule != nil || c.CreateRule != nil {
		t.Error("recreate_intents must have no API rules")
	}
}
