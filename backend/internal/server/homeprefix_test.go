// @file homeprefix_test.go
// @description A changed prefix re-applies the proxy and Samba once; an unchanged one does not.
package server

import (
	"context"
	"net/netip"
	"testing"

	"yard/internal/clientip"
)

func TestHomePrefixChangeReapplies(t *testing.T) {
	t.Cleanup(func() { clientip.SetLocalPrefixes(nil) })
	cur := []netip.Prefix{netip.MustParsePrefix("2a02:1::/64")}
	applied, logged := 0, 0
	w := homePrefixWatcher{
		read:    func() []netip.Prefix { return cur },
		reapply: func(context.Context) { applied++ },
		logf:    func([]string) { logged++ },
	}
	ctx := context.Background()
	if !w.refresh(ctx) || applied != 1 || logged != 1 {
		t.Fatalf("first read: applied=%d logged=%d", applied, logged)
	}
	if w.refresh(ctx) || applied != 1 || logged != 1 {
		t.Fatalf("unchanged: applied=%d logged=%d", applied, logged)
	}
	cur = []netip.Prefix{netip.MustParsePrefix("2a02:2::/64")}
	if !w.refresh(ctx) || applied != 2 || logged != 2 {
		t.Fatalf("changed: applied=%d logged=%d", applied, logged)
	}
	if clientip.IsPublic("2a02:2::5") || !clientip.IsPublic("2a02:1::5") {
		t.Error("clientip follows the new prefix")
	}
	cur = nil
	w.refresh(ctx)
	if applied != 3 || !clientip.IsPublic("2a02:2::5") {
		t.Error("a lost prefix is public again")
	}
}
