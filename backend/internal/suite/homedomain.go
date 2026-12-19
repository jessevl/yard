// @file homedomain.go
// @description The home domain as the suite apps see it. One source of truth for an app's public address (AppAddress): https://<app>.<home domain> while a domain is set, else its own name (https://<app>.local, or the address it was installed with). It feeds <PREFIX>_PUBLIC_URL, <PREFIX>_SUITE_APPS, the Yard address <PREFIX>_YARD_URL (https://yard.<domain>). Setting, changing or removing the domain changes these values, which needs the apps recreated; that never happens by itself: HomeAppsPending lists the apps whose .env differs and ApplyHomeApps starts one job that recreates them one at a time (POST /api/yard/network/home-domain/apply-apps). The automatic sync (suiteapps.go) leaves such an app alone until then.
// Used by: install.go, suiteapps.go, access.go (both names accepted for sign-in), internal/network (status and the apply endpoint), internal/server.
package suite

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"ganigeorgiev.com/pocketbase/dbx"

	"yard/internal/audit"
	"yard/internal/deploy"
	"yard/internal/jobs"
	"yard/internal/network"
)

// JobHomeApps is the kind of the job that gives the apps the names of the home domain.
const JobHomeApps = "suite.home-apps"

// PendingApp is an app whose environment differs from what it would get now.
// PendingApp is network.HomeAppPending.
type PendingApp = network.HomeAppPending

// SetHomeDomain connects the service to the home domain setting. Without it no domain is ever set.
func (s *Service) SetHomeDomain(f func() string) { s.opts.HomeDomain = f }

func (s *Service) homeDomain() string {
	if s.opts.HomeDomain == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(s.opts.HomeDomain()))
}

// routeLabel is the prefix the person chose for the app's .local route (photos of photos.local), which gives both
// photos.local and photos.<domain>; the app's id when it has no .local route.
func (s *Service) routeLabel(app, fallback string) string {
	if recs, err := s.app.FindRecordsByFilter("routes", "app = {:app}", "host", 0, 0, dbx.Params{"app": app}); err == nil {
		for _, r := range recs {
			if l := network.HomeLabel(r.GetString("host")); l != "" {
				return l
			}
		}
	}
	return fallback
}

