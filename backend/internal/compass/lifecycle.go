// @file lifecycle.go
// @description Switching Compass on and off, an app's switch, Update and Remove, each one audited job under the "compass" lock, and the watch loop. On: the compose file (the card when it can be used), `docker compose up -d`, Compass joined to the apps' networks, a wait for Compass to answer, the admin token, then the apps are connected (suite.SyncCompass); a failed start is kept in plain words and is not retried by Yard until the person presses Start again. Off: the apps' tokens are revoked, the apps lose their address, token and network, and the container is taken down; the models stay. Update saves the new release only once it answers and brings the old one back otherwise. Remove: off, then the container, the compose file, the token store and, when the person confirmed it, the models and the cache. The watch loop notices Compass coming (back) up, joins it to the apps' networks, checks from Compass's token list that it still knows Yard's and every app's token (it does not after a restore: the token store is not in any backup) and makes new ones where it does not, sweeps networks no app names, and checks for a newer release once a day (Check now does it at once).
// Used by: api.go, internal/server (Run).
package compass

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/suite"
	"yard/internal/updates"
)

// Job kinds.
const (
	JobOn     = "compass.on"
	JobOff    = "compass.off"
	JobUpdate = "compass.update"
	JobRemove = "compass.remove"
)

// compose runs `docker compose -p yard-compass -f <file> <args...>`.
func (s *Service) compose(ctx context.Context, actor string, args ...string) error {
	argv := append([]string{"compose", "-p", Project, "-f", s.composePath()}, args...)
	res, err := s.opts.Run.Run(ctx, hostexec.Cmd{Name: "docker", Args: argv, Actor: actor})
	if err != nil {
		return fmt.Errorf("docker compose %s: %w", args[0], err)
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("docker compose %s: %s", args[0], lastLine(string(res.Stderr)))
	}
	return nil
}

func lastLine(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '\n' {
			return s[i+1:]
		}
	}
	return s
}

// spec is the compose file's input for the stored settings and the card.
func (s *Service) spec(st stored, gpu bool) Spec {
	return Spec{Image: s.image(st, gpu), DataDir: s.dataDir(), GPU: gpu, Local: s.localImage()}
}

// writeCompose writes the compose file for the stored settings and the card, and reports whether it changed.
func (s *Service) writeCompose(st stored, gpu bool) (bool, error) {
	if err := os.MkdirAll(s.dataDir(), 0o755); err != nil {
		return false, fmt.Errorf("compass's folder: %w", err)
	}
	// Every start, so a folder made by root is put right too.
	if err := s.opts.Chown(s.dataDir(), UID, UID); err != nil {
		return false, fmt.Errorf("give compass's folder to its user: %w", err)
	}
	want := ComposeFile(s.spec(st, gpu))
	if have, err := os.ReadFile(s.composePath()); err == nil && string(have) == want {
		return false, nil
	}
	if err := os.WriteFile(s.composePath(), []byte(want), 0o644); err != nil {
		return false, fmt.Errorf("write compass's compose file: %w", err)
	}
	return true, nil
}

// bringUp writes the file, fetches the image when it is not on this box (or newer is true) and runs `compose up`. The
// Compass that runs keeps answering until the new image is here.
func (s *Service) bringUp(ctx context.Context, j *jobs.Job, actor string, st stored, gpu, newer bool) error {
	if _, err := s.writeCompose(st, gpu); err != nil {
		return err
	}
	if err := s.fetch(ctx, j, actor, s.image(st, gpu), newer); err != nil {
		return err
	}
	j.Progress(60, "Starting Compass")
	return s.compose(ctx, actor, "up", "-d", "--remove-orphans")
}

