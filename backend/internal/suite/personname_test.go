package suite

import (
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// A person made through the API without a display name is still named for the apps, or the app answers 400.
func TestPersonNameFallsBackToLinuxName(t *testing.T) {
	c := core.NewBaseCollection("users")
	c.Fields.Add(&core.TextField{Name: "name"}, &core.TextField{Name: "linuxName"}, &core.TextField{Name: "email"})
	r := core.NewRecord(c)
	r.Set("linuxName", "mira")
	r.Set("email", "mira@example.com")
	if got := personBody(r, "member")["name"]; got != "mira" {
		t.Fatalf("name = %v, want the Linux name", got)
	}
	r.Set("name", " Mira K ")
	if got := personBody(r, "member")["name"]; got != "Mira K" {
		t.Fatalf("name = %v", got)
	}
}
