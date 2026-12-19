// @file docker.go
// @description The example box's Docker Engine: containers, inspect, images, volumes, networks and disk usage built from the catalog.
//
// Answers are rebuilt on every call from the catalog and the clock, so callers can change what they get back without
// affecting the box, and times ("Up 23 days") move with the clock.
package fakehost

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"yard/internal/docker"
)

// Docker implements docker.Engine for the example box.
type Docker struct {
	now    func() time.Time
	boot   time.Time // the box has been up 23 days when it is built
	start  time.Time // when the box was built; the paperless restart story is anchored here
	specs  []spec
	files  FileReader // where compose files are read from; nil leaves `compose up` to the example box's story
	mu     sync.Mutex // guards specs and execs: start, stop and remove change the box
	execs  execTable
	gone   map[string]bool  // images, volumes and networks removed or pruned: "image:<id>", "volume:<name>", "network:<name>"; guarded by mu
	cache  bool             // the build cache was cleared
	pulled map[string]bool  // image references pulled to their newer image (pull.go); guarded by mu
	images map[string]int64 // image reference → size in MiB for every image a container used here, so removing a container does not remove its image

	// StatsEvery, LogEvery and EventEvery pace the streams. Tests shorten them; zero values use the defaults.
	StatsEvery time.Duration // default 1 s, as the engine streams stats
	LogEvery   time.Duration // default 3 s between new log lines when following
	EventEvery time.Duration // default 45 s between live paperless events
}

var _ docker.Engine = (*Docker)(nil)

func newDocker(now func() time.Time) *Docker {
	t := now()
	d := &Docker{now: now, start: t, boot: t.Add(-23*24*time.Hour - 4*time.Hour), specs: catalog(), gone: map[string]bool{}}
	d.images = map[string]int64{}
	for _, s := range d.specs {
		if _, ok := d.images[s.image]; !ok {
			d.images[s.image] = 80 + int64(s.memMiB/2)
		}
	}
	return d
}

// hexID is a stable 64-character ID derived from a name, so IDs survive restarts of the dev server.
func hexID(kind, name string) string {
	sum := sha256.Sum256([]byte(kind + "\x00" + name))
	return hex.EncodeToString(sum[:])
}

func (d *Docker) find(id string) (spec, error) {
	id = strings.TrimPrefix(id, "/")
	for _, s := range d.list() {
		if s.name == id || hexID("container", s.name) == id || (len(id) >= 12 && strings.HasPrefix(hexID("container", s.name), id)) {
			return s, nil
		}
	}
	return spec{}, &docker.APIError{Status: http.StatusNotFound, Message: "No such container: " + id}
}

// Version implements docker.Engine.
func (d *Docker) Version(context.Context) (docker.Version, error) {
	return docker.Version{
		Version: dockerVersion, APIVersion: dockerAPI, MinAPIVersion: "1.24", GitCommit: "249d679", GoVersion: "go1.24.7",
		Os: "linux", Arch: "amd64", KernelVersion: hostKernel, BuildTime: "2025-09-03T20:57:32.000000000+00:00",
	}, nil
}

// Info implements docker.Engine.
func (d *Docker) Info(context.Context) (docker.Info, error) {
	info := docker.Info{
		ID: hexID("engine", hostName)[:36], Name: hostName, ServerVersion: dockerVersion, OperatingSystem: hostOS,
		OSType: "linux", OSVersion: "24.04", KernelVersion: hostKernel, Architecture: "x86_64", NCPU: hostCPUs,
		MemTotal: hostMemTotal, Containers: len(d.list()), Images: len(d.imageList()), Driver: "overlay2",
		DockerRootDir: "/var/lib/docker", CgroupDriver: "systemd", CgroupVersion: "2",
	}
	for _, s := range d.list() {
		if s.down() {
			info.ContainersStopped++
		} else {
			info.ContainersRunning++
		}
	}
	return info, nil
}

