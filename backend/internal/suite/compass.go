// @file compass.go
// @description What a suite app is given of Compass, the suite's local AI companion (docs/api/compass.md): <PREFIX>_COMPASS_URL (http://compass:8040), its own <PREFIX>_COMPASS_TOKEN (sealed like the suite secret) and its own private network with Compass, yard-compass-<app>. They are added at install and, for an installed app, by the same job that keeps SUITE_APPS current (suiteapps.go), whenever Compass is on and the app's switch in Settings, Compass is on; they are taken out again (lines, variables and network) when Compass or the app's switch goes off, and the network is removed once the app no longer names it. A run Compass asks for leaves a stopped app alone. The network is made (and Compass joined to it) just before any compose up of an app whose file names it (PrepareUp). A compose file whose networks Yard cannot edit safely is left as it is, counts as current and is shown with the reason. The token is made through Compass's admin API (the Compass interface, internal/compass implements it) only when the app has none or Yard asks for a new one; while Compass cannot answer, an app that has no token yet is left as it is and is given one when Compass is up (compass calls SyncCompass).
// Used by: install.go, suiteapps.go, internal/compass (SyncCompass, CompassApps), internal/server (PrepareUp for deploy and backups).
package suite

import (
	"context"
	"errors"
	"strings"

	"yard/internal/compose"
	"yard/internal/deploy"
)

// CompassNetworkPrefix names the private networks Compass shares with the apps: one per app, yard-compass-<app>, so an
// app reaches Compass and nothing else. Yard makes them; they are never published and never behind the proxy.
const CompassNetworkPrefix = "yard-compass-"

// CompassNetwork is the app's own network with Compass.
func CompassNetwork(appID string) string { return CompassNetworkPrefix + appID }

// Compass is Compass as the suite needs it; *compass.Service satisfies it.
type Compass interface {
	// Want reports whether the app should be connected now (Compass on, the app's switch on) and the address to give it.
	Want(appID string) (url string, on bool)
	// Ready reports whether Compass can make tokens now (on, started without an error, answering). While it cannot, an
	// app that has no token yet counts as current: there is nothing to change until Compass answers.
	Ready() bool
	// EnsureNetwork makes the app's network and connects Compass to it when Compass runs, before the app starts.
	EnsureNetwork(ctx context.Context, appID string) error
	// DropNetwork disconnects Compass from the app's network and removes it, once the app no longer names it.
	DropNetwork(ctx context.Context, appID string)
	// IssueToken makes a new token for the app through Compass's admin API, replacing any it had. It fails while
	// Compass cannot answer.
	IssueToken(ctx context.Context, appID string) (string, error)
}

// SetCompass hands the service Compass once it exists (the Compass service is made after this one).
func (s *Service) SetCompass(c Compass) { s.opts.Compass = c }

func (a App) compassURLVar() string   { return a.Prefix + "_COMPASS_URL" }
func (a App) compassTokenVar() string { return a.Prefix + "_COMPASS_TOKEN" }

// compassWant is what the app should hold now; on is false without a Compass.
func (s *Service) compassWant(a App) (string, bool) {
	if s.opts.Compass == nil {
		return "", false
	}
	return s.opts.Compass.Want(a.ID)
}

// appRunning is false for an app whose containers are all stopped; without a way to ask, every app counts as running.
func (s *Service) appRunning(ctx context.Context, slug string) bool {
	return s.opts.AppRunning == nil || s.opts.AppRunning(ctx, slug)
}

// compassCompose adds or takes out the two lines and the network. A file Yard cannot edit safely keeps its network
// as it is (compassRefusal says why); the lines still follow.
func compassCompose(a App, text string, on bool) string {
	net := CompassNetwork(a.ID)
	if on {
		out := WithEnvLines(text, a.compassURLVar(), a.compassTokenVar())
		if joined, err := compose.AddNetwork(out, a.ID, net); err == nil {
			out = joined
		}
		return out
	}
	out := withoutEnvLines(text, a.compassURLVar(), a.compassTokenVar())
	if left, err := compose.RemoveNetwork(out, a.ID, net); err == nil {
		out = left
	}
	return out
}

