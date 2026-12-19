// @file local.go
// @description The IPv6 prefixes on-link on the interface that carries the box's default route count as home: a browser at home that prefers IPv6 reaches Yard from a global address, and that address is as much "home" as 192.168.x.x. Detection is a pure function; the set is swapped atomically.
// Used by: clientip.go (IsPublic and the Home list), internal/server (the minute refresh), internal/network and internal/shares (the ranges they write).
//
// Why this is safe: traffic from an on-link prefix arrives over the LAN, and a spoofed source address cannot complete a TCP handshake.
// The mask is the address's own (typically /64); anything shorter than /48 or longer than /64 is refused, so a misread mask cannot open the world.
package clientip

import (
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

// Iface is one network interface as detection sees it.
type Iface struct {
	Name     string
	Flags    net.Flags
	Prefixes []netip.Prefix // the interface's addresses with their masks
	// DefaultRoute is true when the box's default route (IPv4 or IPv6) leaves through this interface. Only such an
	// interface is the home LAN: a second interface, or a segment shared with strangers that has no default route, is not.
	DefaultRoute bool
}

// skippedPrefixes are interface names that are virtual or not the home LAN.
var skippedPrefixes = []string{"docker", "br-", "veth", "virbr", "tailscale", "tun", "tap", "wg", "cni", "flannel", "cali", "zt", "vmnet", "vboxnet", "lxc", "podman"}

var (
	globalUnicast = netip.MustParsePrefix("2000::/3")
	// Tunnels and documentation space: never the home LAN.
	notLAN  = mustPrefixes([]string{"2002::/16", "2001::/32", "2001:db8::/32"})
	tailnet = mustPrefixes(TailnetRanges)
)

// LocalPrefixes returns (only for interfaces that carry a default route) the on-link global-unicast IPv6 prefixes of the given interfaces, masked, deduplicated and sorted.
func LocalPrefixes(ifs []Iface) []netip.Prefix {
	var out []netip.Prefix
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || skippedName(i.Name) || !i.DefaultRoute {
			continue
		}
		for _, p := range i.Prefixes {
			a := p.Addr().Unmap()
			if !a.Is6() || p.Addr().Is4In6() || p.Bits() < 48 || p.Bits() > 64 {
				continue
			}
			a = a.WithZone("")
			if !a.IsGlobalUnicast() || !globalUnicast.Contains(a) || a.IsPrivate() || a.IsLinkLocalUnicast() {
				continue
			}
			if containsAny(notLAN, a) || containsAny(tailnet, a) {
				continue
			}
			out = append(out, netip.PrefixFrom(a, p.Bits()).Masked())
		}
	}
	slices.SortFunc(out, func(a, b netip.Prefix) int { return strings.Compare(a.String(), b.String()) })
	return slices.Compact(out)
}

func skippedName(n string) bool {
	for _, p := range skippedPrefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

func containsAny(ps []netip.Prefix, a netip.Addr) bool {
	for _, p := range ps {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// SystemInterfaces reads the interfaces of the machine Yard runs on (the host's own, under network_mode host).
func SystemInterfaces() []Iface {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	defaults := DefaultRouteIfaces(readFile("/proc/net/route"), readFile("/proc/net/ipv6_route"))
	var out []Iface
	for _, i := range ifs {
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		f := Iface{Name: i.Name, Flags: i.Flags, DefaultRoute: defaults[i.Name]}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				ones, bits := n.Mask.Size()
				if ip, ok := netip.AddrFromSlice(n.IP); ok && bits > 0 {
					f.Prefixes = append(f.Prefixes, netip.PrefixFrom(ip, ones))
				}
			}
		}
		out = append(out, f)
	}
	return out
}

func readFile(p string) string {
	b, _ := os.ReadFile(p)
	return string(b)
}

// DefaultRouteIfaces names the interfaces that carry a default route, from the text of /proc/net/route (IPv4: a zero
// destination and a zero mask) and /proc/net/ipv6_route (a zero destination with prefix length 00 and a gateway
// flag, RTF_UP|RTF_GATEWAY). Pure: the caller reads the files.
func DefaultRouteIfaces(v4, v6 string) map[string]bool {
	out := map[string]bool{}
	for i, line := range strings.Split(v4, "\n") {
		f := strings.Fields(line)
		if i == 0 || len(f) < 8 { // header, then Iface Destination Gateway Flags RefCnt Use Metric Mask ...
			continue
		}
		flags, err := strconv.ParseUint(f[3], 16, 32)
		if err == nil && f[1] == "00000000" && f[7] == "00000000" && flags&0x1 != 0 {
			out[f[0]] = true
		}
	}
	for _, line := range strings.Split(v6, "\n") {
		f := strings.Fields(line) // dest destplen src srcplen nexthop metric refcnt use flags iface
		if len(f) < 10 {
			continue
		}
		flags, err := strconv.ParseUint(f[8], 16, 32)
		if err == nil && f[0] == "00000000000000000000000000000000" && f[1] == "00" && flags&0x1 != 0 && flags&0x200000 == 0 {
			out[f[9]] = true
		}
	}
	return out
}

var local atomic.Pointer[[]netip.Prefix]

// SetLocalPrefixes replaces the dynamic home prefixes. It reports whether the set changed.
func SetLocalPrefixes(ps []netip.Prefix) bool {
	next := slices.Clone(ps)
	slices.SortFunc(next, func(a, b netip.Prefix) int { return strings.Compare(a.String(), b.String()) })
	next = slices.Compact(next)
	old := local.Load()
	if old == nil && len(next) == 0 {
		return false
	}
	if old != nil && slices.Equal(*old, next) {
		return false
	}
	local.Store(&next)
	return true
}

// LocalList is the current dynamic prefixes as strings, sorted.
func LocalList() []string {
	p := local.Load()
	if p == nil {
		return nil
	}
	out := make([]string, 0, len(*p))
	for _, x := range *p {
		out = append(out, x.String())
	}
	return out
}

// Home is the full current home list for Caddy and Samba: the static ranges first, then the dynamic prefixes sorted.
func Home() []string {
	return append(slices.Clone(HomeRanges), LocalList()...)
}

// HomeAndTailnet is Home followed by the tailnet ranges.
func HomeAndTailnet() []string {
	return append(Home(), TailnetRanges...)
}