// labels are the labels compose puts on a container (plus yard.name where the example box names the app differently from
// its slug), or none for a standalone one.
func (s spec) labels() map[string]string {
	if s.project == "" {
		return map[string]string{"com.centurylinklabs.watchtower": "true"}
	}
	l := map[string]string{
		docker.LabelProject:          s.project,
		docker.LabelService:          s.service,
		docker.LabelWorkingDir:       s.workDir,
		docker.LabelConfigFiles:      s.workDir + "/compose.yml",
		docker.LabelNumber:           "1",
		docker.LabelOneoff:           "False",
		"com.docker.compose.version": composeVer,
	}
	if n := appNames[s.project]; n != "" {
		l["yard.name"] = n
	}
	for k, v := range s.extra {
		l[k] = v
	}
	return l
}

func (s spec) dockerMounts() []docker.Mount {
	var out []docker.Mount
	for _, m := range s.mounts {
		if strings.HasPrefix(m.src, "/") {
			ro := m.src == "/etc/localtime"
			out = append(out, docker.Mount{Type: "bind", Source: m.src, Destination: m.dst, RW: !ro, Propagation: "rprivate"})
			continue
		}
		out = append(out, docker.Mount{Type: "volume", Name: m.src, Source: "/var/lib/docker/volumes/" + m.src + "/_data",
			Destination: m.dst, Driver: "local", Mode: "z", RW: true})
	}
	return out
}

// endpoints are the container's network attachments; host-network containers have one with no address.
func (d *Docker) endpoints(s spec) map[string]docker.EndpointSettings {
	ep := docker.EndpointSettings{NetworkID: hexID("network", s.network)}
	if s.network != "host" && !s.down() {
		// A Compose project made here (Lighthouse and the rest) has a network of its own that the example list does not
		// name; it still gives its containers an address, so a route to one works.
		all := networks
		if !hasNetwork(s.network) {
			all = append(append(all[:0:0], all...), struct{ name, driver, subnet, project string }{s.network, "bridge", "172.31.0.0/16", ""})
		}
		for _, n := range all {
			if n.name != s.network {
				continue
			}
			idx := 2
			for _, o := range d.list() {
				if o.name == s.name {
					break
				}
				if o.network == s.network {
					idx++
				}
			}
			prefix := strings.TrimSuffix(n.subnet, "0.0/16")
			ep.Gateway, ep.IPAddress, ep.IPPrefixLen = prefix+"0.1", fmt.Sprintf("%s0.%d", prefix, idx), 16
			ep.EndpointID = hexID("endpoint", s.name)
			ep.MacAddress = "02:42:" + hexID("mac", s.name)[:2] + ":" + hexID("mac", s.name)[2:4] + ":00:" + fmt.Sprintf("%02x", idx)
		}
		if s.project != "" {
			ep.Aliases = []string{s.name, s.service}
			ep.DNSNames = []string{s.name, s.service}
		}
	}
	return map[string]docker.EndpointSettings{s.network: ep}
}

// Containers implements docker.Engine.
func (d *Docker) Containers(context.Context) ([]docker.Container, error) {
	now := d.now()
	out := make([]docker.Container, 0, len(d.list()))
	for _, s := range d.list() {
		c := docker.Container{
			ID: hexID("container", s.name), Names: []string{"/" + s.name}, Image: s.image, ImageID: s.runID(),
			Command: "/init", Created: d.boot.Add(-30 * 24 * time.Hour).Unix(), Labels: s.labels(), State: s.state,
			Status: d.status(s, now), Mounts: s.dockerMounts(),
		}
		c.HostConfig.NetworkMode = s.network
		c.NetworkSettings.Networks = d.endpoints(s)
		for _, p := range s.ports {
			if p.public == 0 || s.state != "running" {
				c.Ports = append(c.Ports, docker.Port{PrivatePort: p.private, Type: p.proto})
				continue
			}
			c.Ports = append(c.Ports, docker.Port{IP: "0.0.0.0", PrivatePort: p.private, PublicPort: p.public, Type: p.proto},
				docker.Port{IP: "::", PrivatePort: p.private, PublicPort: p.public, Type: p.proto})
		}
		out = append(out, c)
	}
	return out, nil
}

// stoppedAt is when Speedtest Tracker was stopped by hand ("Stopped by jelle on 12 Oct").
func (d *Docker) stoppedAt() time.Time { return d.start.Add(-10*24*time.Hour - 3*time.Hour) }