func hostOf(addr string) string {
	u, err := url.Parse(strings.TrimSpace(addr))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

// AppAddress is the address the app should be given: https://<app>.<domain> with a home domain. Without one it is the
// address the app has, except one that is a name under the domain it was last given (told by its <PREFIX>_YARD_URL,
// https://yard.<domain>): that goes back to https://<app>.local. A custom address (one given at install) stays.
func (s *Service) AppAddress(a App) string {
	if d := s.homeDomain(); d != "" {
		return "https://" + s.routeLabel(a.ID, a.ID) + "." + d
	}
	local := "https://" + s.routeLabel(a.ID, a.ID) + ".local"
	cur, ok, err := s.deploy.EnvValue(a.ID, a.publicURLVar())
	cur = strings.TrimRight(strings.TrimSpace(cur), "/")
	if err != nil || !ok || cur == "" {
		return local
	}
	if yard, ok, _ := s.deploy.EnvValue(a.ID, a.yardURLVar()); ok {
		if _, dom, found := strings.Cut(hostOf(yard), "."); found && dom != "local" && hostOf(cur) == s.routeLabel(a.ID, a.ID)+"."+dom {
			return local
		}
	}
	return cur
}

// newAddress is the address an app gets at install: its usual name, or the one FreeHost gives when another server on the
// network already answers that. The app is told its address before it starts, so the name is picked here and the route
// follows it (RouteHost).
func (s *Service) newAddress(ctx context.Context, a App) (string, error) {
	if s.opts.FreeHost == nil || s.routeLabel(a.ID, "") != "" {
		return s.AppAddress(a), nil
	}
	host, err := s.opts.FreeHost(ctx, a.ID)
	if errors.Is(err, network.ErrConflict) {
		return "", &Problem{fmt.Sprintf("Another device on your network already uses the names Yard would give %s. Change this server's name under Host, then try again.", a.Name)}
	}
	if err != nil {
		return "", fmt.Errorf("pick a name for %s: %w", a.Name, err)
	}
	if d := s.homeDomain(); d != "" {
		return "https://" + network.HomeHostOf(host, d), nil
	}
	return "https://" + host, nil
}

// RouteHost is the .local name the route of a suite app should get, so it matches the address the app was given; "" for
// an app that is not the suite's or that was given an address of its own.
func (s *Service) RouteHost(slug string) string {
	a, ok := Find(slug)
	if !ok {
		return ""
	}
	addr, ok, err := s.deploy.EnvValue(a.ID, a.publicURLVar())
	if err != nil || !ok {
		return ""
	}
	host := hostOf(addr)
	if d := s.homeDomain(); d != "" {
		if label, under := strings.CutSuffix(host, "."+d); under && !strings.Contains(label, ".") {
			return label + ".local"
		}
	}
	if label := network.HomeLabel(host); label != "" && !strings.Contains(label, ".") {
		return host
	}
	return ""
}

// addressStale reports whether the app's public address is not the one it should have now.
func (s *Service) addressStale(a App) bool {
	if cur, ok, err := s.deploy.EnvValue(a.ID, a.publicURLVar()); err == nil && ok && strings.TrimRight(cur, "/") != s.AppAddress(a) {
		return true
	}
	return false
}

// homeCurrent reports whether the deployed app already has every value it would get now.
func (s *Service) homeCurrent(a App) (bool, error) {
	if s.addressStale(a) {
		return false, nil
	}
	return s.suiteAppsCurrent(a, s.suiteAppsValue(a))
}

// HomeAppsPending lists the deployed apps whose environment differs from what they would get now, in the suite's order.
func (s *Service) HomeAppsPending() []network.HomeAppPending {
	out := []network.HomeAppPending{}
	for _, a := range Apps {
		if state, installed := s.deploy.State(a.ID); !installed || state != deploy.StateDeployed {
			continue
		}
		same, err := s.homeCurrent(a)
		if err != nil {
			s.app.Logger().Error("home domain: read the files", "app", a.ID, "error", err)
			continue
		}
		if !same {
			out = append(out, network.HomeAppPending{App: a.ID, Name: a.Name})
		}
	}
	return out
}

// ApplyHomeApps starts the job that recreates the pending apps one at a time and returns its id. With nothing pending
// the job finishes at once.
func (s *Service) ApplyHomeApps(actor string) (string, error) {
	pending := s.HomeAppsPending()
	ids := make([]string, 0, len(pending))
	for _, p := range pending {
		ids = append(ids, p.App)
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: JobHomeApps, Target: "suite", Detail: map[string]any{"apps": ids, "domain": s.homeDomain()}}); err != nil {
		return "", err
	}
	job, err := s.jobs.Start(actor, JobHomeApps, "suite:home-domain", s.homeAppsJob(actor))
	if err != nil {
		return "", fmt.Errorf("queue the app names change: %w", err)
	}
	return job.ID, nil
}

func (s *Service) homeAppsJob(actor string) jobs.Func {
	return func(ctx context.Context, j *jobs.Job) error {
		pending := s.HomeAppsPending()
		if len(pending) == 0 {
			j.Logf("Every app already has its names.")
			return nil
		}
		for i, p := range pending {
			a, _ := Find(p.App)
			j.Progress(float64(i*100/len(pending)), "Giving "+a.Name+" its new names")
			if err := s.applyHomeApp(ctx, j, actor, a); err != nil {
				return fmt.Errorf("%s: %w", a.Name, err)
			}
		}
		j.Progress(100, "Done")
		return nil
	}
}

// applyHomeApp rewrites one app's values and recreates it.
func (s *Service) applyHomeApp(ctx context.Context, j *jobs.Job, actor string, a App) error {
	yard := s.yardAddress()
	value := s.suiteAppsValue(a)
	change := deploy.Change{Compose: func(t string) string {
		if a.SuiteAppsVar != "" {
			t = suiteAppsCompose(a, t, value)
		}
		return s.managedCompose(a, t, yard)
	}}
	change.Set = append(change.Set, deploy.EnvEntry{Name: a.publicURLVar(), Value: s.AppAddress(a)})
	managed, err := s.managedEntries(a, yard)
	if err != nil {
		return err
	}
	change.Set = append(change.Set, managed...)
	switch {
	case a.SuiteAppsVar == "":
	case value == "":
		change.Remove = []string{a.SuiteAppsVar}
	default:
		change.Set = append(change.Set, deploy.EnvEntry{Name: a.SuiteAppsVar, Value: value})
	}
	return s.deploy.Reconfigure(ctx, j, actor, a.ID, change)
}
