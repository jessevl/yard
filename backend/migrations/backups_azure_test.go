// @file backups_azure_test.go
// @description Migration 067: the destinations collection can hold the kind "azure", and the other kinds are still there.
package migrations_test

import (
	"slices"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/testutil"
)

func TestDestinationsCanHoldAzure(t *testing.T) {
	app := testutil.NewApp(t)
	col, err := app.FindCollectionByNameOrId("destinations")
	if err != nil {
		t.Fatal(err)
	}
	f, ok := col.Fields.GetByName("kind").(*core.SelectField)
	if !ok {
		t.Fatal("no kind field")
	}
	for _, k := range []string{"local", "usb", "s3", "sftp", "azure"} {
		if !slices.Contains(f.Values, k) {
			t.Errorf("kind cannot hold %q: %v", k, f.Values)
		}
	}
}
