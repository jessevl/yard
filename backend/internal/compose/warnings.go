// @file warnings.go
// @description Folders to create from bind mounts, and the warnings of "What Yard found": latest tags, privileged, host network and the yard.network label, the Docker socket, missing health checks, and port clashes with Yard, the host and other apps (a host-network app's web port included).
// Used by: analyze.go.
package compose

import (
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
)

// ReservedPorts are host ports Yard or the host itself uses; an app publishing one would break something.
var ReservedPorts = map[int]string{
	53:   "DNS on this machine",
	80:   "Yard's proxy (HTTP)",
	443:  "Yard's proxy (HTTPS)",
	445:  "file sharing (SMB)",
	7080: "Yard itself",
	7443: "Yard itself (setup and recovery)",
}

// systemPrefixes are host paths that belong to the system. A bind mount of one is deliberate (the Docker socket,
// /etc/localtime, /sys for monitoring) and Yard neither creates nor offers to create it.
var systemPrefixes = []string{"/etc", "/proc", "/sys", "/dev", "/run", "/var/run", "/var/lib/docker", "/usr", "/lib", "/bin", "/sbin", "/boot", "/root"}

const dockerSocket = "/var/run/docker.sock"

// addFolder records a bind mount's source, merging mounts of the same path.
func addFolder(folders map[string]*Folder, order *[]string, a *Analysis, v types.ServiceVolumeConfig, service, dir string, line int, opts Options) {
	src := v.Source
	if !path.IsAbs(src) {
		src = path.Join(dir, src)
	}
	src = path.Clean(src)
	if f, ok := folders[src]; ok {
		if !contains(f.Services, service) {
			f.Services = append(f.Services, service)
		}
		f.Targets = append(f.Targets, v.Target)
		f.ReadOnly = f.ReadOnly && v.ReadOnly
		return
	}
	f := &Folder{Path: src, Services: []string{service}, Targets: []string{v.Target}, ReadOnly: v.ReadOnly, Kind: folderKind(src, v.Target), Line: line}
	f.InApp = src == dir || strings.HasPrefix(src, dir+"/")
	if opts.Exists != nil {
		f.Exists = opts.Exists(src)
	}
	// Compose creates a missing bind source as a folder unless create_host_path is off; Yard does it up front so it can
	// choose where and report it. A file or system path is never created.
	createOK := v.Bind == nil || bool(v.Bind.CreateHostPath)
	f.Create = f.Kind == "folder" && !f.Exists && createOK
	folders[src] = f
	*order = append(*order, src)
}

