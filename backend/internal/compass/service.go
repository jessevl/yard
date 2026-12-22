// @file service.go
// @description Compass under Yard (docs/api/compass.md): the suite's local AI companion, a Yard-managed companion container like yard-proxy, off until the owner switches it on in Settings, Compass. This file holds the service, its stored settings (the settings record: compassOn, the sealed admin token, the apps switched off, the version in use, the last update check and the last start's error), what the suite asks of it (Want, Ready, IssueToken; the networks are in network.go) and Compass's address on its own network.
// Used by: internal/server (wiring), internal/suite (through suite.Compass).
//
// Tokens: Yard makes Compass's admin token itself, inside the container (`compass token add yard --admin` through the
// engine's exec, its output read from the stream and never logged), seals it in the settings record, and makes one
// token per app through the admin API. No token is ever logged, audited or returned by Yard's API.
package compass

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/docker"
	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/metrics"
	"yard/internal/secrets"
	"yard/internal/suite"
	"yard/internal/updates"
)

// Repo is Compass's image repository; Version the release this Yard starts. The CUDA build is the same tag with
// "-cuda" (compass's Dockerfile, target cuda).
const (
	Repo    = "ghcr.io/jessevl/compass"
	Version = "0.7.0"
	// UID is the user Compass runs as inside its image (compass's Dockerfile: compass, 10001:10001). Its data folder,
	// made by Yard as root on the host, is given to it, or Compass cannot write its token store and models and stops.
	UID = 10001
	// AdminName is the name Yard's admin token has inside Compass.
	AdminName = "yard"
	// Resource is the jobs' lock: one Compass change at a time.
	Resource = "compass"
)

// Engine is the part of the Docker engine Compass needs; docker.Engine satisfies it.
type Engine interface {
	Info(ctx context.Context) (docker.Info, error)
	Inspect(ctx context.Context, id string) (docker.ContainerDetails, error)
	CreateNetwork(ctx context.Context, name string, labels map[string]string) (string, error)
	RemoveNetwork(ctx context.Context, id string) error
	Networks(ctx context.Context) ([]docker.Network, error)
	RemoveImage(ctx context.Context, ref string) error
}

// Suite is the suite as Compass needs it; *suite.Service satisfies it.
type Suite interface {
	CompassApps() []suite.CompassApp
	CompassToken(appID string) (string, bool)
	SyncCompass(actor, appID string, renew bool)
}

