// @file alert_rule_app_waiting_test.go
// @description Migration test for the "app_waiting" alert rule: one enabled row without thresholds, still one after the migrations run again, and an edit survives.
package migrations_test

import (
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/testutil"
)

func TestAppWaitingAlertRuleIsSeededOnce(t *testing.T) {
	app := testutil.NewApp(t)
	rule, err := app.FindFirstRecordByFilter("alert_rules", "key = 'app_waiting'")
	if err != nil || !rule.GetBool("enabled") || rule.GetInt("forSeconds") != 0 {
		t.Fatalf("app_waiting alert rule: %v", err)
	}
	rule.Set("enabled", false)
	if err := app.Save(rule); err != nil {
		t.Fatal(err)
	}
	// Forget that 028 ran, then run the migrations again.
	if _, err := app.DB().NewQuery("DELETE FROM _migrations WHERE file = '028_alert_rule_app_waiting.go'").Execute(); err != nil {
		t.Fatal(err)
	}
	runner := core.NewMigrationsRunner(app, core.AppMigrations)
	if _, err := runner.Up(); err != nil {
		t.Fatal(err)
	}
	recs, err := app.FindAllRecords("alert_rules", nil)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range recs {
		if r.GetString("key") == "app_waiting" {
			n++
			if r.GetBool("enabled") {
				t.Error("the second run overwrote the person's edit")
			}
		}
	}
	if n != 1 {
		t.Errorf("%d app_waiting rows, want 1", n)
	}
}