// start writes the file for st and starts Compass, then joins it to the apps' networks and waits until it answers.
// pull fetches the image even when this box has it (Update; never an image built on this box).
func (s *Service) start(ctx context.Context, j *jobs.Job, actor string, st stored, pull bool) error {
	g := s.gpu(ctx)
	if g.Usable {
		j.Logf("Compass runs on the %s.", g.Name)
	} else {
		j.Logf("Compass runs on the processor.")
	}
	err := s.bringUp(ctx, j, actor, st, g.Usable, pull)
	if err != nil && g.Usable && cardRefused(err) {
		// A card is never required: Compass runs without it, and the page says what the card needs.
		j.Logf("Docker did not hand over the card: %v", err)
		j.Logf("Compass starts on the processor instead.")
		if s.opts.CardRefused != nil {
			s.opts.CardRefused()
		}
		err = s.bringUp(ctx, j, actor, st, false, pull)
	}
	if err != nil {
		return err
	}
	// A new container is on its own network only: the apps' networks are joined again.
	s.joinApps(ctx)
	j.Progress(75, "Waiting for Compass to answer")
	base, err := s.waitAnswer(ctx)
	if err != nil {
		return err
	}
	if _, err := s.adminToken(ctx, base); err != nil {
		return err
	}
	s.setReachable(true)
	j.Logf("Compass answers. The first start downloads its models (about 4.8 GB); Settings shows how far it is.")
	return nil
}

// startAndConnect is the On job (the person's, or Yard's at start): start, then connect the apps. A failed start is
// kept in plain words for the page, and Yard does not start Compass by itself again until the person presses Start
// again, so an image that cannot be fetched is not tried at every Yard start.
func (s *Service) startAndConnect(ctx context.Context, j *jobs.Job, actor string) error {
	if err := s.start(ctx, j, actor, s.load(), false); err != nil {
		s.setReachable(false)
		if serr := s.save(func(r *core.Record) { r.Set("compassError", startProblem(err)) }); serr != nil {
			s.app.Logger().Warn("compass: keep the start error", "error", serr)
		}
		return err
	}
	if err := s.save(func(r *core.Record) { r.Set("compassError", "") }); err != nil {
		return err
	}
	j.Progress(90, "Connecting the apps")
	s.syncApps(actor, "", false)
	return nil
}

// startProblem says why a start failed in words the page can show.
func startProblem(err error) string {
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "no space left on device"):
		return "The system disk is full, so Compass's image could not be stored. Make room there, then start Compass again."
	case isFetchError(err), strings.Contains(low, "pull access denied"), strings.Contains(low, "manifest unknown"), strings.Contains(low, "not found: manifest"),
		strings.Contains(low, "repository does not exist"), strings.Contains(low, "no such image"):
		return "Compass's image could not be downloaded: it may not be published yet, or this server cannot reach the registry."
	case strings.Contains(low, "did not answer in time"):
		return "Compass started but did not answer in time. Its log in Apps, Docker may say why."
	}
	return "Compass did not start: " + msg
}

// waitAnswer waits until Compass's health answers.
func (s *Service) waitAnswer(ctx context.Context) (string, error) {
	deadline := s.opts.Now().Add(s.opts.WaitFor)
	for {
		if base, err := s.base(ctx); err == nil {
			if _, err := s.opts.API.Health(ctx, base); err == nil {
				return base, nil
			}
		}
		if s.opts.Now().After(deadline) {
			return "", errors.New("compass did not answer in time; its log in Apps, Docker may say why")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(s.opts.WaitEvery):
		}
	}
}

func (s *Service) auditf(actor, ip, action string, detail map[string]any) error {
	return audit.Log(s.app, audit.Entry{Actor: actor, IP: ip, Action: action, Target: "compass", Detail: detail})
}

// startJob queues the job behind any other Compass change.
func (s *Service) startJob(actor, kind string, fn jobs.Func) (string, error) {
	j, err := s.jobs.Start(actor, kind, Resource, fn)
	if err != nil {
		return "", err
	}
	return j.ID, nil
}

// SetOn switches Compass on or off. The setting is saved at once, so the suite follows it; the job does the rest.
// On also clears the last start's error: it is the page's Start again.
func (s *Service) SetOn(actor, ip string, on bool) (string, error) {
	action := JobOff
	if on {
		action = JobOn
	}
	if err := s.auditf(actor, ip, action, map[string]any{"on": on}); err != nil {
		return "", err
	}
	if on {
		if err := s.save(func(r *core.Record) { r.Set("compassOn", true); r.Set("compassError", "") }); err != nil {
			return "", err
		}
		return s.startJob(actor, JobOn, func(ctx context.Context, j *jobs.Job) error {
			return s.startAndConnect(ctx, j, actor)
		})
	}
	return s.startJob(actor, JobOff, func(ctx context.Context, j *jobs.Job) error {
		return s.stop(ctx, j, actor)
	})
}

