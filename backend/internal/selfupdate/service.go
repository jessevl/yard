// @file service.go
// @description Yard's side of self-update: the daily and on-demand check, the sealed access token, the update job that pulls the new image and starts the helper, and settling the last outcome when Yard starts again.
// Used by: internal/server (wiring and routes).
//
// The update itself is the helper's (helper.go). This side only prepares it: it pulls the image through the Docker
// Engine, starts a one-shot container from that image with the Docker socket and the data directory, and then waits;
// the helper stops this very container, so the job usually ends with the process. The new Yard finds the outcome file
// at start (Reconcile), audits it and settles the job record that the restart left "failed".
package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"ganigeorgiev.com/pocketbase/pocketbase/tools/types"

	"yard/internal/audit"
	"yard/internal/docker"
	"yard/internal/jobs"
	"yard/internal/secrets"
	"yard/internal/updates"
)

// Defaults for the real thing; tests override them in Options.
const (
	DefaultRepo     = "jessevl/yard"
	DefaultImage    = "ghcr.io/jessevl/yard"
	DefaultAPIBase  = "https://api.github.com"
	DefaultHealth   = "http://127.0.0.1:7080/api/health"
	CheckInterval   = 24 * time.Hour
	firstCheckAfter = 2 * time.Minute
	// Resource is the job lane: one self-update at a time.
	Resource = "yard-self-update"
	// Kind is the job kind shown in the jobs list.
	Kind = "self-update"
)

// Errors the API maps to status codes.
var (
	ErrUnsupported = errors.New("this Yard cannot update itself here")
	ErrNoUpdate    = errors.New("no newer version is known")
	ErrInvalid     = errors.New("invalid")
	ErrBusy        = errors.New("an update is already running")
)

var tagRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

// Options configure a Service.
type Options struct {
	App    core.App
	Docker docker.Engine
	Jobs   *jobs.Runner
	Box    *secrets.Box
	// Registry is Yard's registry client (with the sign-ins from Registries); nil means anonymous.
	Registry *updates.Registry
	// DataRoot is /srv/yard in production. Empty means the parent of PocketBase's data directory.
	DataRoot string
	// Version is the running version (-ldflags).
	Version string
	// HealthURL is where the helper asks whether the new Yard is up; empty means the default listener.
	HealthURL string
	// HTTP, APIBase, Repo and Image default to the real GitHub and ghcr.io; tests point them elsewhere.
	HTTP    *http.Client
	APIBase string
	Repo    string
	Image   string
	// MountInfo is the file the container's own ID is read from; empty means /proc/self/mountinfo.
	MountInfo string
	// DevImages accepts images from any repository (YARD_DEV_IMAGES); otherwise only Image's repository.
	DevImages bool
	Now       func() time.Time
	// OnInstallToken, when set, is called by ImportInstallToken with the token from install.sh after it was sealed as
	// the self-update token, so the caller can also store it as the ghcr.io registry sign-in (the package of Yard's
	// proxy and apps is as private as Yard's own). It stays a hook so this package does not import internal/registries.
	OnInstallToken func(token string) error
}

// Service is self-update.
type Service struct {
	o       Options
	raw     docker.Raw // nil when the engine cannot recreate containers (the example box)
	chk     *checker
	dataDir string

	mu       sync.Mutex
	check    CheckResult
	updating string // job ID of the update in progress

	// reconcileMu keeps the start-up Reconcile and WatchOutcome from settling the same outcome twice.
	reconcileMu sync.Mutex
}

// New returns the service and loads the stored check result.
func New(o Options) *Service {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.HTTP == nil {
		o.HTTP = &http.Client{Timeout: 30 * time.Second}
	}
	if o.APIBase == "" {
		o.APIBase = DefaultAPIBase
	}
	if o.Repo == "" {
		o.Repo = DefaultRepo
	}
	if o.Image == "" {
		o.Image = DefaultImage
	}
	if o.HealthURL == "" {
		o.HealthURL = DefaultHealth
	}
	if o.MountInfo == "" {
		o.MountInfo = "/proc/self/mountinfo"
	}
	root := o.DataRoot
	if root == "" {
		root = filepath.Dir(o.App.DataDir())
	}
	s := &Service{o: o, dataDir: root, check: CheckResult{State: StateNever}}
	s.raw, _ = o.Docker.(docker.Raw)
	s.chk = &checker{http: o.HTTP, apiBase: o.APIBase, repo: o.Repo, image: o.Image, now: o.Now}
	var st state
	if readJSON(s.statePath(), &st) == nil && st.Check.State != "" {
		s.check = st.Check
	}
	return s
}

