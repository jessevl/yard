// @file shares_test.go
// @description Migration test for the shares and share_access collections.
package migrations_test

import (
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/testutil"
)

func TestSharesCollections(t *testing.T) {
	app := testutil.NewApp(t)
	shares, err := app.FindCollectionByNameOrId("shares")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"name", "folder", "guests", "recycleDays", "browseable", "timeMachine", "tmQuotaGB"} {
		if shares.Fields.GetByName(name) == nil {
			t.Errorf("shares has no %q field", name)
		}
	}
	// 014 (folders) runs before 016, so a folder in use cannot be deleted from under its share.
	folders, err := app.FindCollectionByNameOrId("folders")
	if err != nil {
		t.Fatal(err)
	}
	if rel, ok := shares.Fields.GetByName("folder").(*core.RelationField); !ok || rel.CollectionId != folders.Id {
		t.Error("shares.folder must be a relation to folders")
	}
	access, err := app.FindCollectionByNameOrId("share_access")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"share", "user", "level"} {
		if access.Fields.GetByName(name) == nil {
			t.Errorf("share_access has no %q field", name)
		}
	}
	for _, c := range []*core.Collection{shares, access} {
		if c.ListRule != nil || c.ViewRule != nil || c.CreateRule != nil || c.UpdateRule != nil || c.DeleteRule != nil {
			t.Errorf("%s has an API rule", c.Name)
		}
	}
	if rel, ok := access.Fields.GetByName("user").(*core.RelationField); !ok || !rel.CascadeDelete {
		t.Error("share_access.user should cascade when a person is removed")
	}
}
