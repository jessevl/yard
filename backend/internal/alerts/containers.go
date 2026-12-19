// @file containers.go
// @description Container health for the container_unhealthy rule: when each container went bad (unhealthy or restarting), from polling the engine and from its health_status events.
//
// A crash-looping container flips between restarting and a few seconds of running, so a container without a health
// check only counts as recovered after it has stayed running for settleTime; otherwise a poll that lands in the
// running window would restart the 2-minute clock forever. A passing health check counts at once.
package alerts

import (
	"context"
	"fmt"
	"time"

	"yard/internal/docker"
)

// settleTime is how long a container without a health check must stay running before it counts as recovered.
const settleTime = time.Minute

// tracked is what the engine remembers about one container, by name (names survive re-creation, IDs don't).
type tracked struct {
	name, slug string
	reason     string // "unhealthy" or "restarting"
	badSince   time.Time
	goodSince  time.Time // first poll in a row that saw it running without a health check, while bad
}

type verdict int

const (
	bad      verdict = iota // restarting or failing its health check
	good                    // healthy, or deliberately not running
	settling                // running without a health check: good once it lasts
	unsure                  // health check still starting: changes nothing
)

func classify(state, health string) (verdict, string) {
	switch {
	case state == "restarting":
		return bad, "restarting"
	case health == docker.HealthUnhealthy:
		return bad, "unhealthy"
	case health == docker.HealthStarting:
		return unsure, ""
	case state == "running" && health == docker.HealthNone:
		return settling, ""
	}
	// Healthy, or exited, created, paused, dead: a stopped container is a person's choice or another rule's concern.
	return good, ""
}

// slugOf is the app a container belongs to: its compose project (Yard's app slug), else its own name.
func slugOf(name string, labels map[string]string) string {
	if p := labels[docker.LabelProject]; p != "" {
		return p
	}
	return name
}

// apply records one observation of a container at t.
func (t *tracked) apply(v verdict, reason string, at time.Time) {
	switch v {
	case bad:
		if t.badSince.IsZero() || t.badSince.After(at) {
			t.badSince = at
		}
		t.reason = reason
		t.goodSince = time.Time{}
	case good:
		t.badSince, t.goodSince = time.Time{}, time.Time{}
	case settling:
		if t.badSince.IsZero() {
			return
		}
		if t.goodSince.IsZero() {
			t.goodSince = at
		}
		if at.Sub(t.goodSince) >= settleTime {
			t.badSince, t.goodSince = time.Time{}, time.Time{}
		}
	}
}

// observe applies one poll of the engine; containers that are gone are forgotten (and their alerts resolve).
func (e *Engine) observe(list []docker.Container, now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	seen := make(map[string]bool, len(list))
	for _, c := range list {
		name := c.Name()
		seen[name] = true
		t := e.containers[name]
		if t == nil {
			t = &tracked{name: name}
			e.containers[name] = t
		}
		t.slug = slugOf(name, c.Labels)
		v, reason := classify(c.State, c.Health())
		t.apply(v, reason, now)
	}
	for name := range e.containers {
		if !seen[name] {
			delete(e.containers, name)
		}
	}
}

// onEvent applies a health_status event, which can arrive between polls.
func (e *Engine) onEvent(ev docker.Event) {
	status := ev.HealthStatus()
	name := ev.Actor.Attributes["name"]
	if status == "" || name == "" {
		return
	}
	at := ev.When()
	if now := e.now(); at.After(now) || at.IsZero() {
		at = now
	}
	e.mu.Lock()
	t := e.containers[name]
	if t == nil {
		t = &tracked{name: name, slug: slugOf(name, ev.Actor.Attributes)}
		e.containers[name] = t
	}
	v, reason := classify("running", status)
	t.apply(v, reason, at)
	e.mu.Unlock()
	e.Poke()
}

// containerCandidates are the containers that have been bad for at least the rule's duration.
func (e *Engine) containerCandidates(r Rule, now time.Time) []candidate {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []candidate
	for _, t := range e.containers {
		if t.badSince.IsZero() || now.Sub(t.badSince) < r.forDuration() {
			continue
		}
		c := candidate{rule: RuleContainer, key: "container:" + t.name, level: LevelFailed, link: "/apps/" + t.slug}
		since := now.Sub(t.badSince).Round(time.Minute)
		if since < time.Minute {
			since = time.Minute
		}
		if t.reason == "restarting" {
			c.title = t.name + " keeps restarting"
			c.detail = fmt.Sprintf("The container has been restarting for %s.", minutes(since))
		} else {
			c.title = t.name + " is unhealthy"
			c.detail = fmt.Sprintf("The container's health check has been failing for %s.", minutes(since))
		}
		if t.slug != t.name {
			c.detail += " It belongs to " + t.slug + "."
		}
		out = append(out, c)
	}
	return out
}

func minutes(d time.Duration) string {
	n := int(d / time.Minute)
	if n == 1 {
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", n)
}

// watchEvents follows the engine's health_status events until ctx ends, reconnecting after a pause when the stream
// breaks (the engine restarting, for one).
func (e *Engine) watchEvents(ctx context.Context) {
	f := docker.EventFilter{Types: []string{"container"}, Actions: []string{"health_status"}}
	for {
		err := e.opts.Docker.Events(ctx, f, func(ev docker.Event) error {
			e.onEvent(ev)
			return nil
		})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			e.app.Logger().Warn("alerts: docker events stream ended", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}
