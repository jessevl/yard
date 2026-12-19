// @file dockerpages.go
// @description The Docker pages: read-only lists of containers, images, volumes and networks, with what uses each, and the engine's disk usage.
//
// Each list says which app uses what, so a person can tell an unused image or volume from one an app needs before
// space reclaim removes anything.
package apps

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/auth"
	"yard/internal/docker"
)

// owners maps container IDs to the app slug they belong to, and lists Yard's own containers.
type owners struct {
	cs     []docker.Container
	app    map[string]string // container ID → slug
	system map[string]bool
}

func (s *Service) owners(ctx context.Context) (owners, error) {
	cs, err := s.engine.Containers(ctx)
	if err != nil {
		return owners{}, err
	}
	o := owners{cs: cs, app: map[string]string{}, system: map[string]bool{}}
	groups, system := s.split(cs)
	for _, g := range groups {
		for _, c := range g.containers {
			o.app[c.ID] = g.slug
		}
	}
	for _, c := range system {
		o.system[c.ID] = true
	}
	return o, nil
}

// appsOf lists the distinct app slugs of containers, sorted.
func (o owners) appsOf(ids []string) []string {
	out := []string{}
	for _, id := range ids {
		if a := o.app[id]; a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	slices.Sort(out)
	return out
}

// DockerContainer is a row of the Containers page.
type DockerContainer struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Image     string    `json:"image"`
	State     string    `json:"state"`
	Status    string    `json:"status"`
	Health    string    `json:"health"`
	Created   time.Time `json:"created"`
	Ports     []Port    `json:"ports"`
	App       string    `json:"app,omitempty"`     // slug of the app (managed or not) it belongs to
	Managed   bool      `json:"managed"`           // part of one of Yard's apps
	System    bool      `json:"system"`            // Yard itself or a helper
	Removable bool      `json:"removable"`         // DELETE /containers/{id} would be accepted
	Blocked   string    `json:"blocked,omitempty"` // why it would not, in words
}

// ContainerCounts head the Containers page.
type ContainerCounts struct {
	Total      int `json:"total"`
	Running    int `json:"running"`
	Restarting int `json:"restarting"`
	Stopped    int `json:"stopped"` // everything else: exited, created, paused, dead
}

func (s *Service) dockerContainers(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	o, err := s.inventory(e.Request.Context())
	if err != nil {
		return engineError(e, err)
	}
	managed := map[string]bool{}
	groups, _ := s.split(o.cs)
	for _, g := range groups {
		managed[g.slug] = g.managed
	}
	rows := make([]DockerContainer, 0, len(o.cs))
	var n ContainerCounts
	for _, c := range o.cs {
		r := DockerContainer{ID: c.ID, Name: c.Name(), Image: c.Image, State: c.State, Status: c.Status, Health: c.Health(),
			Created: time.Unix(c.Created, 0).UTC(), Ports: ports(c.Ports), App: o.app[c.ID], System: o.system[c.ID]}
		r.Managed = managed[r.App]
		b := o.containerBlock(c)
		r.Removable, r.Blocked = b == nil, b.text()
		rows = append(rows, r)
		n.Total++
		switch c.State {
		case "running":
			n.Running++
		case "restarting":
			n.Restarting++
		default:
			n.Stopped++
		}
	}
	slices.SortFunc(rows, func(a, b DockerContainer) int { return strings.Compare(a.Name, b.Name) })
	return e.JSON(http.StatusOK, map[string]any{"containers": rows, "counts": n})
}

// DockerImage is a row of the Images page.
type DockerImage struct {
	ID          string    `json:"id"`
	Tags        []string  `json:"tags"`
	Size        int64     `json:"size"`
	Created     time.Time `json:"created"`
	Containers  int       `json:"containers"` // containers created from it, running or not
	Apps        []string  `json:"apps"`
	InUse       bool      `json:"inUse"`
	Dangling    bool      `json:"dangling"`    // untagged: the first thing space reclaim removes
	RollbackFor []string  `json:"rollbackFor"` // apps whose latest update can roll back to it
	Removable   bool      `json:"removable"`
	Blocked     string    `json:"blocked,omitempty"`
}

// ImageCounts head the Images page. Reclaimable is the size of images no container uses.
type ImageCounts struct {
	Total       int   `json:"total"`
	InUse       int   `json:"inUse"`
	Unused      int   `json:"unused"`
	Dangling    int   `json:"dangling"`
	Size        int64 `json:"size"`
	Reclaimable int64 `json:"reclaimable"`
}

func (s *Service) dockerImages(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	inv, err := s.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	imgs, err := s.engine.Images(ctx)
	if err != nil {
		return engineError(e, err)
	}
	rows := make([]DockerImage, 0, len(imgs))
	var n ImageCounts
	for _, img := range imgs {
		r := inv.imageRow(img)
		rows = append(rows, r)
		n.Total++
		n.Size += img.Size
		if r.InUse {
			n.InUse++
		} else {
			n.Unused++
			n.Reclaimable += img.Size
		}
		if r.Dangling {
			n.Dangling++
		}
	}
	slices.SortStableFunc(rows, func(a, b DockerImage) int { return b.Created.Compare(a.Created) })
	return e.JSON(http.StatusOK, map[string]any{"images": rows, "counts": n})
}

func tags(img docker.Image) []string {
	out := []string{}
	for _, t := range img.RepoTags {
		if t != "<none>:<none>" {
			out = append(out, t)
		}
	}
	return out
}

