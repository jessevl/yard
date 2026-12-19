// @file model.go
// @description Apps as Yard shows them, derived from Docker and the apps collection: grouping, Yard's own containers, rollup state, names, icons, web port and version.
// Used by: internal/apps (API and events watcher).
//
// An app is a compose project, and everything about it is read from the
// engine on each request, joined with its record in the apps collection when it has one (records.go). The functions here are pure: they take what the engine said and the records, and return the views.
package apps

import (
	"hash/fnv"
	"net/netip"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"yard/internal/diskguard"
	"yard/internal/docker"
)

// State is an app's or a container's condition, worst first.
type State string

const (
	Failed     State = "failed"     // dead, or exited with a crash code or out of memory
	Unhealthy  State = "unhealthy"  // running, but its health check fails
	Restarting State = "restarting" // the engine is restarting it after an exit
	Updating   State = "updating"   // an update job holds the app
	Running    State = "running"
	Stopped    State = "stopped"   // exited normally, created, paused
	Deploying  State = "deploying" // a record whose first deploy is still running; no containers yet
	Removing   State = "removing"  // a record whose containers are being taken down
	// Waiting: no container runs because a bind source is on a recorded disk that is not mounted.
	// Yard starts the app again when the disk is back; it is not a failure.
	Waiting State = "waiting"
)

// precedence orders states for the rollup: an app shows its worst container.
var precedence = []State{Failed, Unhealthy, Restarting, Updating, Running, Stopped}

// NeedsAttention is true for the states the "Needs attention" filter shows.
func (s State) NeedsAttention() bool {
	return s == Failed || s == Unhealthy || s == Restarting || s == Waiting
}

// Labels Yard reads or sets on containers.
const (
	LabelName      = "yard.name"       // a display name that wins over the prettified project name
	LabelRunSchema = "yard.run.schema" // on Yard's own container
)

// systemNames are Yard's helper containers, which are never apps and never offered for adoption.
var systemNames = []string{"yard-proxy", "yard-compass"}

// IsSystem reports whether a container is Yard itself or one of its helpers.
func IsSystem(c docker.Container) bool {
	if _, ok := c.Labels[LabelRunSchema]; ok {
		return true
	}
	return slices.Contains(systemNames, c.Name())
}

// Usage is CPU and memory, latest sample. CPUPercent is the share of the whole machine (0–100).
type Usage struct {
	CPUPercent float64 `json:"cpuPercent"`
	MemBytes   uint64  `json:"memBytes"`
}

// Port is a container port, published on the host or only exposed to its networks.
type Port struct {
	Private uint16 `json:"private"`
	Public  uint16 `json:"public,omitempty"` // 0 when not published
	Proto   string `json:"proto"`
	// Loopback is true when the port is published only on 127.0.0.1 or ::1, as the suite apps are: other machines on
	// the network cannot reach it, so the UI must not offer <host>:<port> as an address.
	Loopback bool `json:"loopback,omitempty"`
}

// Mount is a volume or bind mount, in the detail view.
type Mount struct {
	Type        string `json:"type"`           // volume, bind, tmpfs
	Name        string `json:"name,omitempty"` // the volume's name
	Source      string `json:"source"`
	Destination string `json:"destination"`
	RW          bool   `json:"rw"`
}

// Container is one container of an app.
type Container struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Service string `json:"service"` // compose service; "" for a standalone container
	Image   string `json:"image"`
	// Condition is the container's own state on the same scale as the app's.
	Condition State `json:"condition"`
	// State is the engine's: created, running, paused, restarting, removing, exited, dead.
	State        string    `json:"state"`
	Status       string    `json:"status"` // the engine's line: "Up 6 days (healthy)"
	Health       string    `json:"health"` // "", starting, healthy, unhealthy; only while running
	ExitCode     int       `json:"exitCode"`
	OOMKilled    bool      `json:"oomKilled"`
	RestartCount int       `json:"restartCount"`
	Created      time.Time `json:"created"`
	StartedAt    time.Time `json:"startedAt,omitzero"`
	FinishedAt   time.Time `json:"finishedAt,omitzero"`
	Ports        []Port    `json:"ports"`
	MemLimit     int64     `json:"memLimit,omitempty"` // bytes; 0 = no limit
	Usage        *Usage    `json:"usage"`              // null without a sample (not running)
	// Detail view only.
	Mounts   []Mount  `json:"mounts,omitempty"`
	Networks []string `json:"networks,omitempty"`
	// Files are the container paths the service's yard.files label names; empty for an app without the label.
	Files []string `json:"files,omitempty"`
}

