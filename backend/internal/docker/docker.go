// @file docker.go
// @description Yard's view of the Docker Engine: the Engine interface, the pinned API version and the error type.
// Used by: internal/apps, internal/metrics, internal/alerts, internal/fakehost (the example box), cmd/yard (wiring).
//
// Yard talks to the Engine API itself (Client, over /var/run/docker.sock) instead of using the Docker SDK: the SDK
// pulls in a large dependency tree for the dozen read endpoints Yard needs, and compose work goes through the
// `docker compose` CLI anyway. Everything above this package depends on Engine, so the example box in
// internal/fakehost can stand in for a real engine in development and tests.
package docker

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// APIVersion is the Engine API version Yard writes against and pins in every request path.
//
// 1.44 (Docker 25.0) is the oldest version that every current engine still accepts: Docker 29 raised its minimum to
// 1.44, so pinning anything older would break on new installs. Every field Yard reads exists at 1.44, and Docker 28
// serves 1.24 through 1.51. Engines older than Docker 25 are refused with a clear error (CheckVersion).
const APIVersion = "1.44"

// DefaultSocket is where the host's engine listens; the Yard container mounts it at the same path.
const DefaultSocket = "/var/run/docker.sock"

// Engine is the part of the Docker Engine API that Yard uses. Client implements it against a real engine;
// internal/fakehost implements it for the example box.
//
// Streaming calls (StreamStats, Events, Logs with Follow) block, call fn for each item and return when the stream
// ends, fn returns an error, or ctx is cancelled (then the error matches ctx.Err() under errors.Is).
type Engine interface {
	// Controller is the writing half: start, stop, restart, remove, create and exec.
	Controller
	// Cleaner is the inspect and removal half for images, networks and volumes (clean.go).
	Cleaner
	// Version reports the engine's version and API range (GET /version).
	Version(ctx context.Context) (Version, error)
	// Info reports the host as the engine sees it: OS, CPUs, memory, counts (GET /info).
	Info(ctx context.Context) (Info, error)
	// Containers lists every container, running or not (GET /containers/json?all=1).
	Containers(ctx context.Context) ([]Container, error)
	// Inspect returns one container's full state (GET /containers/{id}/json).
	Inspect(ctx context.Context, id string) (ContainerDetails, error)
	// Stats returns one stats sample with its previous CPU sample filled in (GET /containers/{id}/stats?stream=0).
	Stats(ctx context.Context, id string) (Stats, error)
	// StatsNow returns one sample at once, without the previous CPU sample (GET /containers/{id}/stats?stream=0&one-shot=1,
	// API 1.41+). The caller computes CPU from its own earlier sample; Stats waits about a second for the engine to.
	StatsNow(ctx context.Context, id string) (Stats, error)
	// StreamStats calls fn with a sample about every second (GET /containers/{id}/stats?stream=1).
	StreamStats(ctx context.Context, id string, fn func(Stats) error) error
	// Events calls fn for each engine event that matches f (GET /events).
	Events(ctx context.Context, f EventFilter, fn func(Event) error) error
	// Logs calls fn for each log line of a container (GET /containers/{id}/logs).
	Logs(ctx context.Context, id string, o LogOptions, fn func(LogLine) error) error
	// Images lists the images on the host (GET /images/json).
	Images(ctx context.Context) ([]Image, error)
	// Volumes lists the volumes on the host (GET /volumes).
	Volumes(ctx context.Context) ([]Volume, error)
	// Networks lists the networks on the host (GET /networks).
	Networks(ctx context.Context) ([]Network, error)
	// DiskUsage reports space used by images, containers, volumes and build cache (GET /system/df).
	DiskUsage(ctx context.Context) (DiskUsage, error)
}

// ErrNotFound matches (errors.Is) an APIError with status 404: no such container, image or volume.
var ErrNotFound = errors.New("not found")

// APIError is an error answer from the engine: its HTTP status and the {"message": …} it sent.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message == "" {
		return fmt.Sprintf("docker engine: %d %s", e.Status, http.StatusText(e.Status))
	}
	return fmt.Sprintf("docker engine: %d: %s", e.Status, e.Message)
}

// Is lets callers write errors.Is(err, docker.ErrNotFound).
func (e *APIError) Is(target error) bool {
	return target == ErrNotFound && e.Status == http.StatusNotFound
}

// CheckVersion refuses an engine whose newest API version is older than APIVersion, with a message a person can act on.
func CheckVersion(v Version) error {
	if v.APIVersion == "" {
		return fmt.Errorf("docker engine %s did not report its API version", v.Version)
	}
	if compareAPI(v.APIVersion, APIVersion) < 0 {
		return fmt.Errorf("docker engine %s speaks API %s; Yard needs API %s (Docker 25 or newer)", v.Version, v.APIVersion, APIVersion)
	}
	return nil
}

// compareAPI compares two "major.minor" API versions numerically ("1.9" < "1.44").
func compareAPI(a, b string) int {
	pa, pb := strings.SplitN(a, ".", 2), strings.SplitN(b, ".", 2)
	for i := 0; i < 2; i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}
