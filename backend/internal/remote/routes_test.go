// @file routes_test.go
// @description Tests of the home domain's subnet route: the route is advertised next to the existing ones, never instead of them, and approval is read from the node's PrimaryRoutes or AllowedIPs.
package remote

import (
	"context"
	"net/netip"
	"reflect"
	"testing"

	"yard/internal/hostexec"
)

func TestAdvertiseRouteKeepsExistingRoutes(t *testing.T) {
	h := newHarness(t, osUbuntu)
	h.api.Set(APIStatus{BackendState: StateRunning, Self: &Peer{HostName: "orchard"}})
	h.api.SetPrefs(Prefs{AdvertiseRoutes: []string{"10.0.0.0/24", "0.0.0.0/0"}})
	cidr := netip.MustParsePrefix("192.168.1.5/32")
	h.exec.On(hostexec.Answer{}, "tailscale", "set", "--advertise-routes=10.0.0.0/24,0.0.0.0/0,192.168.1.5/32")
	if err := h.svc.AdvertiseRoute(context.Background(), "system", cidr); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range h.exec.Calls() {
		if c.Name == "tailscale" {
			got = c.Args
		}
	}
	want := []string{"set", "--advertise-routes=10.0.0.0/24,0.0.0.0/0,192.168.1.5/32"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("argv %v, want %v", got, want)
	}
	// Already advertised: nothing runs again.
	h.api.SetPrefs(Prefs{AdvertiseRoutes: []string{"192.168.1.5/32"}})
	before := len(h.exec.Calls())
	if err := h.svc.AdvertiseRoute(context.Background(), "system", cidr); err != nil || len(h.exec.Calls()) != before {
		t.Errorf("advertised twice: %v", err)
	}
}

func TestRouteState(t *testing.T) {
	h := newHarness(t, osUbuntu)
	cidr := netip.MustParsePrefix("192.168.1.5/32")
	ctx := context.Background()
	if st, err := h.svc.RouteState(ctx, cidr); err != nil || st.Running {
		t.Errorf("no daemon: %+v %v", st, err)
	}
	h.api.Set(APIStatus{BackendState: StateNeedsLogin})
	if st, _ := h.svc.RouteState(ctx, cidr); st.Running {
		t.Errorf("signed out counts as running: %+v", st)
	}
	h.api.Set(APIStatus{BackendState: StateRunning, Self: &Peer{}})
	h.api.SetPrefs(Prefs{AdvertiseRoutes: []string{"192.168.1.5/32"}})
	if st, _ := h.svc.RouteState(ctx, cidr); !st.Running || !st.Advertised || st.Approved {
		t.Errorf("waiting for approval: %+v", st)
	}
	h.api.Set(APIStatus{BackendState: StateRunning, Self: &Peer{PrimaryRoutes: []string{"192.168.1.5/32"}}})
	if st, _ := h.svc.RouteState(ctx, cidr); !st.Approved {
		t.Errorf("PrimaryRoutes: %+v", st)
	}
	h.api.Set(APIStatus{BackendState: StateRunning, Self: &Peer{AllowedIPs: []string{"100.64.0.1/32", "192.168.1.5/32"}}})
	if st, _ := h.svc.RouteState(ctx, cidr); !st.Approved {
		t.Errorf("AllowedIPs: %+v", st)
	}
}

func TestWithdrawRouteKeepsOtherRoutes(t *testing.T) {
	h := newHarness(t, osUbuntu)
	h.api.Set(APIStatus{BackendState: StateRunning, Self: &Peer{HostName: "orchard"}})
	h.api.SetPrefs(Prefs{AdvertiseRoutes: []string{"10.0.0.0/24", "192.168.1.5/32", "0.0.0.0/0"}})
	cidr := netip.MustParsePrefix("192.168.1.5/32")
	h.exec.On(hostexec.Answer{}, "tailscale", "set", "--advertise-routes=10.0.0.0/24,0.0.0.0/0")
	if err := h.svc.WithdrawRoute(context.Background(), "system", cidr); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range h.exec.Calls() {
		if c.Name == "tailscale" {
			got = c.Args
		}
	}
	if want := []string{"set", "--advertise-routes=10.0.0.0/24,0.0.0.0/0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("argv %v, want %v", got, want)
	}
	// Not advertised: nothing runs.
	h.api.SetPrefs(Prefs{AdvertiseRoutes: []string{"10.0.0.0/24"}})
	before := len(h.exec.Calls())
	if err := h.svc.WithdrawRoute(context.Background(), "system", cidr); err != nil || len(h.exec.Calls()) != before {
		t.Errorf("ran again: %v", err)
	}
}