// Options wire the service.
type Options struct {
	// Dir is <DataRoot>/compass: compose.yml and data/ (models/, cache/, the token store).
	Dir string
	// Run calls `docker compose` (the local runner, wrapped with the registry sign-ins).
	Run    hostexec.Runner
	Engine Engine
	// Exec runs a command in the container without a terminal (the admin token).
	Exec docker.Executor
	API  API
	// GPU detects the card; nil means none.
	GPU func(ctx context.Context) GPU
	// CardRefused hears that Docker did not hand over a card that looked usable; nil means nobody asks.
	CardRefused func()
	// Image replaces the published image (YARD_COMPASS_IMAGE, e.g. compass:dev built on this box, or one in a registry
	// on this machine): used as is, with no update check and never removed by Yard. A name without a registry is never
	// pulled (it would come from Docker Hub).
	Image string
	// Images fetches Compass's image with progress (pull.go); nil leaves it to `docker compose`, without progress.
	Images Images
	// Registry lists Compass's releases for the update check and gives the size of a download and the registry
	// sign-in; nil means no check.
	Registry *updates.Registry
	// Usage measures the models and the cache in bytes; nil walks the folders.
	Usage func(dir string) (models, cache int64)
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Chown gives a folder to a user; nil means os.Chown when Yard runs as root (in its image), else nothing (a Yard
	// run by a person cannot hand folders to another user).
	Chown func(path string, uid, gid int) error
	// WaitEvery and WaitFor bound the wait for Compass to answer after a start. Defaults: 2 s for 3 minutes.
	WaitEvery, WaitFor time.Duration
	// History is metrics.db, where the watch loop keeps Compass's history (sampler.go); nil keeps none.
	History *metrics.Store
}

// Service runs Compass for Yard.
type Service struct {
	app   core.App
	box   *secrets.Box
	jobs  *jobs.Runner
	opts  Options
	suite Suite

	// adminMu keeps two callers from making the admin token at once.
	adminMu sync.Mutex
	// reachable is what the watch loop saw last, to notice Compass coming (back) up.
	mu        sync.Mutex
	reachable bool
	// pulling follows the image on its way, nil when none is.
	pulling *tracker
	// checkMu lets one update check run at a time. checkProblem is why the last one failed, in plain words, and checkTried
	// when that was (both under mu); a restart forgets them and Yard asks again.
	checkMu      sync.Mutex
	checkProblem string
	checkTried   time.Time
	// checkedTokens is when the watch loop last checked the tokens (only it reads and writes it).
	checkedTokens time.Time
	// hist is the sampler's previous read; live the insight endpoint's, for CPU between two page reads.
	hist, live sampler
}

// New returns the service. SetSuite must follow before the apps can be connected.
func New(app core.App, box *secrets.Box, runner *jobs.Runner, o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.WaitEvery == 0 {
		o.WaitEvery = 2 * time.Second
	}
	if o.WaitFor == 0 {
		o.WaitFor = 3 * time.Minute
	}
	if o.Usage == nil {
		o.Usage = folderUsage
	}
	if o.API == nil {
		o.API = NewHTTPClient()
	}
	if o.Chown == nil {
		o.Chown = chownAsRoot
	}
	return &Service{app: app, box: box, jobs: runner, opts: o}
}

// chownAsRoot is the default Chown.
func chownAsRoot(path string, uid, gid int) error {
	if os.Geteuid() != 0 {
		return nil
	}
	return os.Chown(path, uid, gid)
}

// SetSuite hands the service the suite (made before it, wired both ways).
func (s *Service) SetSuite(su Suite) { s.suite = su }

// composePath and dataDir are where Yard keeps Compass.
func (s *Service) composePath() string { return filepath.Join(s.opts.Dir, "compose.yml") }
func (s *Service) dataDir() string     { return filepath.Join(s.opts.Dir, "data") }

// stored is Compass's part of the settings record.
type stored struct {
	On        bool
	Admin     string // sealed
	AppsOff   []string
	Tag       string
	Latest    string
	CheckedAt time.Time
	// Error is why the last start failed, in plain words; while it is set Yard does not start Compass by itself.
	Error string
}

func (s *Service) settings() (*core.Record, error) {
	rec, err := s.app.FindFirstRecordByFilter("settings", "id != ''")
	if err != nil {
		return nil, fmt.Errorf("settings: %w", err)
	}
	return rec, nil
}

func (s *Service) load() stored {
	rec, err := s.settings()
	if err != nil {
		return stored{}
	}
	var off []string
	_ = rec.UnmarshalJSONField("compassAppsOff", &off)
	return stored{
		On: rec.GetBool("compassOn"), Admin: rec.GetString("compassAdmin"), AppsOff: off,
		Tag: rec.GetString("compassTag"), Latest: rec.GetString("compassLatest"), CheckedAt: rec.GetDateTime("compassCheckedAt").Time(),
		Error: rec.GetString("compassError"),
	}
}

func (s *Service) save(fn func(r *core.Record)) error {
	rec, err := s.settings()
	if err != nil {
		return err
	}
	fn(rec)
	if err := s.app.Save(rec); err != nil {
		return fmt.Errorf("save settings: %w", err)
	}
	return nil
}

// tag is the release in use: the one Yard last updated to, or this Yard's own when that is newer.
func (s *Service) tag(st stored) string {
	if st.Tag == "" {
		return Version
	}
	have, ok1 := updates.ParseVersion(st.Tag)
	mine, ok2 := updates.ParseVersion(Version)
	if ok1 && ok2 && mine.Compare(have) > 0 {
		return Version
	}
	return st.Tag
}

// offer is the newer release to update to, "" when none. The one the check found counts only while it is newer than the
// release in use: a newer Yard may have started that one already.
func (s *Service) offer(st stored) string {
	found, ok1 := updates.ParseVersion(st.Latest)
	have, ok2 := updates.ParseVersion(s.tag(st))
	if !st.On || !ok1 || !ok2 || found.Compare(have) <= 0 {
		return ""
	}
	return st.Latest
}

// image is the reference to start, for the card or the processor.
func (s *Service) image(st stored, gpu bool) string {
	if s.opts.Image != "" {
		return s.opts.Image
	}
	t := s.tag(st)
	if gpu {
		t += "-cuda"
	}
	return Repo + ":" + t
}

func (s *Service) gpu(ctx context.Context) GPU {
	if s.opts.GPU == nil {
		return GPU{}
	}
	return s.opts.GPU(ctx)
}

// Want implements suite.Compass: an app is connected while Compass is on and its own switch is on.
func (s *Service) Want(appID string) (string, bool) {
	st := s.load()
	return URL, st.On && !slices.Contains(st.AppsOff, appID)
}

// Ready implements suite.Compass: on, started without an error and answering, as the watch loop saw it last.
func (s *Service) Ready() bool {
	st := s.load()
	s.mu.Lock()
	defer s.mu.Unlock()
	return st.On && st.Error == "" && s.reachable
}

// localImage is true for an override without a registry (config only accepts a bare name or one in a registry on
// this machine): an image built on this box, never pulled.
func (s *Service) localImage() bool {
	return s.opts.Image != "" && !strings.Contains(s.opts.Image, "/")
}

// errNotRunning: Compass's container is not up, so it has no address.
var errNotRunning = errors.New("compass is not running")

// base is Compass's address on its own network, for Yard (on the host's network) to call.
func (s *Service) base(ctx context.Context) (string, error) {
	d, err := s.opts.Engine.Inspect(ctx, ContainerName)
	if err != nil || !d.State.Running {
		return "", errNotRunning
	}
	ep, ok := d.NetworkSettings.Networks[OwnNetwork]
	if !ok || ep.IPAddress == "" {
		return "", errNotRunning
	}
	return fmt.Sprintf("http://%s:%d", ep.IPAddress, Port), nil
}

// adminToken returns the admin token, making a new one inside the container when Yard has none or Compass no longer
// knows it (a new token store after a restore, or a removed data folder).
func (s *Service) adminToken(ctx context.Context, base string) (string, error) {
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	if sealed := s.load().Admin; sealed != "" {
		if tok, err := s.box.Open(sealed); err == nil {
			_, err := s.opts.API.Tokens(ctx, base, tok)
			if err == nil {
				return tok, nil
			}
			if !errors.Is(err, ErrUnauthorized) {
				return "", err
			}
		}
	}
	var out strings.Builder
	res, err := s.opts.Exec.Exec(ctx, ContainerName, docker.ExecOptions{Cmd: []string{"compass", "token", "add", AdminName, "--admin"}, Stdout: &out})
	if err != nil {
		return "", fmt.Errorf("make compass's admin token: %w", err)
	}
	tok := strings.TrimSpace(out.String())
	if res.ExitCode != 0 || tok == "" || strings.ContainsAny(tok, " \n") {
		return "", fmt.Errorf("make compass's admin token: compass exited %d", res.ExitCode)
	}
	sealed, err := s.box.Seal(tok)
	if err != nil {
		return "", err
	}
	if err := s.save(func(r *core.Record) { r.Set("compassAdmin", sealed) }); err != nil {
		return "", err
	}
	return tok, nil
}

// IssueToken implements suite.Compass: a new token for the app, replacing the one Compass had.
func (s *Service) IssueToken(ctx context.Context, appID string) (string, error) {
	if _, ok := suite.Find(appID); !ok {
		return "", fmt.Errorf("no suite app %q", appID)
	}
	base, err := s.base(ctx)
	if err != nil {
		return "", err
	}
	admin, err := s.adminToken(ctx, base)
	if err != nil {
		return "", err
	}
	return s.opts.API.AddToken(ctx, base, admin, appID)
}

// revoke takes the app's token (or every app's, with appID "") back, when Compass answers; a token Compass never
// gets to forget is harmless once the app no longer holds it and is replaced when the app is connected again.
func (s *Service) revoke(ctx context.Context, appIDs ...string) {
	base, err := s.base(ctx)
	if err != nil {
		return
	}
	admin, err := s.adminToken(ctx, base)
	if err != nil {
		return
	}
	for _, id := range appIDs {
		if err := s.opts.API.RevokeToken(ctx, base, admin, id); err != nil {
			s.app.Logger().Warn("compass: revoke a token", "app", id, "error", err)
		}
	}
}

// folderUsage adds up the sizes of the files under data/models and data/cache.
func folderUsage(data string) (models, cache int64) {
	size := func(dir string) int64 {
		var n int64
		_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.Type().IsRegular() {
				if info, err := d.Info(); err == nil {
					n += info.Size()
				}
			}
			return nil
		})
		return n
	}
	return size(filepath.Join(data, "models")), size(filepath.Join(data, "cache"))
}

// installed reports whether Yard has set Compass up here: its compose file or its data folder exists.
func (s *Service) installed() bool {
	for _, p := range []string{s.composePath(), s.dataDir()} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}