// stop is Off: tokens back, the apps disconnected, the container down.
func (s *Service) stop(ctx context.Context, j *jobs.Job, actor string) error {
	j.Progress(10, "Taking the apps' tokens back")
	s.revoke(ctx, suite.IDs()...)
	if err := s.save(func(r *core.Record) { r.Set("compassOn", false); r.Set("compassError", "") }); err != nil {
		return err
	}
	j.Progress(30, "Disconnecting the apps")
	s.syncApps(actor, "", false)
	s.setReachable(false)
	if _, err := os.Stat(s.composePath()); err != nil {
		j.Logf("Compass was not set up here.")
		return nil
	}
	j.Progress(60, "Stopping Compass")
	return s.compose(ctx, actor, "down", "--remove-orphans")
}

// SetApp switches one app's connection. Off revokes its token and takes the address, token and network out of the
// app; on connects it again with a new token.
func (s *Service) SetApp(ctx context.Context, actor, ip, appID string, on bool) error {
	if _, ok := suite.Find(appID); !ok {
		return ErrNoApp
	}
	if err := s.auditf(actor, ip, "compass.app", map[string]any{"app": appID, "on": on}); err != nil {
		return err
	}
	if err := s.save(func(r *core.Record) {
		var off []string
		_ = r.UnmarshalJSONField("compassAppsOff", &off)
		off = slices.DeleteFunc(off, func(id string) bool { return id == appID })
		if !on {
			off = append(off, appID)
		}
		slices.Sort(off)
		r.Set("compassAppsOff", off)
	}); err != nil {
		return err
	}
	if !on {
		s.revoke(ctx, appID)
	}
	s.syncApps(actor, appID, false)
	return nil
}

// ErrNoApp: not a suite app.
var ErrNoApp = errors.New("no such suite app")

// errNotOn: Update and the check need Compass on.
var errNotOn = errors.New("switch Compass on first")

// errNoCheck: an image built on this box has no releases to look for.
var errNoCheck = errors.New("this Compass is not checked for updates")

// A check that worked holds for checkEvery; after one that failed Yard asks again after checkRetry. checkTimeout bounds
// one check.
const (
	checkEvery   = 24 * time.Hour
	checkRetry   = time.Hour
	checkTimeout = 45 * time.Second
)

// Update moves Compass to the newest release the check found (or fetches the image again when the image is Yard's
// override), and restarts it. The models stay. The new release is saved only once it answers; when the update fails,
// the file names the release that runs again and the offer stays.
func (s *Service) Update(actor, ip string) (string, error) {
	st := s.load()
	if !st.On {
		return "", errNotOn
	}
	target := s.offer(st)
	if err := s.auditf(actor, ip, JobUpdate, map[string]any{"from": s.tag(st), "to": target}); err != nil {
		return "", err
	}
	return s.startJob(actor, JobUpdate, func(ctx context.Context, j *jobs.Job) error {
		was := s.load()
		next := was
		if target != "" && s.opts.Image == "" {
			next.Tag = target
			j.Logf("Updating Compass to %s.", target)
		}
		if err := s.start(ctx, j, actor, next, true); err != nil {
			j.Logf("The update did not work; Compass stays at %s.", s.tag(was))
			s.restore(ctx, actor, was)
			return err
		}
		if next.Tag != was.Tag {
			if err := s.save(func(r *core.Record) { r.Set("compassTag", next.Tag); r.Set("compassLatest", "") }); err != nil {
				return err
			}
		}
		s.syncApps(actor, "", false)
		return nil
	})
}

// restore writes the file for the release that ran before a failed update and brings that back (nothing changes when
// the new image never arrived: the container already is that one).
func (s *Service) restore(ctx context.Context, actor string, st stored) {
	g := s.gpu(ctx)
	if _, err := s.writeCompose(st, g.Usable); err != nil {
		s.app.Logger().Warn("compass: write the file back", "error", err)
		return
	}
	if err := s.compose(ctx, actor, "up", "-d", "--remove-orphans"); err != nil {
		s.app.Logger().Warn("compass: start the release that ran before", "error", err)
		return
	}
	s.joinApps(ctx)
}