// compassRefusal is why the app's file cannot be joined to its network (on) or taken off it (off), in plain words,
// or "" when it can or already is. A new or changed reason is logged once.
func (s *Service) compassRefusal(a App, text string, on bool) string {
	net := CompassNetwork(a.ID)
	reason := ""
	if on && !compose.HasNetwork(text, a.ID, net) {
		if _, err := compose.AddNetwork(text, a.ID, net); errors.Is(err, compose.ErrNetworkMode) {
			reason = "Its compose file gives it a network mode of its own, so it cannot also join Compass's network."
		} else if err != nil {
			reason = "Its compose file lists its networks in a way Yard cannot change safely, so it cannot reach Compass."
		}
	}
	if !on && compose.DeclaresNetwork(text, net) {
		if _, err := compose.RemoveNetwork(text, a.ID, net); err != nil {
			reason = "Its compose file lists its networks in a way Yard cannot change safely, so Compass's network stays in it."
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.compassRefused == nil {
		s.compassRefused = map[string]string{}
	}
	if reason != "" && s.compassRefused[a.ID] != reason {
		s.app.Logger().Warn("compass: the app's compose file cannot be edited; it is left as it is", "app", a.ID, "reason", reason)
	}
	s.compassRefused[a.ID] = reason
	return reason
}

// compassCurrent reports whether the files already say what compassWant says. has tells whether the compose file has
// a variable's line. A network edit the file refuses counts as done, or the app would be recreated every time.
func (s *Service) compassCurrent(a App, text string, has func(string) bool) (bool, error) {
	url, on := s.compassWant(a)
	gotURL, urlOK, err := s.deploy.EnvValue(a.ID, a.compassURLVar())
	if err != nil {
		return false, err
	}
	_, tokOK, err := s.deploy.EnvValue(a.ID, a.compassTokenVar())
	if err != nil {
		return false, err
	}
	refused := s.compassRefusal(a, text, on) != ""
	if !on {
		named := compose.DeclaresNetwork(text, CompassNetwork(a.ID)) && !refused
		return !urlOK && !tokOK && !has(a.compassURLVar()) && !has(a.compassTokenVar()) && !named, nil
	}
	if !tokOK && !s.opts.Compass.Ready() {
		// Nothing can change before Compass makes a token: the watch loop connects the app when it answers.
		return true, nil
	}
	joined := compose.HasNetwork(text, a.ID, CompassNetwork(a.ID)) || refused
	return urlOK && tokOK && gotURL == url && has(a.compassURLVar()) && has(a.compassTokenVar()) && joined, nil
}

// compassChange is the part of the job's change that is Compass's: the compose edit and the variables. renew asks for
// a new token even when the app has one (Compass no longer knew it). ok false means "leave Compass as it is this time":
// the app should be connected but Compass could not make its token.
func (s *Service) compassChange(ctx context.Context, a App, renew bool) (compose func(string) string, set []deploy.EnvEntry, remove []string, ok bool) {
	url, on := s.compassWant(a)
	if !on {
		return func(t string) string { return compassCompose(a, t, false) }, nil, []string{a.compassURLVar(), a.compassTokenVar()}, true
	}
	set = []deploy.EnvEntry{{Name: a.compassURLVar(), Value: url}}
	_, has, err := s.deploy.EnvValue(a.ID, a.compassTokenVar())
	if err != nil {
		return nil, nil, nil, false
	}
	if renew || !has {
		tok, err := s.opts.Compass.IssueToken(ctx, a.ID)
		if err != nil || tok == "" {
			return nil, nil, nil, false
		}
		set = append(set, deploy.EnvEntry{Name: a.compassTokenVar(), Value: tok, Secret: true})
	}
	// The network itself is made (and Compass joined to it) just before compose starts the app: PrepareUp.
	return func(t string) string { return compassCompose(a, t, true) }, set, nil, true
}

// compassInstall is compassChange for an app that does not exist yet: the lines, the network and a fresh token, or
// nothing at all when Compass is off or cannot answer now (the app then gets them when Compass is up). The network is
// made by PrepareUp before the first compose up.
func (s *Service) compassInstall(ctx context.Context, a App, text string) (string, []deploy.EnvEntry) {
	url, on := s.compassWant(a)
	if !on {
		return text, nil
	}
	tok, err := s.opts.Compass.IssueToken(ctx, a.ID)
	if err != nil || tok == "" {
		s.app.Logger().Info("compass: no token at install; the app gets one when Compass answers", "app", a.ID)
		return text, nil
	}
	return compassCompose(a, text, true), []deploy.EnvEntry{
		{Name: a.compassURLVar(), Value: url},
		{Name: a.compassTokenVar(), Value: tok, Secret: true},
	}
}

// CompassApp is one installed suite app as Settings, Compass shows it.
type CompassApp struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Connected is true when the app's files carry the address, its token and its network.
	Connected bool `json:"connected"`
	// Problem says, in plain words, why the app's compose file could not be connected (or taken off), when it could not.
	Problem string `json:"problem,omitempty"`
	// UsesNetwork is true when the app's compose file names its Compass network, which must then exist.
	UsesNetwork bool `json:"-"`
}

// CompassApps lists the installed suite apps and whether each is connected now.
func (s *Service) CompassApps() []CompassApp {
	out := []CompassApp{}
	for _, a := range Apps {
		if _, installed := s.deploy.State(a.ID); !installed {
			continue
		}
		text, err := s.deploy.ComposeText(a.ID)
		_, tok, _ := s.deploy.EnvValue(a.ID, a.compassTokenVar())
		net := CompassNetwork(a.ID)
		ca := CompassApp{ID: a.ID, Name: a.Name}
		if err == nil {
			ca.Connected = tok && strings.Contains(text, a.compassTokenVar()) && compose.HasNetwork(text, a.ID, net)
			ca.UsesNetwork = compose.DeclaresNetwork(text, net)
			_, on := s.compassWant(a)
			ca.Problem = s.compassRefusal(a, text, on)
		}
		out = append(out, ca)
	}
	return out
}

// PrepareUp makes sure the network a suite app's compose file names exists before compose starts the app (a deploy,
// a retry, a settings change, a restore of a backup taken while Compass was on), so a file that still names it never
// keeps the app from starting. Compass is joined to it when it runs. deploy and backups call it.
func (s *Service) PrepareUp(ctx context.Context, slug string) {
	if _, ok := Find(slug); !ok || s.opts.Compass == nil {
		return
	}
	text, err := s.deploy.ComposeText(slug)
	if err != nil || !compose.DeclaresNetwork(text, CompassNetwork(slug)) {
		return
	}
	if err := s.opts.Compass.EnsureNetwork(ctx, slug); err != nil {
		s.app.Logger().Warn("compass: make the app's network", "app", slug, "error", err)
	}
}

// dropCompassNetwork removes the app's network once its file no longer names it (Compass or its switch went off).
func (s *Service) dropCompassNetwork(ctx context.Context, a App) {
	if s.opts.Compass == nil {
		return
	}
	if text, err := s.deploy.ComposeText(a.ID); err != nil || compose.DeclaresNetwork(text, CompassNetwork(a.ID)) {
		return
	}
	s.opts.Compass.DropNetwork(ctx, a.ID)
}

// CompassToken returns the token the app holds, for Compass's check that it still knows it. It never leaves Yard.
func (s *Service) CompassToken(appID string) (string, bool) {
	a, ok := Find(appID)
	if !ok {
		return "", false
	}
	v, ok, err := s.deploy.EnvValue(a.ID, a.compassTokenVar())
	return v, ok && err == nil && v != ""
}

// afterCompass marks a run Compass asked for: it leaves a stopped app alone (recreating it would start it); the app is
// brought up to date when it runs again (the watch loop asks every ten minutes) or is deployed.
const afterCompass = "compass"

// SyncCompass brings the Compass part of every installed app up to date (Compass switched on or off, an app's
// switch, Compass up again), or of one app when appID is set. renew asks for a new token for that app.
func (s *Service) SyncCompass(actor, appID string, renew bool) {
	// The same job also writes SUITE_APPS: while Yard cannot tell its address it would take Yard out of the list.
	if s.opts.YardAddress != nil && s.yardAddress() == "" {
		s.app.Logger().Warn("compass: Yard's address is not known; the apps keep what they have")
		return
	}
	for _, a := range Apps {
		if appID != "" && a.ID != appID {
			continue
		}
		s.syncAppWith(actor, a, afterCompass, renew)
	}
}
