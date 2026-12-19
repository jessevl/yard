// @file disks_use_test.go
// @description Migration test for disks.use: the field, and the backfill that gives every existing system or data disk both uses on a second run.
package migrations_test

import (
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/testutil"
)

func TestDisksUseBackfill(t *testing.T) {
	app := testutil.NewApp(t)
	col, err := app.FindCollectionByNameOrId("disks")
	if err != nil {
		t.Fatal(err)
	}
	f, ok := col.Fields.GetByName("use").(*core.SelectField)
	if !ok || f.MaxSelect != 2 || len(f.Values) != 2 {
		t.Fatalf("disks.use: %#v", col.Fields.GetByName("use"))
	}
	for i, role := range []string{"system", "data", "backup", "ignored"} {
		r := core.NewRecord(col)
		r.Set("serial", "S"+role)
		r.Set("role", role)
		if i == 1 {
			r.Set("use", []string{"files"}) // a decision already made must survive
		}
		if err := app.Save(r); err != nil {
			t.Fatal(err)
		}
	}
	// Run the migration again, as an upgrade of an install that has disks but no `use` would.
	var ran bool
	for _, mg := range core.AppMigrations.Items() {
		if strings.HasPrefix(mg.File, "027_disks_use") {
			ran = true
			if err := mg.Up(app); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !ran {
		t.Fatal("migration 027 is not registered")
	}
	want := map[string]string{"system": "apps,files", "data": "files", "backup": "", "ignored": ""}
	for role, w := range want {
		r, err := app.FindFirstRecordByData("disks", "serial", "S"+role)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(r.GetStringSlice("use"), ","); got != w {
			t.Errorf("%s: use = %q, want %q", role, got, w)
		}
	}
}
