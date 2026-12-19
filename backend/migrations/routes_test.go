// @file routes_test.go
// @description Migration test for the routes collection and the ACME settings fields.
package migrations_test

import (
	"testing"

	"yard/internal/testutil"
)

func TestRoutesCollection(t *testing.T) {
	app := testutil.NewApp(t)
	routes, err := app.FindCollectionByNameOrId("routes")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"host", "app", "target", "home", "tailnet", "public", "forwardAuth", "rateLimit", "checklist", "homeHttp"} {
		if routes.Fields.GetByName(name) == nil {
			t.Errorf("routes has no %q field", name)
		}
	}
	if routes.ListRule != nil || routes.ViewRule != nil || routes.CreateRule != nil || routes.UpdateRule != nil || routes.DeleteRule != nil {
		t.Error("routes has an API rule")
	}
	settings, err := app.FindCollectionByNameOrId("settings")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"acmeCA", "acmeEmail"} {
		if settings.Fields.GetByName(name) == nil {
			t.Errorf("settings has no %q field", name)
		}
	}
}

func TestHomeDomainSettings(t *testing.T) {
	app := testutil.NewApp(t)
	settings, err := app.FindCollectionByNameOrId("settings")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"homeDomain", "homeProvider", "homeCreds", "homeCertProd", "homeIP"} {
		if settings.Fields.GetByName(name) == nil {
			t.Errorf("settings has no %q field", name)
		}
	}
	if f := settings.Fields.GetByName("homeCreds"); f == nil || !f.GetHidden() {
		t.Error("homeCreds is not hidden")
	}
}

func TestLocalNamesOffSetting(t *testing.T) {
	app := testutil.NewApp(t)
	settings, err := app.FindCollectionByNameOrId("settings")
	if err != nil {
		t.Fatal(err)
	}
	if settings.Fields.GetByName("localNamesOff") == nil {
		t.Fatal("settings has no localNamesOff field")
	}
	rec, err := app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		t.Fatal(err)
	}
	if rec.GetBool("localNamesOff") {
		t.Error("local names are off by default")
	}
}
