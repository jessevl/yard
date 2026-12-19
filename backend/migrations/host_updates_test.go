// @file host_updates_test.go
// @description Migration test for the host updates state record (defaults: automatic security updates on, no automatic restart, no schedule), the docker_updates collection and the host_updates alert rule.
package migrations_test

import (
	"testing"

	"yard/internal/testutil"
)

func TestHostUpdatesCollections(t *testing.T) {
	app := testutil.NewApp(t)
	state, err := app.FindCollectionByNameOrId("host_updates")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"checkedAt", "packages", "restartRequired", "autoRestart", "unattended", "installMode", "installTime", "scheduledAt", "restartPlan", "docker"} {
		if state.Fields.GetByName(name) == nil {
			t.Errorf("host_updates has no %q field", name)
		}
	}
	if n, _ := app.CountRecords("host_updates"); n != 1 {
		t.Fatalf("%d host_updates records, want the one seeded", n)
	}
	rec, err := app.FindFirstRecordByFilter("host_updates", "id != ''")
	if err != nil {
		t.Fatal(err)
	}
	if !rec.GetBool("unattended") || rec.GetBool("autoRestart") || rec.GetString("installMode") != "off" || rec.GetString("installTime") != "03:30" {
		t.Errorf("defaults: unattended %v autoRestart %v mode %q time %q", rec.GetBool("unattended"), rec.GetBool("autoRestart"), rec.GetString("installMode"), rec.GetString("installTime"))
	}
	docker, err := app.FindCollectionByNameOrId("docker_updates")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"status", "step", "apps", "results", "fromVersion", "toVersion", "error", "attempts"} {
		if docker.Fields.GetByName(name) == nil {
			t.Errorf("docker_updates has no %q field", name)
		}
	}
	for _, name := range []string{"host_updates", "docker_updates"} {
		col, _ := app.FindCollectionByNameOrId(name)
		if col.ListRule != nil || col.ViewRule != nil || col.CreateRule != nil || col.UpdateRule != nil || col.DeleteRule != nil {
			t.Errorf("%s has API rules", name)
		}
	}
	rule, err := app.FindFirstRecordByFilter("alert_rules", "key = 'host_updates'")
	if err != nil || !rule.GetBool("enabled") || rule.GetInt("forSeconds") != 86400 {
		t.Errorf("host_updates alert rule: %v", err)
	}
}