func (s *Service) statePath() string { return filepath.Join(Dir(s.dataDir), "state.json") }
func (s *Service) outcomePath() string {
	return OutcomePath(s.dataDir)
}

// state is the file with the sealed token and the last check.
type state struct {
	Token string      `json:"token,omitempty"` // sealed
	Check CheckResult `json:"check"`
}

func (s *Service) loadState() state {
	var st state
	_ = readJSON(s.statePath(), &st)
	return st
}

func (s *Service) token() string {
	st := s.loadState()
	if st.Token == "" || s.o.Box == nil {
		return ""
	}
	t, err := s.o.Box.Open(st.Token)
	if err != nil {
		return ""
	}
	return t
}

// registry returns a registry client that also signs in to ghcr.io with the self-update token when Registries has no
// sign-in for it.
func (s *Service) registry() *updates.Registry {
	return s.registryWith(false)
}

// tokenRegistry is the same client signing in to ghcr.io with the self-update token only; nil when there is no token or
// it is what registry() already uses. It is the second try when the Registries sign-in is refused: a person who saved
// a working token here and a poor one in Registries would otherwise never have the working one tried.
func (s *Service) tokenRegistry() *updates.Registry {
	if s.token() == "" {
		return nil
	}
	if base := s.o.Registry; base == nil || base.Credentials == nil {
		return nil
	} else if _, ok := base.Credentials("ghcr.io"); !ok {
		return nil // registry() already signs in with the token
	}
	return s.registryWith(true)
}

func (s *Service) registryWith(tokenOnly bool) *updates.Registry {
	base := s.o.Registry
	r := &updates.Registry{}
	if base != nil {
		r.HTTP, r.BaseURL, r.Platform = base.HTTP, base.BaseURL, base.Platform
	}
	r.Credentials = func(host string) (updates.Credential, bool) {
		if !tokenOnly && base != nil && base.Credentials != nil {
			if c, ok := base.Credentials(host); ok {
				return c, true
			}
		}
		if t := s.token(); t != "" && host == "ghcr.io" {
			return updates.Credential{Username: "yard", Secret: t}, true
		}
		return updates.Credential{}, false
	}
	return r
}

// SetToken stores (or, when token is empty, removes) the GitHub access token, sealed.
func (s *Service) SetToken(actor, ip, token string) error {
	token = strings.TrimSpace(token)
	if len(token) > 3000 || strings.ContainsAny(token, "\r\n ") {
		return fmt.Errorf("%w: the token is not valid", ErrInvalid)
	}
	st := s.loadState()
	st.Token = ""
	if token != "" {
		sealed, err := s.o.Box.Seal(token)
		if err != nil {
			return fmt.Errorf("seal the token: %w", err)
		}
		st.Token = sealed
	}
	if err := writeJSON(s.statePath(), st); err != nil {
		return err
	}
	action := "yard.update.token.set"
	if token == "" {
		action = "yard.update.token.clear"
	}
	return audit.Log(s.o.App, audit.Entry{Actor: actor, Action: action, Target: "yard", IP: ip})
}

// CheckNow asks GitHub and the registry and stores the answer.
func (s *Service) CheckNow(ctx context.Context) CheckResult {
	c := *s.chk
	c.registry = s.registry()
	c.alt = s.tokenRegistry()
	res := c.check(ctx, s.token())
	switch {
	case res.State == StateCantCheck:
		s.o.App.Logger().Warn("self-update: check failed", "reason", res.Reason, "message", res.Message)
	case res.Note != "":
		s.o.App.Logger().Warn("self-update: release found but the image is not reachable", "version", res.Latest.Version, "note", res.Note)
	default:
		s.o.App.Logger().Info("self-update: checked", "latest", res.Latest.Version, "running", s.o.Version)
	}
	s.mu.Lock()
	s.check = res
	s.mu.Unlock()
	st := s.loadState()
	st.Check = res
	if err := writeJSON(s.statePath(), st); err != nil {
		s.o.App.Logger().Warn("self-update: store the check result", "error", err)
	}
	return res
}

