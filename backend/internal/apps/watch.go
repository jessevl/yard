// @file watch.go
// @description The Docker events watcher: turns container starts, stops, crashes, restarts and health changes into activity entries and sends fresh app summaries on apps/<slug>.
//
// The engine reports a crash and its restart as separate events (oom, die, start), and a requested stop as kill, die,
// stop. A die is therefore held for restartWindow: a start within it makes one "restarted" entry with the reason the
// container died; otherwise it becomes "stopped" or "exited". Repeats merge in the feed (activity.Window), so a crash
// loop reads as one line with a count.
package apps

import (
	"context"
	"path"
	"slices"
	"strconv"
	"sync"
	"time"

	"yard/internal/activity"
	"yard/internal/docker"
)

const (
	// restartWindow is how long a die waits for its start before it counts as a stop. The engine doubles its restart
	// delay on each crash up to one minute, so a crash loop's start can come a full minute after the die.
	restartWindow = 90 * time.Second
	// causeWindow is how long an oom or kill event stays attached to the die that follows it.
	causeWindow = time.Minute
)

// Topic is the realtime topic an app's summary is sent on when one of its containers changes.
func Topic(slug string) string { return "apps/" + slug }

// watchedActions are the container events the watcher reads.
var watchedActions = []string{"create", "start", "die", "stop", "kill", "oom", "restart", "health_status", "pause", "unpause", "destroy"}

type pendingDie struct {
	at        time.Time
	name      string
	link      string
	exitCode  int
	oom       bool
	requested bool
}

type watcher struct {
	s           *Service
	now         func() time.Time
	mu          sync.Mutex
	pending     map[string]*pendingDie
	oom         map[string]time.Time
	killed      map[string]time.Time
	health      map[string]string
	lastSeen    int64 // newest event's TimeNano
	replayUntil int64 // after a reconnect, events up to here were handled before and are skipped
}

// Watch follows the engine's events until ctx ends, reconnecting with a growing pause when the stream breaks
// (the engine restarted). flushEvery paces the check for dies nobody restarted; zero means every 5 s.
func (s *Service) Watch(ctx context.Context, flushEvery time.Duration) {
	w := &watcher{s: s, now: s.clock(), pending: map[string]*pendingDie{}, oom: map[string]time.Time{}, killed: map[string]time.Time{}, health: map[string]string{}}
	if flushEvery <= 0 {
		flushEvery = 5 * time.Second
	}
	go func() {
		t := time.NewTicker(flushEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				w.flush(ctx, false)
			}
		}
	}()
	backoff := time.Second
	for {
		f := docker.EventFilter{Types: []string{"container"}, Actions: watchedActions}
		w.mu.Lock()
		if w.lastSeen > 0 {
			f.Since, w.replayUntil = time.Unix(0, w.lastSeen), w.lastSeen
		}
		w.mu.Unlock()
		err := s.engine.Events(ctx, f, func(e docker.Event) error {
			backoff = time.Second
			w.handle(ctx, e)
			return nil
		})
		if ctx.Err() != nil {
			w.flush(context.Background(), true)
			return
		}
		s.app.Logger().Warn("Docker events stream ended; reconnecting", "error", err, "in", backoff.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, time.Minute)
	}
}

func (s *Service) clock() func() time.Time {
	if s.now != nil {
		return s.now
	}
	return time.Now
}

// who names a container for the feed and finds its app: "paperless-webserver" for a compose container, the
// container name otherwise. link and slug are empty for Yard's own containers.
func (w *watcher) who(ctx context.Context, e docker.Event) (name, slug string, g *group) {
	attrs := e.Actor.Attributes
	name = attrs["name"]
	if p, svc := attrs[docker.LabelProject], attrs[docker.LabelService]; p != "" && svc != "" {
		name = p + "-" + svc
	}
	if _, ok := attrs[LabelRunSchema]; ok || slices.Contains(systemNames, attrs["name"]) {
		return name, "", nil
	}
	// The grouping decides the slug, as in the apps list; a destroyed container is gone from it, so fall back to
	// what its labels say.
	if cs, err := w.s.engine.Containers(ctx); err == nil {
		groups, _ := w.s.split(cs)
		for _, gr := range groups {
			if slices.ContainsFunc(gr.containers, func(c docker.Container) bool { return c.ID == e.Actor.ID }) {
				return name, gr.slug, gr
			}
		}
	}
	switch {
	case docker.IsManagedDir(attrs[docker.LabelWorkingDir]):
		slug = path.Base(attrs[docker.LabelWorkingDir])
	case attrs[docker.LabelProject] != "":
		slug = attrs[docker.LabelProject]
	default:
		slug = attrs["name"]
	}
	return name, slug, nil
}

func (w *watcher) handle(ctx context.Context, e docker.Event) {
	if e.Type != "container" {
		return
	}
	// The summary is built outside the lock: it inspects the app's containers, which can take a moment.
	if slug, g, ok := w.note(ctx, e); ok && slug != "" {
		w.broadcast(ctx, slug, g)
	}
}

