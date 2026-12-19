// @file ports.go
// @description Ports in use on the host and by whom: parses /proc/net/tcp, tcp6, udp and udp6, finds the process that owns each socket through /proc/<pid>/fd, and names the Docker container (and its app) when the process runs in one or the port is one a container publishes.
// Used by: hostsys.go routes.
//
// Read only. Yard runs as root in the host's PID namespace, so it can read every process's fd directory; a process that
// vanishes while it is scanned is skipped, and a socket whose owner is not found is listed without one rather than hidden.
package hostsys

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/docker"
)

// Socket is one listening TCP socket or bound UDP socket.
type Socket struct {
	Protocol string `json:"protocol"` // tcp, tcp6, udp, udp6
	Address  string `json:"address"`  // the local address; "0.0.0.0" or "::" means every interface
	Port     int    `json:"port"`
	Inode    uint64 `json:"-"`
}

// Listener is a socket and its owner.
type Listener struct {
	Socket
	// Public is true when the socket accepts connections from other machines (bound to every interface or a LAN address), false for loopback only.
	Public  bool   `json:"public"`
	PID     int    `json:"pid,omitempty"`
	Process string `json:"process,omitempty"`
	// Container and App name the Docker container (and its compose project) that owns the port, when there is one.
	Container string `json:"container,omitempty"`
	App       string `json:"app,omitempty"`
}

// ParseProcNet parses /proc/net/tcp, tcp6, udp or udp6. TCP keeps listening sockets (state 0A); UDP keeps unconnected ones.
func ParseProcNet(data []byte, protocol string) ([]Socket, error) {
	var out []Socket
	udp := strings.HasPrefix(protocol, "udp")
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Scan() // header
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 10 {
			continue
		}
		if (!udp && f[3] != "0A") || (udp && f[3] != "07") {
			continue
		}
		addr, port, err := parseHexAddr(f[1])
		if err != nil {
			return nil, fmt.Errorf("parse /proc/net/%s: %w", protocol, err)
		}
		inode, err := strconv.ParseUint(f[9], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse /proc/net/%s inode: %w", protocol, err)
		}
		out = append(out, Socket{Protocol: protocol, Address: addr, Port: port, Inode: inode})
	}
	return out, nil
}

// parseHexAddr reads "0100007F:1F90" (IPv4: the address is the kernel's little-endian word) or a 32-digit IPv6
// address (four little-endian words), then ":" and the port in hex.
func parseHexAddr(s string) (string, int, error) {
	host, hexPort, ok := strings.Cut(s, ":")
	if !ok {
		return "", 0, fmt.Errorf("bad address %q", s)
	}
	port, err := strconv.ParseUint(hexPort, 16, 16)
	if err != nil {
		return "", 0, fmt.Errorf("bad port in %q", s)
	}
	raw, err := hexBytes(host)
	if err != nil || (len(raw) != 4 && len(raw) != 16) {
		return "", 0, fmt.Errorf("bad address %q", s)
	}
	for i := 0; i+4 <= len(raw); i += 4 { // each 32-bit word is stored in host (little-endian) order
		raw[i], raw[i+1], raw[i+2], raw[i+3] = raw[i+3], raw[i+2], raw[i+1], raw[i]
	}
	return net.IP(raw).String(), int(port), nil
}

var socketLink = regexp.MustCompile(`^socket:\[(\d+)\]$`)

// owner is a process that holds a socket.
type owner struct {
	pid       int
	comm      string
	container string // full container ID from the cgroup, "" when none
}

// cgroupContainer matches the container ID in a cgroup path: docker-<id>.scope (systemd driver) or /docker/<id> (cgroupfs).
var cgroupContainer = regexp.MustCompile(`(?:docker-|/docker/)([0-9a-f]{64})`)

