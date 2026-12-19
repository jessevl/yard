// @file api.go
// @description Admin endpoints for apps and containers (docs/api/apps.md): the apps list and detail, and a container's inspect with its environment masked.
package apps

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/router"

	"yard/internal/auth"
	"yard/internal/docker"
)

// Routes registers the apps, logs, container and Docker page endpoints.
func (s *Service) Routes(rt *router.Router[*core.RequestEvent]) {
	rt.GET("/api/yard/apps", s.listHandler)
	rt.GET("/api/yard/apps/{slug}", s.getHandler)
	rt.PUT("/api/yard/apps/{slug}/icon", s.iconHandler)
	rt.POST("/api/yard/apps/{slug}/ignore", s.ignoreHandler)
	rt.DELETE("/api/yard/apps/{slug}/ignore", s.unignoreHandler)
	rt.GET("/api/yard/apps/{slug}/logs", s.logsHandler)
	rt.GET("/api/yard/apps/{slug}/logs/stream", s.streamHandler)
	rt.GET("/api/yard/containers/{id}", s.inspectHandler)
	rt.GET("/api/yard/docker/containers", s.dockerContainers)
	rt.GET("/api/yard/docker/images", s.dockerImages)
	rt.GET("/api/yard/docker/volumes", s.dockerVolumes)
	rt.GET("/api/yard/docker/networks", s.dockerNetworks)
	rt.GET("/api/yard/docker/df", s.dockerDF)
}

// engineError is the answer when Docker fails: 502, since Yard itself is fine and the engine behind it is not.
func engineError(e *core.RequestEvent, err error) error {
	return e.Error(http.StatusBadGateway, "Docker did not answer. Check that the Docker engine is running.", err)
}

func (s *Service) listHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	l, err := s.List(e.Request.Context())
	if err != nil {
		return engineError(e, err)
	}
	return e.JSON(http.StatusOK, l)
}

func (s *Service) getHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	a, err := s.Get(e.Request.Context(), e.Request.PathValue("slug"))
	if errors.Is(err, ErrNoApp) {
		return e.NotFoundError("There is no such app.", nil)
	}
	if err != nil {
		return engineError(e, err)
	}
	return e.JSON(http.StatusOK, a)
}

// Inspect is a container's inspect, trimmed to what the inspect view shows, with secrets in its environment
// masked (docker.Env).
type Inspect struct {
	ID            string                          `json:"id"`
	Name          string                          `json:"name"`
	App           string                          `json:"app,omitempty"` // slug of the app it belongs to
	Service       string                          `json:"service,omitempty"`
	System        bool                            `json:"system"` // Yard's own container
	Created       time.Time                       `json:"created"`
	Image         string                          `json:"image"`   // the reference it was created from
	ImageID       string                          `json:"imageId"` // sha256:…
	Platform      string                          `json:"platform"`
	Command       []string                        `json:"command"`
	Entrypoint    []string                        `json:"entrypoint"`
	WorkingDir    string                          `json:"workingDir"`
	User          string                          `json:"user"`
	Tty           bool                            `json:"tty"`
	State         docker.ContainerState           `json:"state"`
	RestartCount  int                             `json:"restartCount"`
	RestartPolicy docker.RestartPolicy            `json:"restartPolicy"`
	Env           docker.Env                      `json:"env"`
	Labels        map[string]string               `json:"labels"`
	Healthcheck   *docker.Healthcheck             `json:"healthcheck,omitempty"`
	Mounts        []Mount                         `json:"mounts"`
	Ports         map[string][]docker.PortBinding `json:"ports"`
	NetworkMode   string                          `json:"networkMode"`
	Networks      []InspectNetwork                `json:"networks"`
	Privileged    bool                            `json:"privileged"`
	Devices       []string                        `json:"devices"`
	Limits        Limits                          `json:"limits"`
}

// InspectNetwork is one network a container is attached to.
type InspectNetwork struct {
	Name    string   `json:"name"`
	IP      string   `json:"ip"`
	Gateway string   `json:"gateway"`
	Aliases []string `json:"aliases"`
}