// status is the engine's status line for a container.
func (d *Docker) status(s spec, now time.Time) string {
	switch s.state {
	case "exited":
		return "Exited (0) " + humanDuration(now.Sub(d.stoppedFor(s))) + " ago"
	case "restarting":
		_, lastDie := d.restarts(now)
		return "Restarting (137) " + humanDuration(now.Sub(lastDie)) + " ago"
	}
	st := "Up " + humanDuration(now.Sub(d.startedAt(s)))
	if s.health != "" {
		st += " (" + s.health + ")"
	}
	return st
}

// startedAt staggers start times by a few seconds after boot, as a box coming up does.
func (d *Docker) startedAt(s spec) time.Time {
	if !s.started.IsZero() {
		return s.started
	}
	for i, o := range d.list() {
		if o.name == s.name {
			return d.boot.Add(time.Duration(20+3*i) * time.Second)
		}
	}
	return d.boot
}

// humanDuration is go-units' HumanDuration, which the engine uses for status lines.
func humanDuration(d time.Duration) string {
	if s := int(d.Seconds()); s < 1 {
		return "Less than a second"
	} else if s == 1 {
		return "1 second"
	} else if s < 60 {
		return fmt.Sprintf("%d seconds", s)
	} else if m := int(d.Minutes()); m == 1 {
		return "About a minute"
	} else if m < 60 {
		return fmt.Sprintf("%d minutes", m)
	} else if h := int(d.Hours() + 0.5); h == 1 {
		return "About an hour"
	} else if h < 48 {
		return fmt.Sprintf("%d hours", h)
	} else if h < 24*7*2 {
		return fmt.Sprintf("%d days", h/24)
	} else if h < 24*30*2 {
		return fmt.Sprintf("%d weeks", h/24/7)
	} else if h < 24*365*2 {
		return fmt.Sprintf("%d months", h/24/30)
	} else {
		return fmt.Sprintf("%d years", int(d.Hours())/24/365)
	}
}

// Images implements docker.Engine.
func (d *Docker) Images(context.Context) ([]docker.Image, error) { return d.imageList(), nil }

func (d *Docker) isGone(kind, key string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gone[kind+":"+key]
}