// Remove takes Compass away; models true also deletes the downloaded models and the cache.
func (s *Service) Remove(actor, ip string, models bool) (string, error) {
	if err := s.auditf(actor, ip, JobRemove, map[string]any{"models": models}); err != nil {
		return "", err
	}
	if err := s.save(func(r *core.Record) { r.Set("compassOn", false) }); err != nil {
		return "", err
	}
	return s.startJob(actor, JobRemove, func(ctx context.Context, j *jobs.Job) error {
		if err := s.stop(ctx, j, actor); err != nil {
			return err
		}
		st := s.load()
		_ = os.Remove(s.composePath())
		if err := s.save(func(r *core.Record) { r.Set("compassAdmin", ""); r.Set("compassLatest", ""); r.Set("compassError", "") }); err != nil {
			return err
		}
		// The token store goes with the container: tokens are made again when Compass is switched on.
		for _, name := range []string{"compass.db", "compass.db-wal", "compass.db-shm"} {
			_ = os.Remove(filepath.Join(s.dataDir(), name))
		}
		if models {
			j.Progress(80, "Deleting the models")
			if err := os.RemoveAll(s.opts.Dir); err != nil {
				return fmt.Errorf("delete compass's folder: %w", err)
			}
		} else {
			_ = os.RemoveAll(filepath.Join(s.dataDir(), "cache"))
			j.Logf("The models stay; switching Compass on again uses them.")
		}
		// The apps' networks go with the apps' own jobs once they no longer name them; the sweep takes the rest.
		if s.opts.Image == "" {
			for _, gpu := range []bool{false, true} {
				_ = s.opts.Engine.RemoveImage(ctx, s.image(st, gpu))
			}
		}
		return nil
	})
}

// syncApps asks the suite to bring the apps' Compass part up to date.
func (s *Service) syncApps(actor, appID string, renew bool) {
	if s.suite != nil {
		s.suite.SyncCompass(actor, appID, renew)
	}
}

func (s *Service) setReachable(v bool) (was bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	was, s.reachable = s.reachable, v
	return was
}

// Run is the watch loop: at start Compass is started again when it is on but not running (or its file is stale: a
// card appeared, Yard moved to a newer release), and every tick a Compass that comes (back) up gets its tokens checked.
func (s *Service) Run(ctx context.Context, every time.Duration) {
	s.Reconcile(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.tick(ctx)
		}
	}
}

// Reconcile starts a job that brings Compass up when it is on and is not running as Yard would write it now. After a
// failed start it waits for the person's Start again.
func (s *Service) Reconcile(ctx context.Context) {
	st := s.load()
	if !st.On {
		return
	}
	if st.Error != "" {
		s.app.Logger().Info("compass: the last start failed; it starts again when Start again is pressed", "error", st.Error)
		return
	}
	g := s.gpu(ctx)
	want := ComposeFile(s.spec(st, g.Usable))
	have, err := os.ReadFile(s.composePath())
	if _, berr := s.base(ctx); err == nil && string(have) == want && berr == nil {
		return
	}
	if _, err := s.startJob("system", JobOn, func(ctx context.Context, j *jobs.Job) error {
		return s.startAndConnect(ctx, j, "system")
	}); err != nil {
		s.app.Logger().Warn("compass: start", "error", err)
	}
}

// tick notices Compass coming up, checks its networks and the tokens then and every ten minutes, and checks for an
// update once a day (every hour after a check that failed). While Compass is off it still brings the apps up to date
// every ten minutes (an app that was stopped when Compass went off is taken off it once it runs again) and sweeps
// networks no app names.
func (s *Service) tick(ctx context.Context) {
	st := s.load()
	due := s.opts.Now().Sub(s.checkedTokens) > 10*time.Minute
	if !st.On {
		s.setReachable(false)
		// A box where Compass never was has nothing to catch up on.
		if due && (s.installed() || s.anyAppNetwork()) {
			s.checkedTokens = s.opts.Now()
			s.syncApps("system", "", false)
			s.sweepNetworks(ctx)
		}
		return
	}
	base, err := s.base(ctx)
	up := err == nil
	if up {
		_, err = s.opts.API.Health(ctx, base)
		up = err == nil
	}
	// A Compass that comes (back) up may have a new token store; an app restored from a backup may hold an old token.
	// So the tokens are checked when Compass comes up and every ten minutes after.
	if up {
		s.sample(ctx, base)
	}
	if was := s.setReachable(up); up && (!was || due) {
		s.checkedTokens = s.opts.Now()
		s.joinApps(ctx)
		s.checkTokens(ctx, base)
		s.sweepNetworks(ctx)
	}
	if s.checkDue(st) {
		if err := s.checkUpdate(ctx); err != nil {
			s.app.Logger().Warn("compass: keep the update check", "error", err)
		}
	}
}

