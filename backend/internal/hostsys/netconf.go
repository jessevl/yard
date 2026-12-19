// @file netconf.go
// @description Reads how the host configures each network interface, read only: netplan, NetworkManager keyfiles, systemd-networkd and ifupdown. Pure parsers over file contents, so golden files cover them.
// Used by: netinfo.go.
//
// Yard changes none of this in v1. The parsers pull only addressing facts (DHCP or static, addresses, gateway, DNS):
// NetworkManager keyfiles also hold Wi-Fi passwords, which are never read into any structure.
package hostsys

import (
	"bufio"
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// IfaceConfig is how the host configures one interface.
type IfaceConfig struct {
	// Source is netplan, networkmanager, networkd or ifupdown.
	Source string `json:"source"`
	// Method is dhcp, static, mixed (DHCP plus fixed addresses) or unknown.
	Method    string   `json:"method"`
	File      string   `json:"file"`
	Addresses []string `json:"addresses"`
	Gateway   string   `json:"gateway,omitempty"`
	DNS       []string `json:"dns"`
}

func method(dhcp, static bool) string {
	switch {
	case dhcp && static:
		return "mixed"
	case dhcp:
		return "dhcp"
	case static:
		return "static"
	}
	return "unknown"
}

type netplanDoc struct {
	Network struct {
		Ethernets map[string]netplanIface `yaml:"ethernets"`
		Wifis     map[string]netplanIface `yaml:"wifis"`
		Bridges   map[string]netplanIface `yaml:"bridges"`
		Bonds     map[string]netplanIface `yaml:"bonds"`
		Vlans     map[string]netplanIface `yaml:"vlans"`
	} `yaml:"network"`
}

type netplanIface struct {
	DHCP4     bool   `yaml:"dhcp4"`
	DHCP6     bool   `yaml:"dhcp6"`
	Addresses []any  `yaml:"addresses"`
	Gateway4  string `yaml:"gateway4"`
	Gateway6  string `yaml:"gateway6"`
	Routes    []struct {
		To  string `yaml:"to"`
		Via string `yaml:"via"`
	} `yaml:"routes"`
	Nameservers struct {
		Addresses []string `yaml:"addresses"`
	} `yaml:"nameservers"`
	Match *struct{} `yaml:"match"`
}

// ParseNetplan returns the interfaces a netplan file configures by name. Devices matched by properties instead of a
// name (`match:`) are skipped: they cannot be tied to an interface here.
func ParseNetplan(data []byte, file string) (map[string]IfaceConfig, error) {
	var doc netplanDoc
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("netplan %s: %w", file, err)
	}
	out := map[string]IfaceConfig{}
	for _, group := range []map[string]netplanIface{doc.Network.Ethernets, doc.Network.Wifis, doc.Network.Bridges, doc.Network.Bonds, doc.Network.Vlans} {
		for name, n := range group {
			if n.Match != nil {
				continue
			}
			c := IfaceConfig{Source: "netplan", File: file, Addresses: []string{}, DNS: slices.Clone(n.Nameservers.Addresses), Gateway: firstNonEmpty(n.Gateway4, n.Gateway6)}
			for _, a := range n.Addresses {
				switch v := a.(type) {
				case string:
					c.Addresses = append(c.Addresses, v)
				case map[string]any: // "- 10.0.0.2/24: {lifetime: 0}"
					for k := range v {
						c.Addresses = append(c.Addresses, k)
					}
				}
			}
			for _, r := range n.Routes {
				if (r.To == "default" || r.To == "0.0.0.0/0" || r.To == "::/0") && c.Gateway == "" {
					c.Gateway = r.Via
				}
			}
			if c.DNS == nil {
				c.DNS = []string{}
			}
			slices.Sort(c.Addresses)
			c.Method = method(n.DHCP4 || n.DHCP6, len(c.Addresses) > 0)
			out[name] = c
		}
	}
	return out, nil
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// ini is a parsed key file: section -> key -> values in order. Comments (# and ;) and blank lines are dropped.
type ini map[string]map[string][]string

func parseINI(data []byte) ini {
	out := ini{}
	section := ""
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' && line[len(line)-1] == ']' {
			section = line[1 : len(line)-1]
			if out[section] == nil {
				out[section] = map[string][]string{}
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || section == "" {
			continue
		}
		out[section][strings.TrimSpace(k)] = append(out[section][strings.TrimSpace(k)], strings.TrimSpace(v))
	}
	return out
}

