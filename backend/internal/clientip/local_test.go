// @file local_test.go
// @description Table tests for the on-link IPv6 detection and for IsPublic with a dynamic prefix.
package clientip

import (
	"net"
	"net/netip"
	"strings"
	"testing"
)

func pf(s string) netip.Prefix { return netip.MustParsePrefix(s) }

func TestLocalPrefixes(t *testing.T) {
	up := net.FlagUp | net.FlagBroadcast
	cases := []struct {
		name string
		ifs  []Iface
		want string
	}{
		{"lan /64 masked", []Iface{{"enp3s0", up, []netip.Prefix{pf("2a02:1:1234:5600:aaaa::7/64")}, true}}, "2a02:1:1234:5600::/64"},
		{"down", []Iface{{"enp3s0", net.FlagBroadcast, []netip.Prefix{pf("2a02:1::7/64")}, true}}, ""},
		{"loopback", []Iface{{"lo", up | net.FlagLoopback, []netip.Prefix{pf("::1/128")}, true}}, ""},
		{"docker0", []Iface{{"docker0", up, []netip.Prefix{pf("2a02:1::7/64")}, true}}, ""},
		{"br-", []Iface{{"br-abc", up, []netip.Prefix{pf("2a02:1::7/64")}, true}}, ""},
		{"veth", []Iface{{"veth12", up, []netip.Prefix{pf("2a02:1::7/64")}, true}}, ""},
		{"tailscale", []Iface{{"tailscale0", up, []netip.Prefix{pf("2a02:1::7/64")}, true}}, ""},
		{"tun", []Iface{{"tun0", up, []netip.Prefix{pf("2a02:1::7/64")}, true}}, ""},
		{"wg", []Iface{{"wg0", up, []netip.Prefix{pf("2a02:1::7/64")}, true}}, ""},
		{"ula", []Iface{{"eth0", up, []netip.Prefix{pf("fd12:3456::7/64")}, true}}, ""},
		{"link-local", []Iface{{"eth0", up, []netip.Prefix{pf("fe80::1/64")}, true}}, ""},
		{"tailnet range", []Iface{{"eth0", up, []netip.Prefix{pf("fd7a:115c:a1e0::5/64")}, true}}, ""},
		{"ipv4", []Iface{{"eth0", up, []netip.Prefix{pf("192.168.1.5/24")}, true}}, ""},
		{"too short /32", []Iface{{"eth0", up, []netip.Prefix{pf("2a02:1::7/32")}, true}}, ""},
		{"too short /47", []Iface{{"eth0", up, []netip.Prefix{pf("2a02:1::7/47")}, true}}, ""},
		{"/48 ok", []Iface{{"eth0", up, []netip.Prefix{pf("2a02:1:2::7/48")}, true}}, "2a02:1:2::/48"},
		{"too long /128", []Iface{{"eth0", up, []netip.Prefix{pf("2a02:1::7/128")}, true}}, ""},
		{"too long /65", []Iface{{"eth0", up, []netip.Prefix{pf("2a02:1::7/65")}, true}}, ""},
		{"6to4 tunnel", []Iface{{"eth0", up, []netip.Prefix{pf("2002:1::7/64")}, true}}, ""},
		{"outside 2000::/3", []Iface{{"eth0", up, []netip.Prefix{pf("4000:1::7/64")}, true}}, ""},
		{"duplicate temp addresses", []Iface{{"eth0", up, []netip.Prefix{pf("2a02:1::7/64"), pf("2a02:1::99/64")}, true}}, "2a02:1::/64"},
		{"no default route on this interface", []Iface{{"eth0", up, []netip.Prefix{pf("2a02:1::7/64")}, false}}, ""},
		{"only the default-route interface counts", []Iface{{"eth1", up, []netip.Prefix{pf("2a02:2::1/64")}, false}, {"eth0", up, []netip.Prefix{pf("2a02:1::1/64")}, true}}, "2a02:1::/64"},
		{"two lans sorted", []Iface{{"eth1", up, []netip.Prefix{pf("2a02:2::1/64")}, true}, {"eth0", up, []netip.Prefix{pf("2a02:1::1/64")}, true}}, "2a02:1::/64,2a02:2::/64"},
	}
	for _, c := range cases {
		var got []string
		for _, p := range LocalPrefixes(c.ifs) {
			got = append(got, p.String())
		}
		if strings.Join(got, ",") != c.want {
			t.Errorf("%s: got %v want %q", c.name, got, c.want)
		}
	}
}

func TestIsPublicWithDynamicPrefix(t *testing.T) {
	t.Cleanup(func() { SetLocalPrefixes(nil) })
	if !IsPublic("2a02:1:1234:5600::5") {
		t.Fatal("public before any prefix is set")
	}
	if !SetLocalPrefixes([]netip.Prefix{pf("2a02:1:1234:5600::/64")}) {
		t.Fatal("a new set reports a change")
	}
	if SetLocalPrefixes([]netip.Prefix{pf("2a02:1:1234:5600::/64")}) {
		t.Fatal("the same set reports no change")
	}
	if IsPublic("2a02:1:1234:5600:1::9") {
		t.Error("an address in the prefix is home")
	}
	if !IsPublic("2a02:1:1234:5601::9") {
		t.Error("an address outside the prefix is public")
	}
	if got := Home(); got[len(got)-1] != "2a02:1:1234:5600::/64" || got[0] != HomeRanges[0] {
		t.Errorf("Home order: %v", got)
	}
}

func TestDefaultRouteIfaces(t *testing.T) {
	v4 := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"enp3s0\t00000000\t0101A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"enp3s0\t0001A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n" +
		"wlan0\t00000000\t0101A8C0\t0002\t0\t0\t600\t00000000\t0\t0\t0\n"
	zero := "00000000000000000000000000000000"
	v6 := zero + " 00 " + zero + " 00 fe80000000000000aaaaaaaaaaaaaaaa 00000064 00000001 00000000 00000003 eth9\n" +
		"2a021810123456000000000000000000 40 " + zero + " 00 " + zero + " 00000100 00000001 00000000 00000001 eth8\n" +
		zero + " 00 " + zero + " 00 " + zero + " ffffffff 00000001 00000000 00200200 lo\n"
	got := DefaultRouteIfaces(v4, v6)
	if !got["enp3s0"] || !got["eth9"] || len(got) != 2 {
		t.Errorf("DefaultRouteIfaces = %v, want enp3s0 and eth9 only (wlan0's route is not up, eth8's is not a default, lo's is a reject)", got)
	}
}
