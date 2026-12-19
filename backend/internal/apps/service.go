// @file service.go
// @description The apps service: reads containers from the engine, adds inspect details and usage, and builds the app views.
// Used by: internal/server (wiring), the apps API and the events watcher in this package.
package apps

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/diskguard"
	"yard/internal/docker"
)

// Sample is a container's latest CPU (share of the whole machine, 0–100) and memory without page cache.
type Sample struct {
	CPUPercent float64
	MemBytes   uint64
}

// StatsSource gives the latest sample per container, as internal/metrics collects them. ok is false when it has none.
type StatsSource interface {
	ContainerLatest(id string) (Sample, bool)
}

// StatsFunc adapts a function to StatsSource, so the wiring can convert another package's sample type.
type StatsFunc func(id string) (Sample, bool)

// ContainerLatest implements StatsSource.
func (f StatsFunc) ContainerLatest(id string) (Sample, bool) { return f(id) }

// ErrNoApp is returned for a slug no app has.
var ErrNoApp = errors.New("no such app")

// parallel bounds the inspect and stats calls made at once, so a box with 80 containers doesn't open 80 connections.
const parallel = 8

// Service builds apps from the engine.
type Service struct {
	app    core.App
	engine docker.Engine
	stats  StatsSource
	now    func() time.Time // nil means time.Now; tests set a fixed clock
	guard  diskguard.Func   // the missing-disk check behind the "waiting" state; nil means none
}

// SetDiskGuard sets the check that turns an app stopped by a missing disk into "waiting". Call it before serving.
func (s *Service) SetDiskGuard(f diskguard.Func) { s.guard = f }

// New returns the service. stats may be nil: then each running container gets a one-shot sample from the engine,
// which is slower (the engine waits for a second CPU reading) but needs no collector.
func New(app core.App, engine docker.Engine, stats StatsSource) *Service {
	return &Service{app: app, engine: engine, stats: stats}
}

// List returns every app, Yard's own containers, and the filter counts.
func (s *Service) List(ctx context.Context) (List, error) {
	cs, err := s.engine.Containers(ctx)
	if err != nil {
		return List{}, fmt.Errorf("list containers: %w", err)
	}
	groups, system := s.split(cs)
	all := append([]docker.Container(nil), system...)
	for _, g := range groups {
		all = append(all, g.containers...)
	}
	info := s.enrich(ctx, all)
	l := List{Apps: make([]App, 0, len(groups)), System: make([]Container, 0, len(system))}
	for _, g := range groups {
		l.Apps = append(l.Apps, buildApp(g, info))
	}
	for _, c := range system {
		l.System = append(l.System, containerView(c, info[c.ID]))
	}
	sortApps(l.Apps)
	s.markIgnored(l.Apps)
	l.Counts, l.Totals = countsOf(l.Apps)
	return l, nil
}

// Get returns one app with the detail fields (mounts, networks) filled in. Only its containers are inspected.
func (s *Service) Get(ctx context.Context, slug string) (App, error) {
	g, err := s.find(ctx, slug)
	if err != nil {
		return App{}, err
	}
	info := s.enrich(ctx, g.containers)
	a := buildApp(g, info)
	for i := range a.Containers {
		e := info[a.Containers[i].ID]
		c := g.containers[i]
		mounts := c.Mounts
		if e.ok {
			mounts = e.details.Mounts
		}
		a.Containers[i].Mounts = make([]Mount, 0, len(mounts))
		for _, m := range mounts {
			a.Containers[i].Mounts = append(a.Containers[i].Mounts, Mount{Type: m.Type, Name: m.Name, Source: m.Source, Destination: m.Destination, RW: m.RW})
		}
		a.Containers[i].Files = filesLabel(c.Labels)
		for name := range c.NetworkSettings.Networks {
			a.Containers[i].Networks = append(a.Containers[i].Networks, name)
		}
		slices.Sort(a.Containers[i].Networks)
	}
	return a, nil
}

// find returns the group with the slug, without inspecting anything.
func (s *Service) find(ctx context.Context, slug string) (*group, error) {
	cs, err := s.engine.Containers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	groups, _ := s.split(cs)
	for _, g := range groups {
		if g.slug == slug {
			return g, nil
		}
	}
	return nil, ErrNoApp
}

// enrich inspects every container and samples the running ones, at most parallel at a time. A failed inspect or
// sample leaves that part out: one container removed mid-request must not fail the whole list.
func (s *Service) enrich(ctx context.Context, cs []docker.Container) map[string]enriched {
	out := make(map[string]enriched, len(cs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, parallel)
	for _, c := range cs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			var e enriched
			if d, err := s.engine.Inspect(ctx, c.ID); err == nil {
				e.details, e.ok = d, true
			}
			if c.State == "running" {
				e.usage = s.sample(ctx, c.ID)
			}
			mu.Lock()
			out[c.ID] = e
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

func (s *Service) sample(ctx context.Context, id string) *Usage {
	if s.stats != nil {
		if smp, ok := s.stats.ContainerLatest(id); ok {
			return &Usage{CPUPercent: smp.CPUPercent, MemBytes: smp.MemBytes}
		}
		return nil
	}
	st, err := s.engine.Stats(ctx, id)
	if err != nil {
		return nil
	}
	u := docker.Summarize(st)
	return &Usage{CPUPercent: u.SharePercent, MemBytes: u.MemoryUsed}
}

// Waiting returns the apps that wait for a disk, for the alert (internal/alerts).
func (s *Service) Waiting(ctx context.Context) ([]App, error) {
	l, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	var out []App
	for _, a := range l.Apps {
		if a.State == Waiting {
			out = append(out, a)
		}
	}
	return out, nil
}
