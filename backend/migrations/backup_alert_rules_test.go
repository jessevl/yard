// @file backup_alert_rules_test.go
// @description Migration test for the backup alert rules: both are seeded once, on, and the missed rule waits six hours.
package migrations_test

import (
	"testing"

	"yard/internal/testutil"
)

func TestBackupAlertRulesAreSeeded(t *testing.T) {
	app := testutil.NewApp(t)
	for key, grace := range map[string]int{"backup_failed": 0, "backup_missed": 21600} {
		rule, err := app.FindFirstRecordByFilter("alert_rules", "key = {:k}", map[string]any{"k": key})
		if err != nil || !rule.GetBool("enabled") || rule.GetInt("forSeconds") != grace {
			t.Errorf("%s: %v", key, err)
		}
	}
}
