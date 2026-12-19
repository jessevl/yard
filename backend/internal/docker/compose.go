// @file compose.go
// @description Groups containers into compose projects by their com.docker.compose.* labels and tells Yard's apps from the rest.
// Used by: internal/apps (apps list, unmanaged detection, adoption), internal/fakehost tests.
//
// Yard always deploys with `docker compose -p <slug> --project-directory /srv/yard/apps/<slug>`, so a
// project whose working directory is a direct child of AppsDir is one of Yard's apps. Anything else, compose project
// or plain `docker run` container, is unmanaged and offered for adoption.
package docker

import (
	"path"
	"sort"
	"strings"
)

// AppsDir is where Yard keeps one directory per app.
const AppsDir = "/srv/yard/apps"

// Labels compose v2 puts on every container it creates.
const (
	LabelProject     = "com.docker.compose.project"
	LabelService     = "com.docker.compose.service"
	LabelWorkingDir  = "com.docker.compose.project.working_dir"
	LabelConfigFiles = "com.docker.compose.project.config_files"
	LabelNumber      = "com.docker.compose.container-number"
	LabelOneoff      = "com.docker.compose.oneoff"
	// LabelVolume is on every volume compose creates: its name in the file, without the project prefix.
	LabelVolume = "com.docker.compose.volume"
	// LabelImageRef is written by a rollback pin: the tag the service's image had, since the pin runs it by image ID.
	LabelImageRef = "yard.image"
)

// Project is one compose project and the containers it has on the host, sorted by service then name.
type Project struct {
	Name       string `json:"name"`
	WorkingDir string `json:"workingDir"`
	// ConfigFiles are the compose files the project was started from, as compose recorded them.
	ConfigFiles []string `json:"configFiles"`
	// Managed is true when the project lives in Yard's apps directory.
	Managed    bool        `json:"managed"`
	Containers []Container `json:"containers"`
}

// Slug is the app's directory name for a managed project, or "" for an unmanaged one.
func (p Project) Slug() string {
	if !p.Managed {
		return ""
	}
	return path.Base(p.WorkingDir)
}

// Groups is every container on the host, sorted into compose projects and standalone containers.
type Groups struct {
	Projects   []Project   `json:"projects"`   // sorted by name
	Standalone []Container `json:"standalone"` // containers without compose labels, sorted by name
}

// Managed returns the projects that are Yard's apps.
func (g Groups) Managed() []Project { return g.filter(true) }

// Unmanaged returns the compose projects Yard did not start.
func (g Groups) Unmanaged() []Project { return g.filter(false) }

func (g Groups) filter(managed bool) []Project {
	var out []Project
	for _, p := range g.Projects {
		if p.Managed == managed {
			out = append(out, p)
		}
	}
	return out
}

// IsManagedDir reports whether a compose working directory is one of Yard's app directories: exactly
// /srv/yard/apps/<slug>. A deeper directory is not, because Yard never deploys from one.
func IsManagedDir(dir string) bool {
	if dir == "" || !strings.HasPrefix(dir, "/") {
		return false
	}
	clean := path.Clean(dir)
	parent, slug := path.Split(clean)
	return path.Clean(parent) == AppsDir && slug != "" && slug != "." && slug != ".."
}

// Group sorts containers into compose projects and standalone containers. One-off containers (`compose run`) still
// belong to their project.
func Group(cs []Container) Groups {
	byName := map[string]*Project{}
	var g Groups
	for _, c := range cs {
		name := c.Labels[LabelProject]
		if name == "" {
			g.Standalone = append(g.Standalone, c)
			continue
		}
		p := byName[name]
		if p == nil {
			p = &Project{Name: name}
			byName[name] = p
		}
		if p.WorkingDir == "" {
			p.WorkingDir = c.Labels[LabelWorkingDir]
		}
		if len(p.ConfigFiles) == 0 && c.Labels[LabelConfigFiles] != "" {
			p.ConfigFiles = strings.Split(c.Labels[LabelConfigFiles], ",")
		}
		p.Containers = append(p.Containers, c)
	}
	for _, p := range byName {
		p.Managed = IsManagedDir(p.WorkingDir)
		sort.SliceStable(p.Containers, func(i, j int) bool {
			a, b := p.Containers[i], p.Containers[j]
			if sa, sb := a.Labels[LabelService], b.Labels[LabelService]; sa != sb {
				return sa < sb
			}
			return a.Name() < b.Name()
		})
		g.Projects = append(g.Projects, *p)
	}
	sort.Slice(g.Projects, func(i, j int) bool { return g.Projects[i].Name < g.Projects[j].Name })
	sort.SliceStable(g.Standalone, func(i, j int) bool { return g.Standalone[i].Name() < g.Standalone[j].Name() })
	return g
}

// isImageID reports whether an image reference is a bare image ID ("sha256:…" or a hex ID), which is what a container
// created from a pin runs.
func isImageID(ref string) bool {
	hex := strings.TrimPrefix(ref, "sha256:")
	if len(hex) < 12 || len(hex) > 64 {
		return false
	}
	for _, r := range hex {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// ImageRef is the reference an image is known by: a container created from a rollback pin runs a bare image ID, so
// the pin's label says which tag that image had.
func ImageRef(image string, labels map[string]string) string {
	if l := labels[LabelImageRef]; l != "" && isImageID(image) {
		return l
	}
	return image
}
