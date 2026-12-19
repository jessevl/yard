// @file ipv6home_test.go
// @description Tests of the switch "Count this network's IPv6 addresses as home": on by default, saved and shown in the status, the prefixes are re-read at once, admins only.
package network

import (
	"context"
	"net/http"
	"testing"
)

func TestIPv6HomeSetting(t *testing.T) {
	e := newHomeEnv(t)
	if !e.svc.IPv6Home() || !e.networkStatus(t).IPv6Home {
		t.Fatal("not on by default")
	}
	refreshed := 0
	e.svc.SetHomeRefresh(func(context.Context) { refreshed++ })

	if rec := e.do("PUT", "/api/yard/network/ipv6-home", "", ipv6HomeBody{On: false}); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Errorf("without a token: %d", rec.Code)
	}
	if !e.svc.IPv6Home() {
		t.Fatal("a refused call changed the setting")
	}
	if rec := e.do("PUT", "/api/yard/network/ipv6-home", e.adminTok, ipv6HomeBody{On: false}); rec.Code != http.StatusOK {
		t.Fatalf("off: %d %s", rec.Code, rec.Body)
	}
	if e.svc.IPv6Home() || e.networkStatus(t).IPv6Home || refreshed != 1 || IPv6HomeSetting(e.svc.app) {
		t.Errorf("after off: setting %v, refreshed %d", e.svc.IPv6Home(), refreshed)
	}
	if rec := e.do("PUT", "/api/yard/network/ipv6-home", e.adminTok, ipv6HomeBody{On: true}); rec.Code != http.StatusOK {
		t.Fatalf("on: %d", rec.Code)
	}
	if !e.svc.IPv6Home() || !e.networkStatus(t).IPv6Home || refreshed != 2 {
		t.Errorf("after on: refreshed %d", refreshed)
	}
}