// SocketOwners maps socket inodes to the process holding them by scanning proc (the host's /proc).
func SocketOwners(proc fs.FS, wanted map[uint64]bool) map[uint64]owner {
	out := map[uint64]owner{}
	entries, err := fs.ReadDir(proc, ".")
	if err != nil {
		return out
	}
	for _, en := range entries {
		pid, err := strconv.Atoi(en.Name())
		if err != nil || !en.IsDir() {
			continue
		}
		fds, err := fs.ReadDir(proc, path.Join(en.Name(), "fd"))
		if err != nil {
			continue
		}
		var o *owner
		for _, fd := range fds {
			target, err := fs.ReadLink(proc, path.Join(en.Name(), "fd", fd.Name()))
			if err != nil {
				continue
			}
			m := socketLink.FindStringSubmatch(target)
			if m == nil {
				continue
			}
			inode, _ := strconv.ParseUint(m[1], 10, 64)
			if !wanted[inode] {
				continue
			}
			if o == nil {
				o = &owner{pid: pid, comm: trimFile(proc, path.Join(en.Name(), "comm"))}
				if cg := cgroupContainer.FindStringSubmatch(string(readOr(proc, path.Join(en.Name(), "cgroup")))); cg != nil {
					o.container = cg[1]
				}
			}
			if _, taken := out[inode]; !taken {
				out[inode] = *o
			}
		}
	}
	return out
}

// isPublic reports whether a socket bound to address accepts connections from other machines.
func isPublic(address string) bool {
	ip := net.ParseIP(address)
	return ip == nil || !ip.IsLoopback()
}

func (s *Service) getPorts(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ls, err := s.ports(e.Request.Context())
	if err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, ls)
}

func (s *Service) ports(ctx context.Context) ([]Listener, error) {
	var socks []Socket
	for _, p := range []string{"tcp", "tcp6", "udp", "udp6"} {
		raw, err := fs.ReadFile(s.opts.Proc, "net/"+p)
		if err != nil {
			continue // IPv6 may be off
		}
		ss, err := ParseProcNet(raw, p)
		if err != nil {
			return nil, err
		}
		socks = append(socks, ss...)
	}
	wanted := map[uint64]bool{}
	for _, k := range socks {
		wanted[k.Inode] = true
	}
	owners := SocketOwners(s.opts.Proc, wanted)

	byID := map[string]docker.Container{}
	var published []docker.Container
	if s.opts.Docker != nil {
		if cs, err := s.opts.Docker.Containers(ctx); err == nil {
			for _, c := range cs {
				byID[c.ID] = c
				if c.State == "running" {
					published = append(published, c)
				}
			}
		}
	}
	out := make([]Listener, 0, len(socks))
	for _, k := range socks {
		l := Listener{Socket: k, Public: isPublic(k.Address)}
		if o, ok := owners[k.Inode]; ok {
			l.PID, l.Process = o.pid, o.comm
			if c, ok := byID[o.container]; ok {
				l.Container, l.App = c.Name(), c.Labels[docker.LabelProject]
			}
		}
		if l.Container == "" && (l.Process == "" || l.Process == "docker-proxy") {
			// Host-network containers have the process in their cgroup (matched above); a published port on the bridge is
			// held by docker-proxy, which is in no container's cgroup, so match it by the port the container publishes.
			if c, ok := publishedBy(published, k); ok {
				l.Container, l.App = c.Name(), c.Labels[docker.LabelProject]
			}
		}
		out = append(out, l)
	}
	slices.SortFunc(out, func(a, b Listener) int {
		if a.Port != b.Port {
			return a.Port - b.Port
		}
		return strings.Compare(a.Protocol, b.Protocol)
	})
	return out, nil
}

func publishedBy(cs []docker.Container, k Socket) (docker.Container, bool) {
	proto := strings.TrimSuffix(k.Protocol, "6")
	for _, c := range cs {
		for _, p := range c.Ports {
			if int(p.PublicPort) == k.Port && p.Type == proto {
				return c, true
			}
		}
	}
	return docker.Container{}, false
}