// note updates the watcher's state and records activity for one event. ok is false for an event already seen.
func (w *watcher) note(ctx context.Context, e docker.Event) (string, *group, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if e.TimeNano != 0 && e.TimeNano <= w.replayUntil {
		return "", nil, false
	}
	w.lastSeen = max(w.lastSeen, e.TimeNano)
	id, now := e.Actor.ID, w.now()
	name, slug, g := w.who(ctx, e)
	link := ""
	if slug != "" {
		link = "/apps/" + slug
	}
	action := e.Action
	if e.HealthStatus() != "" {
		action = "health_status"
	}
	switch action {
	case "oom":
		w.oom[id] = now
	case "kill":
		w.killed[id] = now
	case "die":
		code, _ := strconv.Atoi(e.Actor.Attributes["exitCode"])
		p := &pendingDie{at: now, name: name, link: link, exitCode: code}
		p.oom = within(w.oom, id, now)
		p.requested = within(w.killed, id, now)
		delete(w.oom, id)
		delete(w.killed, id)
		w.pending[id] = p
	case "stop":
		if p := w.pending[id]; p != nil {
			p.requested = true
		}
	case "start":
		if p := w.pending[id]; p != nil && now.Sub(p.at) <= restartWindow {
			delete(w.pending, id)
			ev := activity.Event{Kind: "container.restart", Level: activity.Info, Title: name + " restarted", Link: link}
			if crashed(p) {
				ev.Level, ev.Title = activity.Failed, name+" restarted: "+reason(p)
			}
			w.record(ev, name)
		} else {
			delete(w.pending, id)
			w.record(activity.Event{Kind: "container.start", Level: activity.Info, Title: name + " started", Link: link}, name)
		}
	case "health_status":
		st, prev := e.HealthStatus(), w.health[id]
		w.health[id] = st
		switch {
		case st == docker.HealthUnhealthy && prev != docker.HealthUnhealthy:
			w.record(activity.Event{Kind: "container.unhealthy", Level: activity.Watch, Title: name + " is unhealthy", Link: link}, name)
		case st == docker.HealthHealthy && prev == docker.HealthUnhealthy:
			w.record(activity.Event{Kind: "container.healthy", Level: activity.Info, Title: name + " is healthy again", Link: link}, name)
		}
	case "destroy":
		delete(w.health, id)
		delete(w.oom, id)
		delete(w.killed, id)
	}
	return slug, g, true
}

// within reports whether m holds a time for id no older than causeWindow.
func within(m map[string]time.Time, id string, now time.Time) bool {
	t, ok := m[id]
	return ok && now.Sub(t) <= causeWindow
}

// crashed is a die nobody asked for: out of memory, or a non-zero exit without a kill before it.
func crashed(p *pendingDie) bool { return p.oom || (!p.requested && p.exitCode != 0) }

func reason(p *pendingDie) string {
	if p.oom {
		return "out of memory (exit " + strconv.Itoa(p.exitCode) + ")"
	}
	return "exit " + strconv.Itoa(p.exitCode)
}

// flush turns dies that saw no start within restartWindow into stop or exit entries; all flushes everything.
func (w *watcher) flush(_ context.Context, all bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	for id, p := range w.pending {
		if !all && now.Sub(p.at) <= restartWindow {
			continue
		}
		delete(w.pending, id)
		switch {
		case crashed(p):
			w.record(activity.Event{Kind: "container.die", Level: activity.Failed, Title: p.name + " exited: " + reason(p), Link: p.link}, p.name)
		case p.requested:
			w.record(activity.Event{Kind: "container.stop", Level: activity.Info, Title: p.name + " stopped", Link: p.link}, p.name)
		default:
			w.record(activity.Event{Kind: "container.die", Level: activity.Info, Title: p.name + " exited", Link: p.link}, p.name)
		}
	}
}

// record writes an entry keyed by kind and container, so repeats merge.
func (w *watcher) record(ev activity.Event, name string) {
	ev.Actor = "system"
	ev.Key = ev.Kind + ":" + name
	if _, err := activity.Record(w.s.app, ev); err != nil {
		w.s.app.Logger().Error("record activity", "error", err)
	}
}

// broadcast sends the app's fresh summary to admins watching it. Nothing is read from the engine when nobody is.
func (w *watcher) broadcast(ctx context.Context, slug string, g *group) {
	topic := Topic(slug)
	if !activity.Subscribed(w.s.app, topic) {
		return
	}
	if g == nil {
		var err error
		if g, err = w.s.find(ctx, slug); err != nil {
			// The app's last container is gone: say so with an empty summary.
			activity.Broadcast(w.s.app, topic, map[string]any{"slug": slug, "removed": true})
			return
		}
	}
	activity.Broadcast(w.s.app, topic, buildApp(g, w.s.enrich(ctx, g.containers)))
}
