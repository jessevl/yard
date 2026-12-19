// @file moves_test.go
// @description Tests that migration 029 creates the moves collection with the fields internal/moves reads and writes.
package migrations_test

import (
	"slices"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/testutil"
)

func TestMovesCollection(t *testing.T) {
	app := testutil.NewApp(t)
	col, err := app.FindCollectionByNameOrId("moves")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"kind", "sources", "destination", "sourceDisk", "destDisk", "app", "folder", "options", "plan", "state", "phase", "progress", "report", "error", "unit", "actor", "started", "finished"} {
		if col.Fields.GetByName(f) == nil {
			t.Errorf("moves has no field %q", f)
		}
	}
	if col.ListRule != nil || col.ViewRule != nil || col.CreateRule != nil {
		t.Error("moves must have no public rules")
	}
	f, ok := col.Fields.GetByName("kind").(*core.SelectField)
	if !ok || !slices.Contains(f.Values, "app-state") {
		t.Errorf("kind cannot hold app-state: %+v", col.Fields.GetByName("kind"))
	}
}