// checkTokens makes sure Compass knows Yard's admin token and every connected app's token; an app whose token it no
// longer knows gets a new one. Then apps still waiting for a token are connected. Only Compass's admin list is read
// (GET /v1/tokens): calling Compass with an app's token would count as the app asking and move its "last asked". The
// list names the apps with a token and, from a Compass that gives it, each token's fingerprint (the start of its
// SHA-256), which tells an old token held by an app restored from a backup.
func (s *Service) checkTokens(ctx context.Context, base string) {
	admin, err := s.adminToken(ctx, base)
	if err != nil {
		s.app.Logger().Warn("compass: admin token", "error", err)
		return
	}
	if s.suite == nil {
		return
	}
	list, err := s.opts.API.Tokens(ctx, base, admin)
	if err != nil {
		s.app.Logger().Warn("compass: list the tokens", "error", err)
		return
	}
	known := map[string]TokenInfo{}
	for _, t := range list {
		if !t.Admin {
			known[t.App] = t
		}
	}
	for _, a := range s.suite.CompassApps() {
		tok, ok := s.suite.CompassToken(a.ID)
		if !ok {
			continue
		}
		if t, listed := known[a.ID]; !listed || !t.matches(tok) {
			s.app.Logger().Info("compass: an app's token is unknown to compass; making a new one", "app", a.ID)
			s.syncApps("system", a.ID, true)
		}
	}
	s.syncApps("system", "", false)
}

// checks reports whether this Compass has releases to look for.
func (s *Service) checks() bool { return s.opts.Image == "" && s.opts.Registry != nil }

// checkFailed is why the last check failed and when that was; "" when it worked or none ran since Yard started.
func (s *Service) checkFailed() (string, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checkProblem, s.checkTried
}

// checkDue reports whether the watch loop should look for a newer release now.
func (s *Service) checkDue(st stored) bool {
	if !s.checks() {
		return false
	}
	if problem, tried := s.checkFailed(); problem != "" {
		return s.opts.Now().Sub(tried) > checkRetry
	}
	return s.opts.Now().Sub(st.CheckedAt) > checkEvery
}

// CheckNow looks for a newer release at once and answers with what is known after it. A registry that does not answer
// is no error here: the answer says so.
func (s *Service) CheckNow(ctx context.Context) (InsightUpdate, error) {
	if !s.load().On {
		return InsightUpdate{}, errNotOn
	}
	if !s.checks() {
		return InsightUpdate{}, errNoCheck
	}
	if err := s.checkUpdate(ctx); err != nil {
		return InsightUpdate{}, err
	}
	return s.update(), nil
}

// checkUpdate looks for a newer release of the same shape (any step: Compass is Yard's own companion). A check that
// fails keeps what the last good one found and when that was, so the page never calls an unknown state up to date.
func (s *Service) checkUpdate(ctx context.Context) error {
	s.checkMu.Lock()
	defer s.checkMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	tag := s.tag(s.load())
	ref, err := updates.ParseRef(Repo + ":" + tag)
	if err != nil {
		return fmt.Errorf("compass's image: %w", err)
	}
	tags, err := s.opts.Registry.Tags(ctx, ref)
	problem := ""
	if err != nil {
		s.app.Logger().Info("compass: update check", "error", err)
		problem = checkProblem(err)
	}
	s.mu.Lock()
	s.checkProblem, s.checkTried = problem, s.opts.Now()
	s.mu.Unlock()
	if err != nil {
		return nil
	}
	n := updates.NewerTags(tag, tags)
	latest := cmp.Or(n.Major, n.Minor, n.Patch)
	return s.save(func(r *core.Record) {
		r.Set("compassLatest", latest)
		r.Set("compassCheckedAt", s.opts.Now().UTC())
	})
}

// checkProblem says why a check failed in words the page can show.
func checkProblem(err error) string {
	switch {
	case errors.Is(err, updates.ErrUnauthorized):
		return "The registry refused Yard's sign-in."
	case errors.Is(err, updates.ErrNotFound):
		return "The registry has no Compass image."
	}
	return "Yard could not reach the registry."
}
