// @file suiteapps.go
// @description The addresses of the apps an app links to (App.SuiteAppsVar: <PREFIX>_SUITE_APPS, which the app switcher in every suite app's rail). The value is "Name=https://address" pairs separated by commas: Yard first (Options.YardAddress, https://<host name>.local, left out when Yard cannot tell), then one for every other installed suite app in the suite's order, with its <PREFIX>_PUBLIC_URL as written in its .env (the address the app itself was given). It is written at install, and kept current: after any suite app is deployed (an install, an edit that may change its address, a retry) or removed, Sync compares the value with the one in the app's .env and, when they differ, starts one audited job that rewrites the compose line and .env through deploy.Reconfigure and recreates the app, like the database admin switch. SyncAll does that for every installed app, once at start (apps installed before the variable existed get it) and after Yard's host name changed. With nothing to list the line and the variable are taken out, because Yard refuses a variable with no value.
// The same job also keeps <PREFIX>_YARD_URL and <PREFIX>_SUITE_SECRET (managed.go): once Yard knows its address, an app that lacks them gets both, and YARD_URL follows a changed address; the secret is made once and never replaced.
// Used by: install.go, internal/server (the deploy hooks call Sync; start and a host name change call SyncAll).
package suite

import (
	"context"
	"fmt"
	"strings"
	"time"

	"yard/internal/audit"
	"yard/internal/deploy"
	"yard/internal/jobs"
)

// JobSuiteApps is the kind of the job that brings the variable up to date.
const JobSuiteApps = "suite.suite-apps"

// usableAddress reports whether addr can go into the value: http(s), and no comma (the pair separator) or space.
func usableAddress(addr string) bool {
	return !strings.ContainsAny(addr, ", \t") && (strings.HasPrefix(addr, "https://") || strings.HasPrefix(addr, "http://"))
}

// yardLabel is the prefix of Yard's own local name (orchard of orchard.local), which names it under the domain too.
func (s *Service) yardLabel() string {
	if s.opts.YardAddress != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if h := hostOf(s.opts.YardAddress(ctx)); h != "" {
			return strings.SplitN(h, ".", 2)[0]
		}
	}
	return "yard"
}

// yardAddress is the address the household opens Yard at (https://<host name>.local, as the Network page shows it), or
// "" when Yard does not know it: the value then leaves Yard out rather than guess.
func (s *Service) yardAddress() string {
	if d := s.homeDomain(); d != "" {
		return "https://" + s.yardLabel() + "." + d
	}
	if s.opts.YardAddress == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addr := strings.TrimRight(strings.TrimSpace(s.opts.YardAddress(ctx)), "/")
	if !usableAddress(addr) {
		return ""
	}
	return addr
}

// suiteAppsValue is the value the app should hold now: Yard, then every other installed suite app with a usable
// address. An address that is not http(s) or holds a comma is left out rather than passed on broken.
func (s *Service) suiteAppsValue(a App) string {
	var pairs []string
	if yard := s.yardAddress(); yard != "" {
		pairs = append(pairs, "Yard="+yard)
	}
	for _, o := range Apps {
		if o.ID == a.ID {
			continue
		}
		if _, installed := s.deploy.State(o.ID); !installed {
			continue
		}
		addr := s.AppAddress(o)
		if !usableAddress(addr) {
			continue
		}
		pairs = append(pairs, o.Name+"="+addr)
	}
	return strings.Join(pairs, ",")
}

// suiteAppsCompose is the compose file with the variable's line when there is a value, and without it when there is
// none.
func suiteAppsCompose(a App, text, value string) string {
	if value == "" {
		return withoutEnvLines(text, a.SuiteAppsVar)
	}
	return WithEnvLines(text, a.SuiteAppsVar)
}

