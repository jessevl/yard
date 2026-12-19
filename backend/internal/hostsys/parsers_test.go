// @file parsers_test.go
// @description Golden-file tests for the parsers of host data: journal JSON, netplan, NetworkManager, networkd, ifupdown, routes, resolv.conf, /proc/net sockets and locale.gen. Inputs are in testdata/ (transcribed in the formats of Ubuntu 24.04 and Debian 12); regenerate expected output with -update and review the diff.
package hostsys

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

func readTestdata(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// golden compares v, as indented JSON, with testdata/golden/<name>.json.
func golden(t *testing.T, name string, v any) {
	t.Helper()
	got, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	file := filepath.Join("testdata", "golden", name+".json")
	if *update {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if string(want) != string(got) {
		t.Fatalf("%s differs from golden:\n%s\nwant:\n%s", name, got, want)
	}
}

func TestGoldenJournal(t *testing.T) {
	entries := ParseJournal(readTestdata(t, "journal/docker.json"))
	golden(t, "journal", entries)
	// The corrupt line and the record without a cursor are skipped; the others are kept.
	if len(entries) != 5 {
		t.Fatalf("%d entries", len(entries))
	}
	// A binary MESSAGE keeps its readable part and replaces the invalid byte.
	if entries[3].Message != "panic �!" || entries[3].Level != "error" {
		t.Fatalf("entry %+v", entries[3])
	}
	if entries[2].Unit != "" || entries[2].Identifier != "kernel" || entries[2].Level != "warning" {
		t.Fatalf("kernel entry %+v", entries[2])
	}
}

func TestGoldenNetplan(t *testing.T) {
	dhcp, err := ParseNetplan(readTestdata(t, "net/netplan-dhcp.yaml"), "/etc/netplan/50-cloud-init.yaml")
	if err != nil {
		t.Fatal(err)
	}
	static, err := ParseNetplan(readTestdata(t, "net/netplan-static.yaml"), "/etc/netplan/01-static.yaml")
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "netplan", map[string]any{"dhcp": dhcp, "static": static})
	if _, ok := static["wlp2s0"]; ok {
		t.Fatal("a device matched by MAC address was tied to an interface name")
	}
	if static["enp3s0"].Method != "mixed" || static["eno1"].Method != "static" || dhcp["enp1s0"].Method != "dhcp" {
		t.Fatalf("methods %+v %+v", static, dhcp)
	}
	if _, err := ParseNetplan([]byte("network: [unclosed"), "x"); err == nil {
		t.Fatal("broken YAML accepted")
	}
}

func TestGoldenNetworkManagerNetworkdIfupdown(t *testing.T) {
	_, nm, ok := ParseNMConnection(readTestdata(t, "net/home.nmconnection"), "/etc/NetworkManager/system-connections/home.nmconnection")
	if !ok {
		t.Fatal("home.nmconnection not read")
	}
	wname, wifi, ok := ParseNMConnection(readTestdata(t, "net/wifi.nmconnection"), "wifi.nmconnection")
	if !ok || wname != "wlp2s0" {
		t.Fatalf("wifi %q %v", wname, ok)
	}
	if raw, _ := json.Marshal(wifi); string(raw) == "" || strings.Contains(string(raw), "correct-horse") {
		t.Fatal("a Wi-Fi password reached the parsed configuration")
	}
	nname, nd, ok := ParseNetworkd(readTestdata(t, "net/10-lan.network"), "/etc/systemd/network/10-lan.network")
	if !ok || nname != "enp5s0" {
		t.Fatalf("networkd %q %v", nname, ok)
	}
	ifs := ParseInterfaces(readTestdata(t, "net/interfaces"), "/etc/network/interfaces")
	golden(t, "netconf", map[string]any{"networkmanager": nm, "wifi": wifi, "networkd": nd, "ifupdown": ifs})
	if ifs["enp2s0"].Method != "static" || ifs["enp2s0"].Addresses[0] != "192.168.7.10/24" || ifs["enp3s0"].Method != "dhcp" {
		t.Fatalf("ifupdown %+v", ifs)
	}
	if _, _, ok := ParseNetworkd([]byte("[Match]\nName=en*\n[Network]\nDHCP=yes\n"), "g"); ok {
		t.Fatal("a glob match was tied to one interface")
	}
	if _, _, ok := ParseNMConnection([]byte("[connection]\nid=x\n"), "x"); ok {
		t.Fatal("a connection without an interface name was used")
	}
}

func TestGoldenRoutesAndDNS(t *testing.T) {
	routes := ParseDefaultRoutes(readTestdata(t, "net/proc-route"), readTestdata(t, "net/proc-ipv6_route"))
	golden(t, "routes", routes)
	if len(routes) != 3 || routes[0].Gateway != "192.168.1.1" || routes[0].Interface != "eno1" || routes[2].Family != "ipv4" {
		t.Fatalf("routes %+v", routes)
	}
	if routes[1].Family != "ipv6" || routes[1].Gateway != "fe80::211:22ff:fe33:4455" {
		t.Fatalf("ipv6 route %+v", routes[1])
	}
	dns := ParseResolvConf([]byte("# comment\nnameserver 127.0.0.53\noptions edns0 trust-ad\nsearch lan\nnameserver fe80::1%eno1\nnameserver bogus\n"))
	if len(dns) != 2 || dns[0] != "127.0.0.53" {
		t.Fatalf("dns %v", dns)
	}
}

func TestGoldenProcNet(t *testing.T) {
	all := map[string][]Socket{}
	for _, p := range []string{"tcp", "tcp6", "udp"} {
		socks, err := ParseProcNet(readTestdata(t, "net/proc-"+p), p)
		if err != nil {
			t.Fatal(err)
		}
		all[p] = socks
	}
	golden(t, "procnet", all)
	// tcp: the established connection (state 01) is not a listener.
	if len(all["tcp"]) != 4 || all["tcp"][1].Address != "127.0.0.1" || all["tcp"][1].Port != 5432 {
		t.Fatalf("tcp %+v", all["tcp"])
	}
	if all["tcp6"][1].Address != "::1" || all["tcp6"][1].Port != 8080 {
		t.Fatalf("tcp6 %+v", all["tcp6"])
	}
	if len(all["udp"]) != 2 || all["udp"][1].Address != "192.168.1.20" || all["udp"][1].Port != 137 {
		t.Fatalf("udp %+v", all["udp"])
	}
	if _, err := ParseProcNet([]byte("hdr\n 0: ZZZZ:0016 0:0 0A 0 0 0 0 0 1\n"), "tcp"); err == nil {
		t.Fatal("garbage accepted")
	}
}

func TestGoldenLocales(t *testing.T) {
	got := ParseLocaleGen(readTestdata(t, "locale/locale.gen"))
	golden(t, "locales", got)
	if len(got) != 3 || got[0] != "en_US.UTF-8" {
		t.Fatalf("locales %v", got)
	}
	if normalizeLocale("nl_NL.utf8") != "nl_NL.UTF-8" || normalizeLocale("C.utf8") != "C.UTF-8" || normalizeLocale("de_DE@euro") != "de_DE@euro" {
		t.Fatal("normalize")
	}
}
