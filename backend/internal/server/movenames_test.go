// @file movenames_test.go
// @description The name a move uses for an app: the catalogue's for a Yard app, the deployed one otherwise.
package server

import "testing"

func TestSuiteNameUsesTheCatalogueForYardApps(t *testing.T) {
	cases := []struct{ slug, deployed, want string }{
		{"lighthouse", "lighthouse", "Lighthouse"},
		{"drift", "my drift", "Drift"},
		{"wiki", "Family wiki", "Family wiki"},
	}
	for _, c := range cases {
		if got := suiteName(c.slug, c.deployed); got != c.want {
			t.Errorf("suiteName(%q, %q) = %q, want %q", c.slug, c.deployed, got, c.want)
		}
	}
}