// DockerVolume is a row of the Volumes page.
type DockerVolume struct {
	Name       string    `json:"name"`
	Driver     string    `json:"driver"`
	Mountpoint string    `json:"mountpoint"`
	Created    time.Time `json:"created"`
	Size       int64     `json:"size"` // bytes; -1 when the engine did not compute it
	Containers []string  `json:"containers"`
	Apps       []string  `json:"apps"`
	InUse      bool      `json:"inUse"`
	// Anonymous volumes have a random 64-character name and belong to one container.
	Anonymous bool   `json:"anonymous"`
	Removable bool   `json:"removable"`
	Blocked   string `json:"blocked,omitempty"`
}

// VolumeCounts head the Volumes page. Reclaimable is the size of volumes no container mounts.
type VolumeCounts struct {
	Total       int   `json:"total"`
	InUse       int   `json:"inUse"`
	Unused      int   `json:"unused"`
	Size        int64 `json:"size"`
	Reclaimable int64 `json:"reclaimable"`
}

func (s *Service) dockerVolumes(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	inv, err := s.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	// system df is the only answer with volume sizes; it can take a few seconds on a big box.
	df, err := s.engine.DiskUsage(ctx)
	if err != nil {
		return engineError(e, err)
	}
	rows := make([]DockerVolume, 0, len(df.Volumes))
	var n VolumeCounts
	for _, v := range df.Volumes {
		r := inv.volumeRow(v)
		rows = append(rows, r)
		n.Total++
		if r.Size > 0 {
			n.Size += r.Size
		}
		if r.InUse {
			n.InUse++
		} else {
			n.Unused++
			n.Reclaimable += max(r.Size, 0)
		}
	}
	slices.SortFunc(rows, func(a, b DockerVolume) int { return strings.Compare(a.Name, b.Name) })
	return e.JSON(http.StatusOK, map[string]any{"volumes": rows, "counts": n})
}

func isAnonymous(v docker.Volume) bool {
	if _, ok := v.Labels["com.docker.volume.anonymous"]; ok {
		return true
	}
	if len(v.Name) != 64 {
		return false
	}
	for _, r := range v.Name {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// DockerNetwork is a row of the Networks page.
type DockerNetwork struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Driver     string   `json:"driver"`
	Scope      string   `json:"scope"`
	Subnet     string   `json:"subnet"`
	Gateway    string   `json:"gateway"`
	Internal   bool     `json:"internal"`
	Builtin    bool     `json:"builtin"` // bridge, host and none come with the engine and can't be removed
	Containers []string `json:"containers"`
	Apps       []string `json:"apps"`
	InUse      bool     `json:"inUse"`
	Removable  bool     `json:"removable"`
	Blocked    string   `json:"blocked,omitempty"`
}

// NetworkCounts head the Networks page. Unused leaves out the engine's built-in networks.
type NetworkCounts struct {
	Total  int `json:"total"`
	InUse  int `json:"inUse"`
	Unused int `json:"unused"`
}

func (s *Service) dockerNetworks(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	inv, err := s.inventory(ctx)
	if err != nil {
		return engineError(e, err)
	}
	nets, err := s.engine.Networks(ctx)
	if err != nil {
		return engineError(e, err)
	}
	rows := make([]DockerNetwork, 0, len(nets))
	var n NetworkCounts
	for _, nw := range nets {
		r := inv.networkRow(nw)
		rows = append(rows, r)
		n.Total++
		switch {
		case r.InUse:
			n.InUse++
		case !r.Builtin:
			n.Unused++
		}
	}
	slices.SortFunc(rows, func(a, b DockerNetwork) int { return strings.Compare(a.Name, b.Name) })
	return e.JSON(http.StatusOK, map[string]any{"networks": rows, "counts": n})
}

// DFRow is one line of disk usage, as `docker system df` prints it.
type DFRow struct {
	Count       int   `json:"count"`
	Active      int   `json:"active"`
	Size        int64 `json:"size"`
	Reclaimable int64 `json:"reclaimable"`
}

// DF is the engine's disk usage by kind.
type DF struct {
	Images     DFRow `json:"images"`
	Containers DFRow `json:"containers"`
	Volumes    DFRow `json:"volumes"`
	BuildCache DFRow `json:"buildCache"`
	Total      int64 `json:"total"`
}

func (s *Service) dockerDF(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	df, err := s.engine.DiskUsage(e.Request.Context())
	if err != nil {
		return engineError(e, err)
	}
	return e.JSON(http.StatusOK, summarizeDF(df))
}

// summarizeDF follows docker system df: image size counts shared layers once (LayersSize), and reclaimable is what
// removing everything unused would free.
func summarizeDF(df docker.DiskUsage) DF {
	var out DF
	var activeImages int64
	for _, img := range df.Images {
		out.Images.Count++
		if img.Containers > 0 {
			out.Images.Active++
			activeImages += img.Size - max(img.SharedSize, 0)
		}
	}
	out.Images.Size = df.LayersSize
	out.Images.Reclaimable = max(df.LayersSize-activeImages, 0)
	for _, c := range df.Containers {
		out.Containers.Count++
		out.Containers.Size += c.SizeRw
		if c.State == "running" {
			out.Containers.Active++
		} else {
			out.Containers.Reclaimable += c.SizeRw
		}
	}
	for _, v := range df.Volumes {
		out.Volumes.Count++
		if v.UsageData == nil || v.UsageData.Size < 0 {
			continue
		}
		out.Volumes.Size += v.UsageData.Size
		if v.UsageData.RefCount > 0 {
			out.Volumes.Active++
		} else {
			out.Volumes.Reclaimable += v.UsageData.Size
		}
	}
	for _, b := range df.BuildCache {
		out.BuildCache.Count++
		out.BuildCache.Size += b.Size
		if b.InUse {
			out.BuildCache.Active++
		} else if !b.Shared {
			out.BuildCache.Reclaimable += b.Size
		}
	}
	out.Total = out.Images.Size + out.Containers.Size + out.Volumes.Size + out.BuildCache.Size
	return out
}
