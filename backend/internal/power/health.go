// @file health.go
// @description What power checks after it starts the containers a restart stopped: each one must run, and become healthy when it has a health check, within a bounded wait; the ones that do not are kept, and raise the alert "Apps did not come back after the restart" until they are up again.
// Used by: power.go (resumeNow), internal/server (alert source next to host updates).
//
// Why here: power is the one place that restarts the host and starts the apps afterwards, whoever asked
// (the Power screen, a schedule, a host update). The requirement is that a restart brings every app back healthy, so
// "started" is not enough; the alert closes by itself when the containers are running and healthy again.
package power

import (
	"context"
	"strings"
	"time"

	"yard/internal/alerts"
	"yard/internal/docker"
)

// AlertKey is the alert for containers that did not come back after a restart.
const AlertKey = "host-restart:apps"

// NotBack is a container that did not run, or stayed unhealthy, after the restart.
type NotBack struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ready is true for a running container that has no health check, or whose check passes.
func ready(c docker.Container) bool {
	return c.State == "running" && (c.Health() == docker.HealthNone || c.Health() == docker.HealthHealthy)
}

// waitReady polls one container until it is ready or HealthTimeout passes.
func (s *Service) waitReady(ctx context.Context, id string) bool {
	deadline := time.Now().Add(s.opts.HealthTimeout)
	for {
		if cs, err := s.opts.Docker.Containers(ctx); err == nil {
			for _, c := range cs {
				if c.ID == id && ready(c) {
					return true
				}
			}
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(s.opts.HealthPoll):
		}
	}
}

// UpdateIssues implements the alerts' updates source: the containers a restart left down that are still not running
// healthy. A container that no longer exists counts as resolved. An error leaves the rule unevaluated.
func (s *Service) UpdateIssues() ([]alerts.UpdateIssue, error) {
	st, err := s.read()
	if err != nil || len(st.NotBack) == 0 {
		return nil, err
	}
	cs, err := s.opts.Docker.Containers(context.Background())
	if err != nil {
		return nil, err
	}
	byID := map[string]docker.Container{}
	for _, c := range cs {
		byID[c.ID] = c
	}
	var down []string
	for _, nb := range st.NotBack {
		if c, ok := byID[nb.ID]; ok && !ready(c) {
			down = append(down, nb.Name)
		}
	}
	if len(down) == 0 {
		return nil, nil
	}
	return []alerts.UpdateIssue{{Key: AlertKey, Level: alerts.LevelFailed, Link: "/apps", Immediate: true,
		Title: "Apps did not come back after the restart", Detail: strings.Join(down, ", ")}}, nil
}