// Run checks shortly after start and then every day, until ctx ends. For ten minutes after start it also settles an outcome
// that the update helper writes late (WatchOutcome).
func (s *Service) Run(ctx context.Context) {
	go s.WatchOutcome(ctx, 2*time.Second, 10*time.Minute)
	wait := firstCheckAfter
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		s.CheckNow(ctx)
		wait = CheckInterval
	}
}

// Status is what GET /api/yard/host/yard returns.
type Status struct {
	Version string `json:"version"`
	// Image is the reference the running container was created from; empty when Yard does not know its container.
	Image             string      `json:"image,omitempty"`
	CanUpdate         bool        `json:"canUpdate"`
	CannotUpdateWhy   string      `json:"cannotUpdateReason,omitempty"`
	Check             CheckResult `json:"check"`
	UpdateAvailable   bool        `json:"updateAvailable"`
	CurrentIsReleased bool        `json:"currentIsRelease"`
	TokenSet          bool        `json:"tokenSet"`
	// UpdatingJob is the job of an update in progress.
	UpdatingJob string   `json:"updatingJob,omitempty"`
	LastOutcome *Outcome `json:"lastOutcome"`
}

// Status reads the whole picture.
func (s *Service) Status(ctx context.Context) (Status, error) {
	s.mu.Lock()
	chk, updating := s.check, s.updating
	s.mu.Unlock()
	st := Status{Version: s.o.Version, Check: chk, UpdatingJob: updating, TokenSet: s.loadState().Token != ""}
	if chk.Latest != nil {
		st.UpdateAvailable, st.CurrentIsReleased = newer(chk.Latest.Version, s.o.Version)
	}
	id, why := s.ownContainer(ctx)
	if id != "" {
		if raw, err := s.raw.InspectRaw(ctx, id); err == nil {
			st.Image = imageOf(raw)
		}
		st.CanUpdate = true
	} else {
		st.CannotUpdateWhy = why
	}
	out, err := ReadOutcome(s.outcomePath())
	if err != nil {
		return st, err
	}
	st.LastOutcome = out
	return st, nil
}

// ownContainer finds the container this process runs in, or says why it cannot.
func (s *Service) ownContainer(ctx context.Context) (id, why string) {
	if s.raw == nil {
		return "", "The Docker engine here cannot recreate containers (the example box)."
	}
	if b, err := os.ReadFile(s.o.MountInfo); err == nil {
		if id := containerIDFromMountInfo(string(b)); id != "" {
			return id, ""
		}
	}
	// Not found in the mount table (a rootless or unusual runtime): the container install.sh creates is the one with this label.
	cs, err := s.o.Docker.Containers(ctx)
	if err == nil {
		for _, c := range cs {
			if c.Labels["yard.run.schema"] != "" && c.State == "running" {
				return c.ID, ""
			}
		}
	}
	return "", "Yard is not running in a container that install.sh made, so it can't replace itself."
}

var mountIDRe = regexp.MustCompile(`/containers/([0-9a-f]{64})/`)

// containerIDFromMountInfo reads the container ID out of the bind mounts the engine makes of /etc/hostname and
// friends from /var/lib/docker/containers/<id>/.
func containerIDFromMountInfo(mountinfo string) string {
	if m := mountIDRe.FindStringSubmatch(mountinfo); m != nil {
		return m[1]
	}
	return ""
}

func imageOf(inspect []byte) string {
	var v struct{ Config struct{ Image string } }
	if json.Unmarshal(inspect, &v) != nil {
		return ""
	}
	return v.Config.Image
}

// checkImageAllowed keeps self-update to Yard's own image: Yard is root on the box and replaces itself with whatever image it
// is handed, so an admin session alone must not be able to run an arbitrary image as Yard. Any tag or digest of the
// repository is fine; YARD_DEV_IMAGES lifts the rule for the VM suite.
func (s *Service) checkImageAllowed(image string) error {
	if s.o.DevImages {
		return nil
	}
	ref, err := updates.ParseRef(image)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	allowed, err := updates.ParseRef(s.o.Image)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if ref.Registry != allowed.Registry || ref.Repo != allowed.Repo {
		return fmt.Errorf("%w: Yard can only update to images from %s, not %s", ErrInvalid, s.o.Image, ref.Name())
	}
	return nil
}