func (d *Docker) imageList() []docker.Image {
	seen := map[string]bool{}
	var out []docker.Image
	dangling := 0
	add := func(ref string, sizeMiB int64, created time.Time) {
		img := docker.Image{Created: created.Unix(), Size: sizeMiB * mib, SharedSize: -1, Containers: -1, RepoTags: []string{}, RepoDigests: []string{}, Labels: map[string]string{}}
		if ref == "" {
			// Numbered among the dangling images, not by position, so removing another image keeps these IDs.
			img.ID = "sha256:" + hexID("dangling", fmt.Sprint(dangling))
			dangling++
		} else {
			img.ID = "sha256:" + hexID("image", ref)
			img.RepoTags = []string{strings.TrimPrefix(strings.TrimPrefix(ref, "docker.io/library/"), "docker.io/")}
			name, _, _ := strings.Cut(ref, ":")
			img.RepoDigests = []string{name + "@sha256:" + hexID("digest", ref)}
			img.Labels = imageLabels(ref)
		}
		if ref != "" && pinned(ref) {
			return // a pin names an image already in the list
		}
		imgs := []docker.Image{img}
		if ref != "" && d.isPulled(ref) {
			newer, older := pulledImage(img, ref)
			imgs = []docker.Image{newer, older}
		}
		for _, im := range imgs {
			if !d.isGone("image", im.ID) {
				out = append(out, im)
			}
		}
	}
	// The images of the containers that ever ran here (map order is random, so sort), then of a container created since.
	refs := make([]string, 0, len(d.images))
	for ref := range d.images {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	sizes := d.images
	for _, s := range d.list() {
		if _, ok := sizes[s.image]; !ok {
			refs = append(refs, s.image)
		}
	}
	for _, ref := range refs {
		if !seen[ref] {
			seen[ref] = true
			size, ok := sizes[ref]
			if !ok {
				size = 80
			}
			add(ref, size, d.boot.Add(-30*24*time.Hour))
		}
	}
	for _, e := range extraImages {
		add(e.ref, e.mib, d.start.Add(-time.Duration(e.daysAgo)*24*time.Hour))
	}
	return out
}

// mounted is the set of volume names some container mounts.
func (d *Docker) mounted() map[string]int {
	out := map[string]int{}
	for _, s := range d.list() {
		for _, m := range s.mounts {
			if !strings.HasPrefix(m.src, "/") {
				out[m.src]++
			}
		}
	}
	return out
}

// Volumes implements docker.Engine.
func (d *Docker) Volumes(context.Context) ([]docker.Volume, error) { return d.volumeList(false), nil }

func (d *Docker) volumeList(withUsage bool) []docker.Volume {
	var out []docker.Volume
	refs := d.mounted()
	vols := append([]struct {
		name string
		mib  int64
	}(nil), volumeSizes...)
	vols = append(vols, strayVolumes...)
	for _, v := range vols {
		if d.isGone("volume", v.name) {
			continue
		}
		vol := docker.Volume{Name: v.name, Driver: "local", Mountpoint: "/var/lib/docker/volumes/" + v.name + "/_data",
			CreatedAt: d.boot.Add(-60 * 24 * time.Hour), Scope: "local", Labels: map[string]string{}}
		if len(v.name) == 64 {
			vol.Labels = map[string]string{"com.docker.volume.anonymous": ""}
		} else if project, name, ok := strings.Cut(v.name, "_"); ok && project != "portainer" {
			vol.Labels = map[string]string{docker.LabelProject: project, "com.docker.compose.volume": name, "com.docker.compose.version": composeVer}
		}
		if withUsage {
			vol.UsageData = &docker.VolumeUsage{Size: v.mib * mib, RefCount: int64(refs[v.name])}
		}
		out = append(out, vol)
	}
	return out
}

// Networks implements docker.Engine.
func (d *Docker) Networks(context.Context) ([]docker.Network, error) {
	var out []docker.Network
	for _, n := range networks {
		if d.isGone("network", n.name) {
			continue
		}
		nw := docker.Network{Name: n.name, ID: hexID("network", n.name), Created: d.boot, Scope: "local", Driver: n.driver,
			Options: map[string]string{}, Labels: map[string]string{}}
		nw.IPAM.Driver = "default"
		if n.subnet != "" {
			nw.IPAM.Config = []docker.IPAMConfig{{Subnet: n.subnet, Gateway: strings.TrimSuffix(n.subnet, "0.0/16") + "0.1"}}
		}
		if n.project != "" {
			nw.Labels = map[string]string{"com.docker.compose.network": "default", docker.LabelProject: n.project}
		}
		out = append(out, nw)
	}
	return out, nil
}

// DiskUsage implements docker.Engine.
func (d *Docker) DiskUsage(ctx context.Context) (docker.DiskUsage, error) {
	imgs := d.imageList()
	used := map[string]int64{}
	for _, s := range d.list() {
		used[s.runID()]++
	}
	var layers int64
	for i := range imgs {
		imgs[i].Containers = used[imgs[i].ID]
		imgs[i].SharedSize = imgs[i].Size / 5 // base layers (debian, alpine) shared between images
		layers += imgs[i].Size - imgs[i].SharedSize/2
	}
	cs, _ := d.Containers(ctx)
	for i := range cs {
		cs[i].SizeRw = int64(1+i%7) * 3 * mib
		cs[i].SizeRootFs = cs[i].SizeRw + 300*mib
	}
	sort.Slice(imgs, func(i, j int) bool { return imgs[i].Created > imgs[j].Created })
	return docker.DiskUsage{LayersSize: layers, Images: imgs, Containers: cs, Volumes: d.volumeList(true), BuildCache: d.buildCache()}, nil
}

func (d *Docker) buildCache() []docker.BuildCache {
	d.mu.Lock()
	cleared := d.cache
	d.mu.Unlock()
	out := []docker.BuildCache{}
	for _, b := range buildCache {
		if cleared && !b.inUse {
			continue
		}
		out = append(out, docker.BuildCache{ID: b.id, Type: "regular", Description: b.desc, InUse: b.inUse, Size: b.mib * mib})
	}
	return out
}

func hasNetwork(name string) bool {
	for _, n := range networks {
		if n.name == name {
			return true
		}
	}
	return false
}