func (i ini) get(section, key string) string {
	if v := i[section][key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// ParseNMConnection reads one NetworkManager keyfile. Only the interface name and the [ipv4] addressing are read;
// connections without an interface-name (matched by type or id) are skipped.
func ParseNMConnection(data []byte, file string) (name string, cfg IfaceConfig, ok bool) {
	f := parseINI(data)
	name = f.get("connection", "interface-name")
	if name == "" {
		return "", IfaceConfig{}, false
	}
	cfg = IfaceConfig{Source: "networkmanager", File: file, Addresses: []string{}, DNS: []string{}}
	for key, vals := range f["ipv4"] {
		if !strings.HasPrefix(key, "address") && key != "addresses" {
			continue
		}
		for _, v := range vals {
			addr, gw, _ := strings.Cut(v, ",") // "10.0.0.2/24,10.0.0.1"
			cfg.Addresses = append(cfg.Addresses, strings.TrimSpace(addr))
			if gw = strings.TrimSpace(gw); gw != "" && cfg.Gateway == "" {
				cfg.Gateway = gw
			}
		}
	}
	slices.Sort(cfg.Addresses)
	if gw := f.get("ipv4", "gateway"); gw != "" {
		cfg.Gateway = gw
	}
	for dns := range strings.SplitSeq(f.get("ipv4", "dns"), ";") {
		if dns = strings.TrimSpace(dns); dns != "" {
			cfg.DNS = append(cfg.DNS, dns)
		}
	}
	switch f.get("ipv4", "method") {
	case "auto":
		cfg.Method = method(true, len(cfg.Addresses) > 0)
	case "manual":
		cfg.Method = "static"
	default:
		cfg.Method = method(false, len(cfg.Addresses) > 0)
	}
	return name, cfg, true
}

// ParseNetworkd reads one systemd-networkd .network file. It is tied to an interface only when [Match] names exactly
// one (no globs).
func ParseNetworkd(data []byte, file string) (name string, cfg IfaceConfig, ok bool) {
	f := parseINI(data)
	name = f.get("Match", "Name")
	if name == "" || strings.ContainsAny(name, "*?[ ") {
		return "", IfaceConfig{}, false
	}
	cfg = IfaceConfig{Source: "networkd", File: file, Addresses: []string{}, DNS: []string{}, Gateway: f.get("Network", "Gateway")}
	cfg.Addresses = append(cfg.Addresses, f["Network"]["Address"]...)
	cfg.Addresses = append(cfg.Addresses, f["Address"]["Address"]...)
	slices.Sort(cfg.Addresses)
	for _, v := range f["Network"]["DNS"] {
		cfg.DNS = append(cfg.DNS, strings.Fields(v)...)
	}
	if cfg.Gateway == "" {
		cfg.Gateway = f.get("Route", "Gateway")
	}
	dhcp := false
	switch strings.ToLower(f.get("Network", "DHCP")) {
	case "yes", "true", "ipv4", "ipv6", "both":
		dhcp = true
	}
	cfg.Method = method(dhcp, len(cfg.Addresses) > 0)
	return name, cfg, true
}

// ParseInterfaces reads an ifupdown /etc/network/interfaces file (a `source` line is the caller's business). IPv4
// stanzas win over IPv6 for the method.
func ParseInterfaces(data []byte, file string) map[string]IfaceConfig {
	out := map[string]IfaceConfig{}
	var cur string
	var curV4 bool
	var netmask string
	flush := func() {
		if cur == "" || netmask == "" {
			return
		}
		c := out[cur]
		for i, a := range c.Addresses {
			if !strings.Contains(a, "/") {
				c.Addresses[i] = a + "/" + maskBits(netmask)
			}
		}
		out[cur] = c
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if f[0] == "iface" && len(f) >= 4 {
			flush()
			netmask = ""
			cur, curV4 = f[1], f[2] == "inet"
			c, seen := out[cur]
			if !seen || curV4 {
				if !seen {
					c = IfaceConfig{Source: "ifupdown", File: file, Addresses: []string{}, DNS: []string{}}
				}
				switch f[3] {
				case "dhcp":
					c.Method = "dhcp"
				case "static":
					c.Method = "static"
				case "manual", "loopback":
					if c.Method == "" {
						c.Method = "unknown"
					}
				}
			}
			out[cur] = c
			continue
		}
		if f[0] == "auto" || f[0] == "allow-hotplug" || f[0] == "source" || f[0] == "source-directory" || f[0] == "mapping" {
			flush()
			cur, netmask = "", ""
			continue
		}
		if cur == "" || len(f) < 2 {
			continue
		}
		c := out[cur]
		switch f[0] {
		case "address":
			c.Addresses = append(c.Addresses, f[1])
		case "netmask":
			netmask = f[1]
		case "gateway":
			if c.Gateway == "" {
				c.Gateway = f[1]
			}
		case "dns-nameservers":
			c.DNS = append(c.DNS, f[1:]...)
		}
		out[cur] = c
	}
	flush()
	return out
}

// maskBits turns 255.255.255.0 into 24; anything else is kept as given.
func maskBits(mask string) string {
	var a, b, c, d int
	if _, err := fmt.Sscanf(mask, "%d.%d.%d.%d", &a, &b, &c, &d); err != nil {
		return mask
	}
	n := 0
	for _, o := range []int{a, b, c, d} {
		for ; o&0x80 != 0; o = (o << 1) & 0xff {
			n++
		}
	}
	return fmt.Sprint(n)
}

// ReadNetConfig reads every configuration source under the host's root. An interface found in several sources takes
// the first in this order: netplan (it generates the others), NetworkManager, systemd-networkd, ifupdown.
func ReadNetConfig(root fs.FS) map[string]IfaceConfig {
	out := map[string]IfaceConfig{}
	add := func(name string, c IfaceConfig) {
		if _, taken := out[name]; !taken {
			out[name] = c
		}
	}
	each := func(dir, suffix string, fn func(name string, data []byte)) {
		entries, err := fs.ReadDir(root, dir)
		if err != nil {
			return
		}
		for _, en := range entries {
			if en.IsDir() || !strings.HasSuffix(en.Name(), suffix) {
				continue
			}
			if data, err := fs.ReadFile(root, path.Join(dir, en.Name())); err == nil {
				fn(en.Name(), data)
			}
		}
	}
	each("etc/netplan", ".yaml", func(n string, data []byte) {
		cfgs, err := ParseNetplan(data, "/etc/netplan/"+n)
		if err != nil {
			return
		}
		for name, c := range cfgs {
			add(name, c)
		}
	})
	each("etc/NetworkManager/system-connections", ".nmconnection", func(n string, data []byte) {
		if name, c, ok := ParseNMConnection(data, "/etc/NetworkManager/system-connections/"+n); ok {
			add(name, c)
		}
	})
	each("etc/systemd/network", ".network", func(n string, data []byte) {
		if name, c, ok := ParseNetworkd(data, "/etc/systemd/network/"+n); ok {
			add(name, c)
		}
	})
	if data, err := fs.ReadFile(root, "etc/network/interfaces"); err == nil {
		for name, c := range ParseInterfaces(data, "/etc/network/interfaces") {
			if name != "lo" {
				add(name, c)
			}
		}
	}
	each("etc/network/interfaces.d", "", func(n string, data []byte) {
		for name, c := range ParseInterfaces(data, "/etc/network/interfaces.d/"+n) {
			add(name, c)
		}
	})
	return out
}