// Request is what an update starts from. All fields are optional: the default is the checked release.
type Request struct {
	// Version is a release to move to, newer or older ("0.1.4"); its image is <image>:<version>.
	Version string `json:"version"`
	// Image overrides the whole reference (a locally built image for the VM suite).
	Image string `json:"image"`
	// Pull false uses the image already on the box. Default true.
	Pull *bool `json:"pull"`
}

// Who is the person who asked.
type Who struct{ Actor, IP string }

// StartUpdate validates the request and starts the job.
func (s *Service) StartUpdate(who Who, req Request) (*jobs.Job, error) {
	ctx := context.Background()
	id, why := s.ownContainer(ctx)
	if id == "" {
		return nil, fmt.Errorf("%w: %s", ErrUnsupported, why)
	}
	image := req.Image
	switch {
	case image != "":
		if _, err := updates.ParseRef(image); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
	case req.Version != "":
		v := strings.TrimPrefix(req.Version, "v")
		if !tagRe.MatchString(v) {
			return nil, fmt.Errorf("%w: %q is not a version", ErrInvalid, req.Version)
		}
		image = s.o.Image + ":" + v
	default:
		s.mu.Lock()
		chk := s.check
		s.mu.Unlock()
		var isNewer bool
		if chk.Latest != nil {
			isNewer, _ = newer(chk.Latest.Version, s.o.Version)
		}
		if chk.Latest == nil || !isNewer {
			return nil, ErrNoUpdate
		}
		image = chk.Latest.Image
	}
	if err := s.checkImageAllowed(image); err != nil {
		return nil, err
	}
	pull := req.Pull == nil || *req.Pull

	s.mu.Lock()
	if s.updating != "" {
		s.mu.Unlock()
		return nil, ErrBusy
	}
	s.mu.Unlock()
	j, err := s.o.Jobs.Start(who.Actor, Kind, Resource, func(ctx context.Context, j *jobs.Job) error {
		s.mu.Lock()
		s.updating = j.ID
		s.mu.Unlock()
		defer func() {
			s.mu.Lock()
			s.updating = ""
			s.mu.Unlock()
		}()
		return s.runUpdate(ctx, j, who, id, image, pull)
	})
	if err != nil {
		return nil, fmt.Errorf("start the update job: %w", err)
	}
	return j, nil
}

func (s *Service) auditStep(who Who, action, image string, extra map[string]any) {
	detail := map[string]any{"image": image}
	for k, v := range extra {
		detail[k] = v
	}
	if err := audit.Log(s.o.App, audit.Entry{Actor: who.Actor, Action: action, Target: "yard", IP: who.IP, Detail: detail}); err != nil {
		s.o.App.Logger().Error("self-update: audit", "error", err)
	}
}