// filesLabel reads the yard.files label's comma-separated container paths.
func filesLabel(labels map[string]string) []string {
	var out []string
	for _, p := range strings.Split(labels["yard.files"], ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, path.Clean(p))
		}
	}
	return out
}

// Icon is the tile Yard draws for an app without its own image.
type Icon struct {
	Initials string `json:"initials"`
	Hue      string `json:"hue"`             // one of Drift's named hues
	Glyph    string `json:"glyph,omitempty"` // a Lucide icon name the person chose in Settings; empty keeps the monogram
	Image    string `json:"image,omitempty"` // the icon chosen for the app (a yard.icon label or URL); the tile above is the fallback
}

// App is a compose project (or, unmanaged, a standalone container) and its containers.
type App struct {
	Slug    string `json:"slug"`
	Name    string `json:"name"`
	Managed bool   `json:"managed"`
	// Kind is "compose", or "container" for an unmanaged container started with docker run.
	Kind        string   `json:"kind"`
	Project     string   `json:"project,omitempty"`
	WorkingDir  string   `json:"workingDir,omitempty"`
	ConfigFiles []string `json:"configFiles,omitempty"`
	// Adoptable is true for an unmanaged compose project whose directory Yard can take over.
	Adoptable   bool        `json:"adoptable"`
	State       State       `json:"state"`
	Containers  []Container `json:"containers"`
	Healthy     int         `json:"healthy"` // containers running without a failing check ("4 of 4 healthy")
	Usage       *Usage      `json:"usage"`   // sums; null when no container has a sample
	WebPort     uint16      `json:"webPort,omitempty"`
	Version     string      `json:"version"` // tag of the main container's image, without a leading v
	Image       string      `json:"image"`   // the main container's image
	HostNetwork bool        `json:"hostNetwork"`
	GPU         bool        `json:"gpu"`
	Icon        Icon        `json:"icon"`
	// WaitingFor names the disks that keep the app from starting; set exactly when State is "waiting".
	WaitingFor []string `json:"waitingFor,omitempty"`
	// Source, Pinned and DeployState come from the apps collection and are absent for an app only Docker knows.
	Source          string `json:"source,omitempty"`      // compose, single or adopted: how Yard got the app
	Pinned          bool   `json:"pinned"`                // pinned by the person
	DeployState     string `json:"deployState,omitempty"` // the last deploy: deploying, deployed, failed or removing
	RolledBack      bool   `json:"rolledBack,omitempty"`  // a rollback holds the app on older images (its pin file is in use)
	UpdateAvailable bool   `json:"updateAvailable"`       // the latest registry check found a newer image (internal/updates)
	Ignored         bool   `json:"ignored,omitempty"`     // an unmanaged app the person chose to leave alone (ignore.go)
}

// Counts drive the filters. All, Running, Attention, Stopped and Updates count Yard's apps; Unmanaged counts
// the unmanaged entries.
type Counts struct {
	All       int `json:"all"`
	Running   int `json:"running"`
	Attention int `json:"attention"`
	Stopped   int `json:"stopped"`
	Updates   int `json:"updates"` // apps whose latest check found a newer image
	Unmanaged int `json:"unmanaged"`
}

// Totals is the header line over Yard's apps: "9 apps · 23 containers · using 7.1 GB memory".
type Totals struct {
	Containers int     `json:"containers"`
	CPUPercent float64 `json:"cpuPercent"`
	MemBytes   uint64  `json:"memBytes"`
}

// List is GET /api/yard/apps.
type List struct {
	Apps   []App       `json:"apps"`   // Yard's apps by name, then unmanaged ones by name
	System []Container `json:"system"` // Yard's own containers
	Counts Counts      `json:"counts"`
	Totals Totals      `json:"totals"`
}