// Limits are a container's resource limits; zero means none.
type Limits struct {
	MemBytes  int64   `json:"memBytes"`
	CPUs      float64 `json:"cpus"`
	PIDs      int64   `json:"pids"`
	CPUShares int64   `json:"cpuShares"`
}

func (s *Service) inspectHandler(e *core.RequestEvent) error {
	if err := auth.RequireAdmin(e); err != nil {
		return err
	}
	ctx := e.Request.Context()
	d, err := s.engine.Inspect(ctx, e.Request.PathValue("id"))
	if errors.Is(err, docker.ErrNotFound) {
		return e.NotFoundError("There is no such container.", nil)
	}
	if err != nil {
		return engineError(e, err)
	}
	v := inspectView(d)
	// The app it belongs to, from the same grouping as the apps list.
	if cs, err := s.engine.Containers(ctx); err == nil {
		groups, system := s.split(cs)
		v.System = slices.ContainsFunc(system, func(c docker.Container) bool { return c.ID == d.ID })
		for _, g := range groups {
			if slices.ContainsFunc(g.containers, func(c docker.Container) bool { return c.ID == d.ID }) {
				v.App = g.slug
			}
		}
	}
	return e.JSON(http.StatusOK, v)
}

func inspectView(d docker.ContainerDetails) Inspect {
	v := Inspect{
		ID: d.ID, Name: trimSlash(d.Name), Service: d.Config.Labels[docker.LabelService], Created: d.Created, Image: d.Config.Image,
		ImageID: d.Image, Platform: d.Platform, Command: d.Config.Cmd, Entrypoint: d.Config.Entrypoint, WorkingDir: d.Config.WorkingDir,
		User: d.Config.User, Tty: d.Config.Tty, State: d.State, RestartCount: d.RestartCount, RestartPolicy: d.HostConfig.RestartPolicy,
		Env: d.Config.Env, Labels: d.Config.Labels, Healthcheck: d.Config.Healthcheck, Ports: d.NetworkSettings.Ports,
		NetworkMode: d.HostConfig.NetworkMode, Privileged: d.HostConfig.Privileged, Mounts: make([]Mount, 0, len(d.Mounts)),
		Networks: []InspectNetwork{}, Devices: []string{},
		Limits: Limits{MemBytes: d.HostConfig.Memory, CPUs: float64(d.HostConfig.NanoCPUs) / 1e9, CPUShares: d.HostConfig.CPUShares},
	}
	if v.Env == nil {
		v.Env = docker.Env{}
	}
	if d.HostConfig.PidsLimit != nil && *d.HostConfig.PidsLimit > 0 {
		v.Limits.PIDs = *d.HostConfig.PidsLimit
	}
	if v.Limits.CPUs == 0 && d.HostConfig.CPUQuota > 0 && d.HostConfig.CPUPeriod > 0 {
		v.Limits.CPUs = float64(d.HostConfig.CPUQuota) / float64(d.HostConfig.CPUPeriod)
	}
	for _, m := range d.Mounts {
		v.Mounts = append(v.Mounts, Mount{Type: m.Type, Name: m.Name, Source: m.Source, Destination: m.Destination, RW: m.RW})
	}
	for name, n := range d.NetworkSettings.Networks {
		v.Networks = append(v.Networks, InspectNetwork{Name: name, IP: n.IPAddress, Gateway: n.Gateway, Aliases: n.Aliases})
	}
	slices.SortFunc(v.Networks, func(a, b InspectNetwork) int { return strings.Compare(a.Name, b.Name) })
	for _, dev := range d.HostConfig.Devices {
		v.Devices = append(v.Devices, dev.PathOnHost)
	}
	for _, r := range d.HostConfig.DeviceRequests {
		v.Devices = append(v.Devices, fmt.Sprintf("%s (%d)", r.Driver, r.Count))
	}
	return v
}

func trimSlash(s string) string {
	if len(s) > 0 && s[0] == '/' {
		return s[1:]
	}
	return s
}