// folderKind tells a folder from a single file or a system path by name: a source and a target that both have an
// extension (./config.yml:/app/config.yml) are files.
func folderKind(src, target string) string {
	if src == dockerSocket || strings.HasSuffix(src, ".sock") {
		return "system"
	}
	for _, p := range systemPrefixes {
		if src == p || strings.HasPrefix(src, p+"/") {
			return "system"
		}
	}
	if path.Ext(src) != "" && path.Ext(target) != "" {
		return "file"
	}
	return "folder"
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// warn adds the warnings for every service and port.
func warn(a *Analysis, proj *types.Project, d *doc, opts Options) {
	add := func(code, service string, line int, format string, args ...any) {
		a.Warnings = append(a.Warnings, Finding{Code: code, Service: service, Message: fmt.Sprintf(format, args...), Line: line})
	}
	for _, s := range a.Services {
		if s.Build {
			add("build", s.Name, d.keyLine("services", s.Name, "build"), "%s is built on this machine from its Dockerfile; Yard cannot check for updates to it.", s.Name)
		}
		if s.Image != "" && s.Tag == "latest" {
			add("latest-tag", s.Name, d.keyLine("services", s.Name, "image"), "%s uses the latest tag, so a redeploy can change its version without you asking. Pin a version.", s.Name)
		}
		if s.Privileged {
			add("privileged", s.Name, d.keyLine("services", s.Name, "privileged"), "%s runs privileged: it has full access to this machine.", s.Name)
		}
		if s.HostNetwork {
			add("host-network", s.Name, d.keyLine("services", s.Name, "network_mode"), "%s uses the host network: its ports are open on this machine and cannot be routed or renamed by Yard.", s.Name)
		}
		networkLabel(proj, d, s, add)
		if !s.Healthcheck && s.Role == RoleWeb && !s.Build {
			// Without a check, "up --wait" returns as soon as the container starts. The image may have its own, hence the wording.
			add("no-healthcheck", s.Name, d.keyLine("services", s.Name), "%s has no health check in this file, so Yard may report it ready before it is (the image can have its own).", s.Name)
		}
	}
	for _, s := range a.Services {
		name := s.Name
		for i, v := range proj.Services[name].Volumes {
			if v.Type == types.VolumeTypeBind && (v.Source == dockerSocket || strings.HasPrefix(v.Source, "/run/docker.sock")) {
				add("docker-socket", name, d.line("services", name, "volumes", strconv.Itoa(i)), "%s mounts the Docker socket: it can control every container and, through them, this machine.", name)
			}
		}
	}

	seen := map[int]string{}
	for _, p := range a.Ports {
		if p.Published == 0 || p.Proto == "" {
			continue
		}
		who := ReservedPorts[p.Published]
		switch {
		case who != "":
			add("port-reserved", p.Service, p.Line, "%s publishes port %d, which %s uses.", p.Service, p.Published, who)
		case opts.UsedPorts[p.Published] != "":
			add("port-in-use", p.Service, p.Line, "%s publishes port %d, which %s already uses.", p.Service, p.Published, opts.UsedPorts[p.Published])
		}
		key := p.Published*10 + protoDigit(p.Proto)
		if other, dup := seen[key]; dup && other != "" {
			if other == p.Service {
				add("port-duplicate", p.Service, p.Line, "%s publishes port %d more than once.", p.Service, p.Published)
			} else {
				add("port-duplicate", p.Service, p.Line, "Port %d is published by both %s and %s.", p.Published, other, p.Service)
			}
		}
		seen[key] = p.Service
	}
	hostWebPort(a, d, opts, add)
}

// networkLabel checks yard.network against the service: "host" is the only value, and it must come with
// network_mode: host. The label documents intent; the host network itself is what network_mode sets.
func networkLabel(proj *types.Project, d *doc, s Service, add func(code, service string, line int, format string, args ...any)) {
	v, ok := proj.Services[s.Name].Labels[LabelNetwork]
	if !ok {
		return
	}
	line := d.keyLine("services", s.Name, "labels", LabelNetwork)
	if line == 0 {
		line = d.keyLine("services", s.Name, "labels")
	}
	switch {
	case v != NetworkHost:
		add("network-label", s.Name, line, "%s has %s: %q, but the only value Yard knows is host.", s.Name, LabelNetwork, v)
	case !s.HostNetwork:
		add("network-label", s.Name, line, "%s says %s: host but does not run on the host network. Add network_mode: host, or remove the label.", s.Name, LabelNetwork)
	}
}

// hostWebPort warns when the web port of a host-network service is one Yard, the host or another app already holds:
// the app listens on it directly, so nothing is published and the port warnings above never see it.
func hostWebPort(a *Analysis, d *doc, opts Options, add func(code, service string, line int, format string, args ...any)) {
	wp := a.WebPort
	if wp == nil || wp.Container <= 0 {
		return
	}
	if !slices.ContainsFunc(a.Services, func(s Service) bool { return s.Name == wp.Service && s.HostNetwork }) {
		return
	}
	// A port the file also publishes was checked with the ports above.
	if slices.ContainsFunc(a.Ports, func(p Port) bool { return p.Service == wp.Service && p.Published == wp.Container }) {
		return
	}
	line := d.keyLine("services", wp.Service, "network_mode")
	if who := ReservedPorts[wp.Container]; who != "" {
		add("port-reserved", wp.Service, line, "%s listens on port %d on this machine (host network), which %s uses.", wp.Service, wp.Container, who)
	} else if who := opts.UsedPorts[wp.Container]; who != "" {
		add("port-in-use", wp.Service, line, "%s listens on port %d on this machine (host network), which %s already uses.", wp.Service, wp.Container, who)
	}
}

func protoDigit(proto string) int {
	if proto == "udp" {
		return 1
	}
	return 0
}
