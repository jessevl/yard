// @file conf_test.go
// @description Golden-file and rejection tests for the yard.conf generator.
package shares

import (
	"flag"
	"net/netip"
	"os"
	"strings"
	"testing"

	"yard/internal/clientip"
)

var update = flag.Bool("update", false, "rewrite the golden files")

var homeHosts = []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fe80::/10", "fc00::/7", "100.64.0.0/10", "fd7a:115c:a1e0::/48"}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := "testdata/" + name
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.ReplaceAll(string(want), "\r\n", "\n") != string(got) {
		t.Errorf("%s differs from the generator output:\n%s", name, got)
	}
}

func TestGenerateGolden(t *testing.T) {
	out, err := Generate(ConfInput{
		Hosts:      homeHosts,
		Interfaces: []string{"enp3s0", "tailscale0"},
		Shares: []ConfShare{
			{Name: "Time Machine", Path: "/mnt/backup/TimeMachine", Browseable: true, TimeMachine: true, TMQuotaGB: 500, Write: []string{"alex"}},
			{Name: "Media", Path: "/mnt/data/Media", Browseable: true, RecycleDays: 30, Read: []string{"sam", "alex"}, Write: []string{"jelle"}},
			{Name: "Photos", Path: "/mnt/data/Photos", Browseable: false, Write: []string{"jelle", "sam"}},
			{Name: "Public", Path: "/mnt/data/Public", Browseable: true, Guests: true, Write: []string{"jelle"}},
			{Name: "Archive", Path: "/mnt/data/Archive"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "yard.conf.golden", out)
}

func TestGenerateNoShares(t *testing.T) {
	out, err := Generate(ConfInput{Hosts: homeHosts})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "empty.conf.golden", out)
}

func TestGenerateNeverOffersSMB1OrOpensEmptyAccess(t *testing.T) {
	out, err := Generate(ConfInput{Hosts: homeHosts, Shares: []ConfShare{{Name: "Nobody", Path: "/mnt/data/N"}}})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, "server min protocol = SMB2_10") || strings.Contains(s, "NT1") || strings.Contains(s, "SMB1") && !strings.Contains(s, "never offered") {
		t.Errorf("protocol settings:\n%s", s)
	}
	if strings.Contains(s, "valid users") || !strings.Contains(s, "available = no") {
		t.Errorf("a share with nobody must not be open:\n%s", s)
	}
	if strings.Contains(s, "guest ok = yes") || strings.Contains(s, "map to guest") {
		t.Errorf("guests are off by default:\n%s", s)
	}
}

func TestGenerateRejects(t *testing.T) {
	base := ConfShare{Name: "Media", Path: "/mnt/data/Media"}
	cases := map[string]func(s *ConfShare){
		"newline in name":       func(s *ConfShare) { s.Name = "a\n[global]" },
		"bracket in name":       func(s *ConfShare) { s.Name = "a]b" },
		"reserved name":         func(s *ConfShare) { s.Name = "Global" },
		"trailing space":        func(s *ConfShare) { s.Name = "Media " },
		"percent in path":       func(s *ConfShare) { s.Path = "/mnt/data/%U" },
		"dotdot in path":        func(s *ConfShare) { s.Path = "/mnt/data/../../etc" },
		"relative path":         func(s *ConfShare) { s.Path = "mnt/data" },
		"system path":           func(s *ConfShare) { s.Path = "/etc/samba" },
		"yard state":            func(s *ConfShare) { s.Path = "/srv/yard/pb_data" },
		"root":                  func(s *ConfShare) { s.Path = "/" },
		"user with space":       func(s *ConfShare) { s.Write = []string{"jelle sam"} },
		"user in both lists":    func(s *ConfShare) { s.Write = []string{"sam"}; s.Read = []string{"sam"} },
		"time machine + guests": func(s *ConfShare) { s.TimeMachine = true; s.Guests = true },
		"time machine + bin":    func(s *ConfShare) { s.TimeMachine = true; s.RecycleDays = 7 },
	}
	for name, mutate := range cases {
		s := base
		mutate(&s)
		if _, err := Generate(ConfInput{Shares: []ConfShare{s}}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Generate(ConfInput{Shares: []ConfShare{base, {Name: "MEDIA", Path: "/mnt/data/Other"}}}); err == nil {
		t.Error("two shares named alike accepted")
	}
	if _, err := Generate(ConfInput{Hosts: []string{"everyone"}}); err == nil {
		t.Error("bad range accepted")
	}
	if _, err := Generate(ConfInput{Interfaces: []string{"eth0 lo"}}); err == nil {
		t.Error("bad interface accepted")
	}
}

func TestUserMapFileAndInclude(t *testing.T) {
	entries := []UserMapEntry{{Unix: "yp-sam", Name: "sam"}, {Unix: "yp-anna", Name: "anna"}}
	got, err := GenerateUserMap(entries)
	if err != nil {
		t.Fatal(err)
	}
	want := Header + "\nyp-anna = anna\nyp-sam = sam\n"
	if string(got) != want {
		t.Errorf("map file:\n%s\nwant:\n%s", got, want)
	}
	conf, err := Generate(ConfInput{Hosts: homeHosts, UserMap: entries})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(conf), "\tusername map = /etc/samba/yard.usermap\n") {
		t.Errorf("yard.conf does not read the map:\n%s", conf)
	}
	plain, _ := Generate(ConfInput{Hosts: homeHosts})
	if strings.Contains(string(plain), "username map") {
		t.Error("a box without members reads a map file")
	}
	for _, bad := range []UserMapEntry{{Unix: "yp-a b", Name: "a"}, {Unix: "yp-a", Name: "a\nb"}, {Unix: "", Name: "a"}} {
		if _, err := GenerateUserMap([]UserMapEntry{bad}); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

func TestUserMapOfListsOnlyHiddenAccounts(t *testing.T) {
	views := []View{{Access: []AccessView{
		{LinuxName: "anna", SambaName: "yp-anna", Samba: "ok"},
		{LinuxName: "jelle", SambaName: "jelle", Samba: "ok"},
		{LinuxName: "kim", SambaName: "yp-kim", Samba: "pending"},
	}}, {Access: []AccessView{{LinuxName: "anna", SambaName: "yp-anna", Samba: "ok"}}}}
	got := userMapOf(views)
	if len(got) != 1 || got[0] != (UserMapEntry{Unix: "yp-anna", Name: "anna"}) {
		t.Errorf("map = %+v", got)
	}
}

func TestGenerateGoldenDynamicPrefix(t *testing.T) {
	hosts := append(append([]string{}, homeHosts[:8]...), "2a02:1:1234:5600::/64", "100.64.0.0/10", "fd7a:115c:a1e0::/48")
	out, err := Generate(ConfInput{Hosts: hosts, Interfaces: []string{"enp3s0"}, Shares: []ConfShare{
		{Name: "Media", Path: "/mnt/data/Media", Browseable: true, Read: []string{"sam"}, Write: []string{"jelle"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "dynamic-prefix.conf.golden", out)
}

func TestHomeHostsIncludeDynamicPrefix(t *testing.T) {
	clientip.SetLocalPrefixes([]netip.Prefix{netip.MustParsePrefix("2a02:1:1234:5600::/64")})
	t.Cleanup(func() { clientip.SetLocalPrefixes(nil) })
	if h := strings.Join(HomeHosts(), " "); !strings.Contains(h, "fc00::/7 2a02:1:1234:5600::/64 100.64.0.0/10") {
		t.Errorf("hosts: %s", h)
	}
}