// suiteAppsCurrent reports whether the installed app's files already say what Yard wants: the suite-apps line in its
// compose file and the variable in its .env when there is a value, neither when there is none, the managed variables
// of managed.go and Compass's part (compass.go).
func (s *Service) suiteAppsCurrent(a App, value string) (bool, error) {
	same, err := s.suiteAppsBaseCurrent(a, value)
	if err != nil || !same {
		return same, err
	}
	text, err := s.deploy.ComposeText(a.ID)
	if err != nil {
		return false, err
	}
	return s.compassCurrent(a, text, hasEnvLine(text))
}

// hasEnvLine tells whether the compose text has a variable's `NAME: ${NAME}` line.
func hasEnvLine(text string) func(string) bool {
	return func(name string) bool {
		for _, l := range strings.Split(text, "\n") {
			if strings.TrimSpace(l) == name+": ${"+name+"}" {
				return true
			}
		}
		return false
	}
}

// suiteAppsBaseCurrent is suiteAppsCurrent without Compass's part.
func (s *Service) suiteAppsBaseCurrent(a App, value string) (bool, error) {
	text, err := s.deploy.ComposeText(a.ID)
	if err != nil {
		return false, err
	}
	has := hasEnvLine(text)
	got, ok, err := s.deploy.EnvValue(a.ID, a.SuiteAppsVar)
	if err != nil {
		return false, err
	}
	if value == "" {
		if has(a.SuiteAppsVar) || ok {
			return false, nil
		}
	} else if !(has(a.SuiteAppsVar) && ok && got == value) {
		return false, nil
	}
	return s.managedCurrent(a, has)
}

// Sync starts, for every installed app that links to the others, the job that brings its value up to date, when its
// files say something else. It runs after a deploy or removal of a suite app (slug), so it never recreates an app for
// a change elsewhere, and does nothing for an app whose last deploy failed: its own retry calls Sync again. A problem
// is logged, never returned: the deploy or removal that called it has already happened.
func (s *Service) Sync(actor, slug string) {
	if _, ok := Find(slug); !ok {
		return
	}
	for _, a := range Apps {
		s.syncApp(actor, a, slug)
	}
	// People follow the app: the owner's rows follow what is installed, and an app that is up gets its people.
	// A fresh install waits for its claim: the owner exists only after it (claimJob reconciles then).
	s.ensureOwnerRows()
	// A Drift deployed again loses a separate document server if its file still has one (officeremoved.go).
	if slug == officeApp {
		s.RemoveFormerOffice(actor)
	}
	if a, _ := Find(slug); a.ID != "" {
		if st, ok := s.deploy.State(a.ID); ok && st == deploy.StateDeployed && s.claimStatus(a.ID) != "pending" {
			s.ReconcileApp(a)
		}
	}
}

// SyncAll is Sync for every installed app, whatever changed: Yard calls it once at start, so an app installed before
// it had the variable gets it, and after its host name changed. It does nothing when Yard cannot tell its own address
// now, so a failed read never recreates every app to take Yard out of the list.
func (s *Service) SyncAll(actor string) {
	// Before the address check: taking the document server out of Drift (officeremoved.go) needs no address.
	s.RemoveFormerOffice(actor)
	if s.opts.YardAddress != nil && s.yardAddress() == "" {
		s.app.Logger().Warn("suite apps: Yard's address is not known; the apps keep what they have")
		return
	}
	for _, a := range Apps {
		s.syncApp(actor, a, "start")
	}
}

// syncApp queues the job for one app when its files say something else than the value. after names what changed.
func (s *Service) syncApp(actor string, a App, after string) { s.syncAppWith(actor, a, after, false) }