// runUpdate is the job: pull, start the helper, wait for the outcome (or for the restart to end this process).
func (s *Service) runUpdate(ctx context.Context, j *jobs.Job, who Who, ownID, image string, pull bool) error {
	s.auditStep(who, "yard.update.start", image, map[string]any{"from": s.o.Version, "job": j.ID, "pull": pull})
	ref, err := updates.ParseRef(image)
	if err != nil {
		return err
	}
	// Before the pull: pulling moves a tag, and the image the running container was made from may then have no name left. If the
	// update stops before the helper, the tag stays (the engine would not drop the last name of an image in use) and the next
	// attempt reuses it.
	rollback := s.ensureRollbackTag(ctx, j, ownID)
	if pull {
		j.Progress(10, "Pulling "+image)
		tag := ref.Tag
		if ref.Digest != "" {
			tag = ref.Digest
		}
		// The Registries sign-in first, then the self-update token: the first one ghcr.io accepts wins.
		var auths []*docker.RegistryAuth
		for _, r := range []*updates.Registry{s.registry(), s.tokenRegistry()} {
			if r == nil {
				continue
			}
			if c, ok := r.Credentials(ref.Registry); ok {
				auths = append(auths, &docker.RegistryAuth{Username: c.Username, Password: c.Secret, ServerAddress: ref.Registry})
			}
		}
		if len(auths) == 0 {
			auths = []*docker.RegistryAuth{nil}
		}
		var pullErr error
		for i, auth := range auths {
			if pullErr = s.raw.PullImage(ctx, ref.Name(), tag, auth, func(l string) { j.Logf("pull: %s", l) }); pullErr == nil {
				break
			}
			if i+1 < len(auths) {
				j.Logf("pull: refused with the first sign-in (%v), trying the other", pullErr)
			}
		}
		if pullErr != nil {
			s.auditStep(who, "yard.update.failed", image, map[string]any{"error": pullErr.Error()})
			return fmt.Errorf("pull %s: %w%s", image, pullErr, pullHint(ref.Registry, pullErr))
		}
	}
	if _, err := s.raw.InspectImageRaw(ctx, image); err != nil {
		return fmt.Errorf("the image %s is not on this box: %w", image, err)
	}

	j.Progress(40, "Starting the update helper")
	// Only now: an update that fails before the helper (a missing image, a failed pull) keeps the last real outcome on screen. A stale
	// outcome must not be mistaken for this update's.
	_ = os.Remove(s.outcomePath())
	// A helper left over from an earlier attempt would hold the name.
	_ = s.raw.RemoveContainer(ctx, HelperName, docker.RemoveOptions{Force: true})
	data := s.dataDir
	spec := docker.CreateSpec{
		Name:   HelperName,
		Image:  image,
		Cmd:    s.helperArgs(ownID, image, rollback, j.ID, s.o.Jobs.LogPath(j.ID)),
		Labels: map[string]string{"yard.role": "self-update-helper"},
		HostConfig: docker.CreateHostConfig{
			Binds:       []string{docker.DefaultSocket + ":" + docker.DefaultSocket, data + ":" + data},
			NetworkMode: "host", // it asks 127.0.0.1:7080 whether the new Yard is up
			AutoRemove:  true,
		},
	}
	helperID, err := s.raw.CreateContainer(ctx, spec)
	if err != nil {
		return fmt.Errorf("create the update helper: %w", err)
	}
	if err := s.raw.StartContainer(ctx, helperID); err != nil {
		_ = s.raw.RemoveContainer(ctx, helperID, docker.RemoveOptions{Force: true})
		return fmt.Errorf("start the update helper: %w", err)
	}
	j.Progress(60, "The helper is replacing Yard; this page reconnects when the new version is up")
	j.Logf("Update helper %s started. Yard stops now and comes back on %s.", helperID[:min(12, len(helperID))], image)

	// If this process is still alive when the helper is done, the update did not get as far as stopping Yard.
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
		if _, err := s.raw.InspectRaw(ctx, helperID); err != nil {
			if errors.Is(err, docker.ErrNotFound) {
				break
			}
		}
	}
	out, err := ReadOutcome(s.outcomePath())
	if err != nil || out == nil {
		return errors.New("the update helper ended without an outcome; see its log with docker logs " + HelperName)
	}
	if out.Status != StatusSucceeded {
		return errors.New(out.Message)
	}
	return nil
}

func (s *Service) helperArgs(from, image, rollback, jobID, logPath string) []string {
	args := []string{"self-update", "--from", from, "--image", image, "--job", jobID, "--log", logPath,
		"--outcome", s.outcomePath(), "--health-url", s.o.HealthURL}
	if rollback != "" {
		args = append(args, "--rollback-image", rollback)
	}
	return args
}

// RollbackPrefix starts the temporary tag (yard:rollback-<UTC yyyymmddhhmmss>) given to a running image that has lost its own.
const RollbackPrefix = "rollback-"