// group is an app before the engine's details are added.
type group struct {
	slug, project, workDir string
	configFiles            []string
	managed                bool
	kind                   string
	containers             []docker.Container
	rec                    *record        // the apps collection's record, nil for an app only Docker knows
	updateAvailable        bool           // internal/updates found a newer image
	updating               bool           // an update or rollback job holds the app
	guard                  diskguard.Func // names the unmounted disks that hold given paths; nil means no check
}

// split sorts containers into apps (managed first) and Yard's own containers. Unmanaged entries get their project
// or container name as slug, made unique so every entry has an address.
//
// An app with a record (internal/deploy wrote it) is managed whatever directory its containers were started from,
// which is how a project adopted by link stays managed; a record whose project has no containers (still deploying,
// or failed) is an app with none. Without a record, only a project in /srv/yard/apps/<slug> is managed.
func split(cs []docker.Container, recs []record) ([]*group, []docker.Container) {
	var system, rest []docker.Container
	for _, c := range cs {
		if IsSystem(c) {
			system = append(system, c)
		} else {
			rest = append(rest, c)
		}
	}
	g := docker.Group(rest)
	used := map[string]bool{}
	for _, r := range recs {
		used[r.slug] = true
	}
	unique := func(s string) string {
		u := s
		for i := 2; used[u]; i++ {
			u = s + "-" + strconv.Itoa(i)
		}
		used[u] = true
		return u
	}
	byProject := map[string]*record{}
	for i := range recs {
		byProject[recs[i].project] = &recs[i]
	}
	var out []*group
	seen := map[string]bool{}
	for _, p := range g.Projects {
		if r := byProject[p.Name]; r != nil {
			seen[p.Name] = true
			out = append(out, &group{slug: r.slug, project: p.Name, workDir: p.WorkingDir, configFiles: p.ConfigFiles, managed: true, kind: "compose", containers: p.Containers, rec: r})
		}
	}
	for _, p := range g.Managed() {
		if seen[p.Name] {
			continue
		}
		slug := p.Slug()
		if used[slug] {
			slug = unique(slug)
		}
		used[slug] = true
		out = append(out, &group{slug: slug, project: p.Name, workDir: p.WorkingDir, configFiles: p.ConfigFiles, managed: true, kind: "compose", containers: p.Containers})
	}
	for i := range recs {
		if r := recs[i]; !seen[r.project] {
			dir := r.dir
			if dir == "" {
				dir = docker.AppsDir + "/" + r.slug
			}
			out = append(out, &group{slug: r.slug, project: r.project, workDir: dir, managed: true, kind: "compose", rec: &recs[i]})
		}
	}
	for _, p := range g.Unmanaged() {
		if seen[p.Name] {
			continue
		}
		out = append(out, &group{slug: unique(p.Name), project: p.Name, workDir: p.WorkingDir, configFiles: p.ConfigFiles, kind: "compose", containers: p.Containers})
	}
	for _, c := range g.Standalone {
		out = append(out, &group{slug: unique(c.Name()), kind: "container", containers: []docker.Container{c}})
	}
	return out, system
}

// enriched is what the engine says about one container beyond the list: inspect (ok=false when it failed, as for a
// container removed in between) and a usage sample.
type enriched struct {
	details docker.ContainerDetails
	ok      bool
	usage   *Usage
}

// stopCodes are exit codes of a container that was asked to stop: 0, SIGINT (130), SIGKILL after the stop timeout
// (137) and SIGTERM (143). Anything else, or the kernel's OOM killer, is a crash.
var stopCodes = []int{0, 130, 137, 143}

// condition is a container's state on the app scale.
func condition(engineState, health string, exitCode int, oom bool) State {
	switch engineState {
	case "dead":
		return Failed
	case "exited":
		if oom || !slices.Contains(stopCodes, exitCode) {
			return Failed
		}
		return Stopped
	case "restarting":
		return Restarting
	case "running":
		if health == docker.HealthUnhealthy {
			return Unhealthy
		}
		return Running
	}
	return Stopped
}

// rollup is the worst state among containers; an app with any container running is not stopped.
func rollup(states []State) State {
	best := len(precedence) - 1
	for _, s := range states {
		if i := slices.Index(precedence, s); i >= 0 && i < best {
			best = i
		}
	}
	return precedence[best]
}