// syncAppWith is syncApp; renew also asks Compass for a new token for the app (compass.go), whatever the files say.
func (s *Service) syncAppWith(actor string, a App, after string, renew bool) {
	if a.SuiteAppsVar == "" {
		return
	}
	if state, installed := s.deploy.State(a.ID); !installed || state == deploy.StateFailed {
		return
	}
	// An app whose address is not the one it should have (the home domain was set, changed or removed) waits for the
	// person to apply it (homedomain.go): nothing here recreates it behind their back.
	if s.addressStale(a) {
		return
	}
	// A change Compass asks for would start an app the person stopped: it waits until the app runs again.
	if after == afterCompass && !s.appRunning(context.Background(), a.ID) {
		return
	}
	value := s.suiteAppsValue(a)
	if same, err := s.suiteAppsCurrent(a, value); err != nil || (same && !renew) {
		if err != nil {
			s.app.Logger().Error("suite apps: read the files", "app", a.ID, "error", err)
		}
		return
	}
	_, compassOn := s.compassWant(a)
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: JobSuiteApps, Target: "app:" + a.ID, Detail: map[string]any{"app": a.ID, "after": after, "suiteApps": value, "compass": compassOn, "compassRenew": renew}}); err != nil {
		s.app.Logger().Error("suite apps: audit", "app", a.ID, "error", err)
		return
	}
	if _, err := s.jobs.Start(actor, JobSuiteApps, "app:"+a.ID, s.suiteAppsJob(actor, a, after, renew)); err != nil {
		s.app.Logger().Error("suite apps: queue the job", "app", a.ID, "error", err)
	}
}

// suiteAppsJob works the value out again when it runs (it may have queued behind other jobs on the app), and changes
// nothing when the files already say it or the app is not deployed. A run Compass asked for (after) also changes
// nothing while the app is stopped. Other runs still recreate a stopped app, as they always have (known-issues).
func (s *Service) suiteAppsJob(actor string, a App, after string, renew bool) jobs.Func {
	name := a.SuiteAppsVar
	return func(ctx context.Context, j *jobs.Job) error {
		if state, installed := s.deploy.State(a.ID); !installed || state != deploy.StateDeployed {
			j.Logf("%s is not running; it is given the other apps' addresses when it is deployed again.", a.Name)
			return nil
		}
		if after == afterCompass && !s.appRunning(ctx, a.ID) {
			j.Logf("%s is stopped; it is connected to Compass, or taken off it, when it runs again.", a.Name)
			return nil
		}
		value := s.suiteAppsValue(a)
		same, err := s.suiteAppsCurrent(a, value)
		if err != nil {
			return fmt.Errorf("read the files of %s: %w", a.Name, err)
		}
		if same && !renew {
			j.Logf("%s already has the other apps' addresses.", a.Name)
			return nil
		}
		// Compass's part (compass.go): its address, a token and the private network, or none of them.
		compassEdit, compassSet, compassRemove, compassOK := s.compassChange(ctx, a, renew)
		if !compassOK {
			j.Logf("Compass cannot make a token for %s now; %s gets one when Compass answers.", a.Name, a.Name)
			if base, err := s.suiteAppsBaseCurrent(a, value); err != nil || base {
				return err
			}
			compassEdit = func(t string) string { return t }
		}
		yard := s.yardAddress()
		change := deploy.Change{Compose: func(t string) string { return compassEdit(s.managedCompose(a, suiteAppsCompose(a, t, value), yard)) }}
		managed, err := s.managedEntries(a, yard)
		if err != nil {
			return err
		}
		change.Set = append(change.Set, managed...)
		change.Set = append(change.Set, compassSet...)
		change.Remove = append(change.Remove, compassRemove...)
		if _, on := s.compassWant(a); compassOK {
			if on {
				j.Logf("Connecting %s to Compass.", a.Name)
			} else if len(compassRemove) > 0 {
				j.Logf("%s is not connected to Compass.", a.Name)
			}
		}
		if value == "" {
			j.Progress(10, "Nothing to list: taking the addresses out of "+a.Name)
			change.Remove = append(change.Remove, name)
		} else {
			j.Progress(10, "Giving "+a.Name+" the apps' addresses")
			j.Logf("%s=%s", name, value)
			change.Set = append(change.Set, deploy.EnvEntry{Name: name, Value: value})
		}
		if err := s.deploy.Reconfigure(ctx, j, actor, a.ID, change); err != nil {
			return err
		}
		if _, on := s.compassWant(a); compassOK && !on {
			s.dropCompassNetwork(ctx, a)
		}
		return nil
	}
}