// ensureRollbackTag gives the image Yard runs on a name of its own when it has none that still points at it: after a pull or a
// rebuild of the same tag (the containerd image store) the old image is untagged, the helper could not read it back, and
// the update was refused. The name also keeps the image for a rollback. It returns the reference, or "" when the image
// still has its tag or could not be tagged (the update then goes on; the helper reports what it cannot do).
func (s *Service) ensureRollbackTag(ctx context.Context, j *jobs.Job, ownID string) string {
	raw, err := s.raw.InspectRaw(ctx, ownID)
	if err != nil {
		return ""
	}
	var ctr struct {
		Image  string
		Config struct{ Image string }
	}
	if json.Unmarshal(raw, &ctr) != nil || ctr.Image == "" {
		return ""
	}
	var img struct {
		ID       string `json:"Id"`
		RepoTags []string
	}
	if b, err := s.raw.InspectImageRaw(ctx, ctr.Image); err == nil && json.Unmarshal(b, &img) == nil {
		for _, t := range img.RepoTags {
			if strings.HasPrefix(t, "yard:"+RollbackPrefix) {
				return t // an earlier attempt left it
			}
		}
	}
	if ctr.Config.Image != "" {
		var named struct {
			ID string `json:"Id"`
		}
		if b, err := s.raw.InspectImageRaw(ctx, ctr.Config.Image); err == nil && json.Unmarshal(b, &named) == nil && named.ID == ctr.Image {
			return "" // the container's own reference still names its image
		}
	}
	tag := RollbackPrefix + s.o.Now().UTC().Format("20060102150405")
	if err := s.raw.TagImage(ctx, ctr.Image, "yard", tag); err != nil {
		j.Logf("The running image has no tag and could not be given one: %v", err)
		return ""
	}
	j.Logf("The running image has no tag any more; kept as yard:%s for a rollback", tag)
	return "yard:" + tag
}

// Reconcile settles the outcome the helper left, once: the job record the restart marked failed gets the real result
// and the audit log gets an entry with every step. Call it after jobs.Runner.Recover.
func (s *Service) Reconcile() error {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	out, err := ReadOutcome(s.outcomePath())
	if err != nil || out == nil || out.Reconciled {
		return err
	}
	if out.JobID != "" {
		if rec, ferr := s.o.App.FindRecordById(jobs.Collection, out.JobID); ferr == nil && rec.GetString("status") != string(jobs.Succeeded) {
			if out.Status == StatusSucceeded {
				rec.Set("status", string(jobs.Succeeded))
				rec.Set("error", "")
				rec.Set("progress", 100)
				rec.Set("message", out.Message)
			} else {
				rec.Set("status", string(jobs.Failed))
				rec.Set("error", out.Message)
				rec.Set("message", out.Message)
			}
			rec.Set("finished", types.NowDateTime())
			if serr := s.o.App.Save(rec); serr != nil {
				return fmt.Errorf("settle job %s: %w", out.JobID, serr)
			}
		}
	}
	steps := make([]string, 0, len(out.Steps))
	for _, st := range out.Steps {
		steps = append(steps, st.At.Format("15:04:05")+" "+st.Text)
	}
	if err := audit.Log(s.o.App, audit.Entry{Actor: "system", Action: "yard.update." + out.Status, Target: "yard", Detail: map[string]any{
		"from": out.FromImage, "to": out.ToImage, "fromVersion": out.FromVersion, "toVersion": out.ToVersion,
		"running": s.o.Version, "message": out.Message, "job": out.JobID, "steps": steps,
	}}); err != nil {
		return err
	}
	out.Reconciled = true
	return WriteOutcome(s.outcomePath(), out)
}

// WatchOutcome calls Reconcile every `every` for `window`, or until ctx ends. The update helper writes its outcome only after the new
// container has answered its health check, which takes the new Yard under a second: the Reconcile at start usually runs before
// the outcome exists, and without this the job would stay cancelled and the audit log empty until the next restart.
func (s *Service) WatchOutcome(ctx context.Context, every, window time.Duration) {
	deadline := time.Now().Add(window)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		if err := s.Reconcile(); err != nil && s.o.App != nil {
			s.o.App.Logger().Error("settle the last self-update", "error", err)
		}
	}
}

// pullHint adds what to do when ghcr.io refuses the pull, the most common reason being a fine-grained token.
func pullHint(registry string, err error) string {
	msg := strings.ToLower(err.Error())
	if registry == "ghcr.io" && (strings.Contains(msg, "unauthorized") || strings.Contains(msg, "denied") || strings.Contains(msg, "forbidden")) {
		return " (ghcr.io accepts only a classic GitHub token, ghp_…, with read:packages; a fine-grained github_pat_… token is refused for packages)"
	}
	return ""
}