func containerView(c docker.Container, e enriched) Container {
	v := Container{
		ID: c.ID, Name: c.Name(), Service: c.Labels[docker.LabelService], Image: c.Image, State: c.State, Status: c.Status,
		Created: time.Unix(c.Created, 0).UTC(), Ports: ports(c.Ports), Usage: e.usage,
	}
	// The list's status line carries health only while running; inspect has it always, but a health state from
	// before a crash means nothing for a container that is not running.
	health := c.Health()
	if e.ok {
		d := e.details
		if d.State.Health != nil {
			health = d.State.Health.Status
		}
		v.ExitCode, v.OOMKilled, v.RestartCount, v.MemLimit = d.State.ExitCode, d.State.OOMKilled, d.RestartCount, d.HostConfig.Memory
		v.StartedAt, v.FinishedAt = nonZero(d.State.StartedAt), nonZero(d.State.FinishedAt)
		if d.Config.Image != "" {
			v.Image = d.Config.Image
		}
		v.Image = docker.ImageRef(v.Image, c.Labels)
	} else {
		v.ExitCode = exitCodeFromStatus(c.Status)
	}
	if c.State == "running" {
		v.Health = health
	}
	v.Condition = condition(c.State, v.Health, v.ExitCode, v.OOMKilled)
	return v
}

// nonZero drops the engine's "0001-01-01T00:00:00Z" for never.
func nonZero(t time.Time) time.Time {
	if t.Year() <= 1 {
		return time.Time{}
	}
	return t
}

// exitCodeFromStatus reads "Exited (1) 3 hours ago" when inspect is not available.
func exitCodeFromStatus(status string) int {
	_, rest, ok := strings.Cut(status, "(")
	if !ok {
		return 0
	}
	num, _, _ := strings.Cut(rest, ")")
	n := 0
	for _, r := range num {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// ports merges the engine's per-address entries (0.0.0.0 and :: for the same port) and sorts them. A merged port is
// loopback only when every address it is published on is a loopback address.
func ports(ps []docker.Port) []Port {
	out := []Port{}
	for _, p := range ps {
		v := Port{Private: p.PrivatePort, Public: p.PublicPort, Proto: p.Type, Loopback: p.PublicPort != 0 && isLoopback(p.IP)}
		i := slices.IndexFunc(out, func(o Port) bool { return o.Private == v.Private && o.Public == v.Public && o.Proto == v.Proto })
		if i < 0 {
			out = append(out, v)
			continue
		}
		out[i].Loopback = out[i].Loopback && v.Loopback
	}
	slices.SortFunc(out, func(a, b Port) int {
		if a.Private != b.Private {
			return int(a.Private) - int(b.Private)
		}
		if a.Proto != b.Proto {
			return strings.Compare(a.Proto, b.Proto)
		}
		return int(a.Public) - int(b.Public)
	})
	return out
}

// isLoopback reports whether a published address is 127.0.0.0/8 or ::1. An empty address means all of them.
func isLoopback(ip string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && a.IsLoopback()
}

// buildApp turns a group and its enriched containers into the view.
func buildApp(g *group, info map[string]enriched) App {
	a := App{Slug: g.slug, Managed: g.managed, Kind: g.kind, Project: g.project, WorkingDir: g.workDir, ConfigFiles: g.configFiles,
		Adoptable: !g.managed && g.kind == "compose" && g.workDir != "", Containers: make([]Container, 0, len(g.containers))}
	var states []State
	var waiting []string
	for _, c := range g.containers {
		e := info[c.ID]
		v := containerView(c, e)
		waiting = append(waiting, waitingDisks(g.guard, c, e, v.Condition)...)
		a.Containers = append(a.Containers, v)
		states = append(states, v.Condition)
		if v.Condition == Running && v.Health != docker.HealthStarting {
			a.Healthy++
		}
		if v.Usage != nil {
			if a.Usage == nil {
				a.Usage = &Usage{}
			}
			a.Usage.CPUPercent += v.Usage.CPUPercent
			a.Usage.MemBytes += v.Usage.MemBytes
		}
		if e.ok {
			a.HostNetwork = a.HostNetwork || e.details.HostConfig.NetworkMode == "host"
			a.GPU = a.GPU || hasGPU(e.details.HostConfig)
		} else {
			a.HostNetwork = a.HostNetwork || c.HostConfig.NetworkMode == "host"
		}
	}
	if g.updating {
		states = append(states, Updating)
	}
	a.State = rollup(states)
	// An update job outranks waiting; otherwise a missing disk explains the failure better than the failure does.
	if len(waiting) > 0 && !g.updating {
		a.State = Waiting
		slices.Sort(waiting)
		a.WaitingFor = slices.Compact(waiting)
	}
	if len(g.containers) == 0 {
		a.State = stateWithoutContainers(g.rec)
	}
	a.UpdateAvailable = g.updateAvailable
	for _, c := range g.containers {
		if c.Labels[docker.LabelImageRef] != "" {
			a.RolledBack = true
		}
	}
	a.Name = displayName(g)
	a.Icon = icon(a.Name, a.Slug)
	if len(a.Containers) > 0 {
		main := mainContainer(g, a.Containers)
		a.Image = main.Image
		a.Version = version(main.Image)
		a.WebPort = webPort(main, a.Containers)
	}
	if r := g.rec; r != nil {
		a.Source, a.Pinned, a.DeployState, a.Icon.Image = r.source, r.pinned, r.deployState, r.icon
		if r.glyph != "" {
			a.Icon.Glyph = r.glyph
		}
		if slices.Contains(iconHues, r.hue) {
			a.Icon.Hue = r.hue
		}
		if p := recordedWebPort(r, a.Containers); p != 0 {
			a.WebPort = p
		}
	}
	return a
}

// waitingDisks names the unmounted disks that hold a bind source of a container that is not running because of
// it: crashed, restarting or never started. A container that exited cleanly was stopped by a person and is not
// waiting for anything.
func waitingDisks(guard diskguard.Func, c docker.Container, e enriched, cond State) []string {
	if guard == nil || (cond != Failed && cond != Restarting && c.State != "created") {
		return nil
	}
	mounts := c.Mounts
	if e.ok {
		mounts = e.details.Mounts
	}
	var paths []string
	for _, m := range mounts {
		if m.Type == "bind" && m.Source != "" {
			paths = append(paths, m.Source)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	return diskguard.Plain(guard(paths))
}

// hasGPU is true for /dev/dri passthrough (Intel and AMD) or a device request (NVIDIA).
func hasGPU(h docker.HostConfig) bool {
	for _, d := range h.Devices {
		if strings.HasPrefix(d.PathOnHost, "/dev/dri") || strings.HasPrefix(d.PathOnHost, "/dev/nvidia") {
			return true
		}
	}
	return len(h.DeviceRequests) > 0
}

// displayName prefers a yard.name label, then the project (or container) name, prettified.
func displayName(g *group) string {
	if g.rec != nil && strings.TrimSpace(g.rec.name) != "" {
		return strings.TrimSpace(g.rec.name)
	}
	for _, c := range g.containers {
		if n := strings.TrimSpace(c.Labels[LabelName]); n != "" {
			return n
		}
	}
	if g.project != "" {
		return prettify(g.project)
	}
	return prettify(g.slug)
}

// prettify turns "uptime-kuma" into "Uptime Kuma".
func prettify(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' || r == '.' || r == ' ' })
	for i, w := range words {
		r, n := utf8.DecodeRuneInString(w)
		words[i] = string(unicode.ToUpper(r)) + w[n:]
	}
	return strings.Join(words, " ")
}

// iconHues are Drift's named hues for app tiles. Red and coral are left out: red reads as an error and coral marks
// actions and selection.
var iconHues = []string{"blue", "purple", "teal", "green", "yellow", "pink", "orange", "gray"}

// icon is two letters: the initials of a two-word name ("Home Assistant" → HA), or the first two letters of a
// one-word name ("Immich" → Im). The hue follows the slug, so it stays put when the name changes.
func icon(name, slug string) Icon {
	words := strings.Fields(name)
	var initials string
	switch {
	case len(words) >= 2:
		a, _ := utf8.DecodeRuneInString(words[0])
		b, _ := utf8.DecodeRuneInString(words[1])
		initials = string(unicode.ToUpper(a)) + string(unicode.ToUpper(b))
	case len(words) == 1:
		rs := []rune(words[0])
		initials = string(unicode.ToUpper(rs[0]))
		if len(rs) > 1 {
			initials += string(unicode.ToLower(rs[1]))
		}
	}
	h := fnv.New32a()
	h.Write([]byte(slug))
	return Icon{Initials: initials, Hue: iconHues[h.Sum32()%uint32(len(iconHues))]}
}

// mainContainer is the one that names the app: the service called like the project, else the first with a published
// port, else the first whose image is named like the project (a restarting container has no published ports), else
// the first.
func mainContainer(g *group, cs []Container) Container {
	for _, c := range cs {
		if c.Service != "" && (c.Service == g.project || c.Service == g.slug) {
			return c
		}
	}
	for _, c := range cs {
		for _, p := range c.Ports {
			if p.Public != 0 {
				return c
			}
		}
	}
	if g.project != "" {
		for _, c := range cs {
			ref, _, _ := strings.Cut(c.Image, ":")
			if strings.Contains(path.Base(ref), g.project) {
				return c
			}
		}
	}
	return cs[0]
}

// version is an image's tag without a leading v: "ghcr.io/immich-app/immich-server:v1.131.3" → "1.131.3".
func version(image string) string {
	ref, _, _ := strings.Cut(image, "@")
	name := path.Base(ref)
	_, tag, ok := strings.Cut(name, ":")
	if !ok || tag == "" {
		return "latest"
	}
	if len(tag) > 1 && (tag[0] == 'v' || tag[0] == 'V') && tag[1] >= '0' && tag[1] <= '9' {
		tag = tag[1:]
	}
	return tag
}

// notWeb are well-known ports that never serve a web UI: DNS, mail, SSH, SMB, databases and brokers.
var notWeb = []uint16{21, 22, 23, 25, 53, 110, 139, 143, 389, 445, 465, 587, 636, 853, 993, 995, 1883, 3306, 5432, 5672, 6379, 8883, 11211, 27017}

// webPort guesses the host port of the app's web UI: the first published TCP port that is not a known non-web
// port, looking at the main container first.
func webPort(main Container, cs []Container) uint16 {
	ordered := append([]Container{main}, cs...)
	for _, c := range ordered {
		for _, p := range c.Ports {
			if p.Public != 0 && p.Proto == "tcp" && !slices.Contains(notWeb, p.Private) && !slices.Contains(notWeb, p.Public) {
				return p.Public
			}
		}
	}
	return 0
}

// countsOf fills the filter counts and header totals.
func countsOf(apps []App) (Counts, Totals) {
	var c Counts
	var t Totals
	for _, a := range apps {
		if !a.Managed {
			c.Unmanaged++
			continue
		}
		c.All++
		switch {
		case a.State.NeedsAttention():
			c.Attention++
		case a.State == Running:
			c.Running++
		case a.State == Stopped:
			c.Stopped++
		}
		if a.UpdateAvailable {
			c.Updates++
		}
		t.Containers += len(a.Containers)
		if a.Usage != nil {
			t.CPUPercent += a.Usage.CPUPercent
			t.MemBytes += a.Usage.MemBytes
		}
	}
	return c, t
}

// sortApps puts Yard's apps first, each part by name.
func sortApps(apps []App) {
	slices.SortStableFunc(apps, func(a, b App) int {
		if a.Managed != b.Managed {
			if a.Managed {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
}

// stateWithoutContainers is the state of an app Docker shows nothing for: what its last deploy says.
func stateWithoutContainers(r *record) State {
	if r == nil {
		return Stopped
	}
	switch r.deployState {
	case deployDeploying:
		return Deploying
	case deployRemoving:
		return Removing
	case deployFailed:
		return Failed
	}
	return Stopped
}

// recordedWebPort is the host port of the web port the record chose. The record keeps the container port (as the
// compose analysis picked it); the app shows the port the person types in the browser, so it is looked up among the
// published ports. 0 when the container port is not published, and then the guess from the ports stands.
func recordedWebPort(r *record, cs []Container) uint16 {
	if r.webPort <= 0 {
		return 0
	}
	for _, c := range cs {
		for _, p := range c.Ports {
			if int(p.Private) == r.webPort && p.Public != 0 && p.Proto == "tcp" {
				return p.Public
			}
		}
	}
	return 0
}
