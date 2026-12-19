// @file install.go
// @description Installing a suite app and asking its app for a fresh setup link while the claim is open: validate the person's answers, generate the setup token, hand the bundled compose file to the deploy service, and queue the claim job behind the deploy job on the same resource. The claim link is kept in memory until it expires and nowhere else; the token stays sealed so a refresh can use it, until the app reports the claim spent.
// Used by: api.go.
package suite

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/deploy"
	"yard/internal/jobs"
	"yard/internal/updates"
)

// JobClaim is the kind of the job that makes the claim call.
const JobClaim = "suite.claim"

// Errors the API turns into answers.
var (
	ErrUnknown   = errors.New("no such suite app")
	ErrInstalled = errors.New("this app is already installed")
)

// Problem is an answer a person can fix (422).
type Problem struct{ Message string }

// Error implements error.
func (p *Problem) Error() string { return p.Message }

// Options configure a Service.
type Options struct {
	// Ports overrides an app's port by id. Only tests set it, to reach a fake app on a random loopback port; the
	// address is still 127.0.0.1.
	Ports map[string]int
	// RetryEvery and RetryFor bound the wait for a slow listener. Defaults: 2 s for 2 minutes.
	RetryEvery, RetryFor time.Duration
	// Now is the clock; nil means time.Now.
	Now func() time.Time
	// Registry lists an app's releases at install time. Nil means no lookup: every install uses the bundled minimum.
	Registry *updates.Registry
	// RepoPrefix replaces "ghcr.io/jessevl" in every suite image (YARD_SUITE_REGISTRY): a registry on this
	// machine for end-to-end tests of unreleased apps. Empty on every real box; config only sets it with YARD_DEV_IMAGES.
	RepoPrefix string
	// Storage and Folders place an app's bulk files on a Files disk at install. Nil keeps everything in ./data.
	Storage Storage
	Folders FolderStore
	// Media is the media stack, for the apps that join it (App.Media: Reel). Nil refuses their install. Set after New
	// with SetMedia, because the media service is made after this one.
	Media MediaStack
	// YardAddress is the address the household opens Yard at (https://<host name>.local), handed to every suite app so
	// its switcher can come back to Yard. Nil or "" leaves Yard out of the list.
	YardAddress func(ctx context.Context) string
	// HomeDomain returns the home domain ("" when none is set). Set after New with SetHomeDomain, because the network
	// service is made first but wired to this one later.
	HomeDomain func() string
	// FreeHost picks the .local name an app gets at install, when another server on the network already answers the usual
	// one (network.Service.FreeAppHost). Nil gives every app <id>.local.
	FreeHost func(ctx context.Context, app string) (string, error)
	// OfficeCleanup removes what Drift's former document server left outside its files (officeremoved.go): the route
	// and the volumes. Nil leaves them (tests).
	OfficeCleanup OfficeCleanup
	// Compass is the suite's AI companion (compass.go). Set after New with SetCompass; nil gives no app Compass.
	Compass Compass
	// AppRunning reports whether the app has a running container. A change Compass asks for leaves a stopped app alone
	// (it would start it); nil counts every app as running (tests).
	AppRunning func(ctx context.Context, slug string) bool
}

// Service installs the suite.
type Service struct {
	app    core.App
	deploy *deploy.Service
	jobs   *jobs.Runner
	opts   Options

	push   *pushState
	mu     sync.Mutex
	claims map[string]*claimState
	// bodies are the bodies of the first claims, so a refresh sends the same one.
	bodies map[string]claimRequest
	// compassRefused is why an app's compose file could not be joined to (or taken off) its Compass network, by app,
	// so the reason is logged once and Settings, Compass can show it (compass.go).
	compassRefused map[string]string
}

// claimState is what Yard remembers about an app's claim: in memory only.
type claimState struct {
	status string // pending, ready, expired, failed or spent
	link   Claim
}

// New returns the service.
func New(app core.App, d *deploy.Service, run *jobs.Runner, opts Options) *Service {
	if opts.RetryEvery == 0 {
		opts.RetryEvery = 2 * time.Second
	}
	if opts.RetryFor == 0 {
		opts.RetryFor = 2 * time.Minute
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Service{push: newPushState(), app: app, deploy: d, jobs: run, opts: opts, claims: map[string]*claimState{}, bodies: map[string]claimRequest{}}
}

// repo is the image repository of the app on this box: the bundled one, or the local suite registry's.
func (s *Service) repo(a App) string {
	if s.opts.RepoPrefix == "" {
		return a.Repo
	}
	return s.opts.RepoPrefix + "/" + path.Base(a.Repo)
}

func (s *Service) port(a App) int {
	if p := s.opts.Ports[a.ID]; p != 0 {
		return p
	}
	return a.Port
}

// InstallRequest is the body of POST /api/yard/suite/{id}/install.
type InstallRequest struct {
	Household struct {
		Name     string `json:"name"`
		TimeZone string `json:"timeZone"`
	} `json:"household"`
	Admin struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	} `json:"admin"`
	// PublicURL defaults to the app's address (homedomain.go): https://<id>.<home domain>, else https://<id>.local.
	PublicURL string   `json:"publicUrl"`
	Folders   []string `json:"folders"`
	// FilesDisk is the serial of the Files disk for the app's bulk files; empty takes the disk Yard would pick.
	FilesDisk string `json:"filesDisk"`
	// KeepFilesWithState opts out of a separate files disk: everything stays in ./data.
	KeepFilesWithState bool `json:"keepFilesWithState"`
}

// InstallResult is what an install starts.
type InstallResult struct {
	App         deploy.AppView
	DeployJobID string
	ClaimJobID  string
	// Version is the release tag written into the app's compose file.
	Version string
	// Note says why the bundled minimum was installed instead of the newest release; empty otherwise.
	Note string
	// Retried is true when the app was already there after a failed deploy and was deployed again from its files;
	// Version is then empty (the tag in the files written at install is kept).
	Retried bool
	// Placement is where the app's state and files live.
	Placement Placement
}

var zonePattern = regexp.MustCompile(`^[A-Za-z0-9_+\-/]{1,64}$`)

// validate checks the answers against the rules in docs/api/suite.md and returns the body for the claim.
func (r InstallRequest) validate(a App) (claimRequest, error) {
	var c claimRequest
	name := strings.TrimSpace(r.Household.Name)
	adminName := strings.TrimSpace(r.Admin.Name)
	switch {
	case name == "" || len([]rune(name)) > 80:
		return c, &Problem{"Give the household a name of 1 to 80 characters."}
	case !zonePattern.MatchString(r.Household.TimeZone):
		return c, &Problem{"Give the time zone as a name like Europe/Amsterdam."}
	case adminName == "" || len([]rune(adminName)) > 80:
		return c, &Problem{"Give the admin a name of 1 to 80 characters."}
	}
	addr, err := mail.ParseAddress(strings.TrimSpace(r.Admin.Email))
	if err != nil || addr.Name != "" || len(addr.Address) > 254 {
		return c, &Problem{"Give the admin a valid e-mail address."}
	}
	pub := strings.TrimRight(strings.TrimSpace(r.PublicURL), "/")
	if pub == "" {
		pub = "https://" + a.ID + ".local"
	}
	u, err := url.Parse(pub)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return c, &Problem{"Give the address as https://name.local, with no path."}
	}
	c.Household.Name, c.Household.TimeZone = name, r.Household.TimeZone
	c.Admin.Name, c.Admin.Email = adminName, addr.Address
	c.PublicURL = pub
	return c, nil
}

// newToken is 32 random bytes from crypto/rand, hex encoded.
func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate setup token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Install deploys the app and queues its claim.
func (s *Service) Install(ctx context.Context, actor, ip, id string, req InstallRequest) (InstallResult, error) {
	a, ok := Find(id)
	if !ok {
		return InstallResult{}, ErrUnknown
	}
	state, exists := s.deploy.State(a.ID)
	if strings.TrimSpace(req.PublicURL) == "" {
		if exists {
			req.PublicURL = s.AppAddress(a)
		} else {
			addr, err := s.newAddress(ctx, a)
			if err != nil {
				return InstallResult{}, err
			}
			req.PublicURL = addr
		}
	}
	body, err := req.validate(a)
	if exists {
		if state != deploy.StateFailed {
			return InstallResult{}, ErrInstalled
		}
		// Try again needs no answers while Yard has the first install's: Apps > New app sends an empty form after a
		// reload. Without them, the answers sent now must be valid.
		return s.retry(ctx, actor, ip, a, body, err)
	}
	if err != nil {
		return InstallResult{}, err
	}
	version, note, err := s.Resolve(ctx, a)
	if err != nil {
		return InstallResult{}, err
	}
	text, err := a.ComposeFor(s.repo(a), version)
	if err != nil {
		return InstallResult{}, err
	}
	var (
		placement Placement
		undo      = func() {}
		extra     []deploy.EnvEntry
		joined    MediaJoin
	)
	if a.Media {
		// The media tree is the app's files: it goes where the media apps keep it, never into a folder of its own.
		text, extra, joined, err = s.joinMedia(ctx, actor, a, text, req)
		if err != nil {
			return InstallResult{}, err
		}
		placement = s.placementOf(a)
	} else {
		text, placement, undo, err = s.place(actor, a, text, req)
		if err != nil {
			return InstallResult{}, err
		}
	}
	token, err := newToken()
	if err != nil {
		undo()
		return InstallResult{}, err
	}
	env := []deploy.EnvEntry{
		{Name: a.publicURLVar(), Value: body.PublicURL},
		{Name: a.setupTokenVar(), Value: token, Secret: true},
		{Name: a.trustedHeadersVar(), Value: TrustedProxyHeader},
	}
	if a.SecretKey {
		env = append(env, deploy.EnvEntry{Name: "SECRET_KEY", Secret: true, Generate: true})
	}
	env = append(env, extra...)
	suiteApps := ""
	if a.SuiteAppsVar != "" {
		// The other installed suite apps' addresses (suiteapps.go); without any, the line goes, as Yard refuses an
		// empty variable.
		suiteApps = s.suiteAppsValue(a)
		text = suiteAppsCompose(a, text, suiteApps)
		if suiteApps != "" {
			env = append(env, deploy.EnvEntry{Name: a.SuiteAppsVar, Value: suiteApps})
		}
	}
	// Managed by Yard (managed.go): the address and the secret, when Yard knows its address.
	text, managedEnv, err := s.managedInstall(a, text)
	if err != nil {
		undo()
		return InstallResult{}, err
	}
	env = append(env, managedEnv...)
	// Compass (compass.go): its address, the app's own token and the private network, when Compass is on.
	text, compassEnv := s.compassInstall(ctx, a, text)
	env = append(env, compassEnv...)
	res, err := s.deploy.Create(ctx, actor, ip, deploy.CreateRequest{Name: a.Name, Slug: a.ID, Compose: text, Env: env, Folders: req.Folders})
	if err != nil {
		undo()
		var p *deploy.Problem
		if errors.As(err, &p) {
			return InstallResult{}, &Problem{p.Message}
		}
		if errors.Is(err, deploy.ErrSlugTaken) {
			return InstallResult{}, ErrInstalled
		}
		if errors.Is(err, deploy.ErrBadRequest) {
			return InstallResult{}, &Problem{err.Error()}
		}
		return InstallResult{}, err
	}
	// The detail never holds the token, nor SABnzbd's key: only whether the app was given one.
	detail := map[string]any{"app": a.ID, "publicUrl": body.PublicURL, "household": body.Household, "admin": body.Admin, "version": version}
	if a.SuiteAppsVar != "" {
		detail["suiteApps"] = suiteApps
	}
	detail["compass"] = len(compassEnv) > 0
	if a.Media {
		detail["mediaFolder"] = joined.Root
		detail["sabnzbd"] = joined.SABnzbdURL != ""
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "suite.install", Target: "app:" + a.ID, IP: ip, Detail: detail}); err != nil {
		return InstallResult{}, err
	}
	s.mu.Lock()
	s.bodies[a.ID] = body
	s.mu.Unlock()
	s.setClaim(a.ID, &claimState{status: "pending"})
	job, err := s.jobs.Start(actor, JobClaim, "app:"+a.ID, s.claimJob(a, body, note))
	if err != nil {
		s.setClaim(a.ID, &claimState{status: "failed"})
		return InstallResult{}, fmt.Errorf("queue claim of %s: %w", a.ID, err)
	}
	return InstallResult{App: res.App, DeployJobID: res.JobID, ClaimJobID: job.ID, Version: version, Note: note, Placement: placement}, nil
}

// retry is Install for an app whose last deploy failed (a private image pulled without a sign-in): the files written
// at install stay as they are, with the same setup token, and are deployed again, then the claim is queued as at
// install. The claim keeps the answers of the first install when Yard has them, because the token belongs to them;
// the answers sent now are used only when the first ones are gone.
func (s *Service) retry(ctx context.Context, actor, ip string, a App, sent claimRequest, sentErr error) (InstallResult, error) {
	s.mu.Lock()
	c := s.claims[a.ID]
	s.mu.Unlock()
	if c != nil && c.status == "spent" {
		return InstallResult{}, ErrInstalled
	}
	body, ok := s.claimBody(a.ID)
	if !ok {
		if sentErr != nil {
			return InstallResult{}, sentErr
		}
		body = sent
	}
	if a.Media && s.opts.Media != nil {
		// The yard-media network the app joins must exist before compose starts it; Join makes it again if it went.
		if _, err := s.opts.Media.Join(ctx, actor, ""); err != nil {
			return InstallResult{}, err
		}
	}
	view, deployJob, err := s.deploy.Retry(ctx, actor, ip, a.ID)
	if err != nil {
		if errors.Is(err, deploy.ErrNotFailed) {
			return InstallResult{}, ErrInstalled
		}
		return InstallResult{}, err
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "suite.retry", Target: "app:" + a.ID, IP: ip, Detail: map[string]any{"app": a.ID}}); err != nil {
		return InstallResult{}, err
	}
	s.mu.Lock()
	s.bodies[a.ID] = body
	s.mu.Unlock()
	s.setClaim(a.ID, &claimState{status: "pending"})
	job, err := s.jobs.Start(actor, JobClaim, "app:"+a.ID, s.claimJob(a, body, ""))
	if err != nil {
		s.setClaim(a.ID, &claimState{status: "failed"})
		return InstallResult{}, fmt.Errorf("queue claim of %s: %w", a.ID, err)
	}
	return InstallResult{App: view, DeployJobID: deployJob, ClaimJobID: job.ID, Retried: true, Placement: s.placementOf(a)}, nil
}

func (s *Service) setClaim(id string, c *claimState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.claims[id] = c
}

// claimJob runs after the deploy job (same resource, so never beside it). It makes the claim call once the app is
// deployed and keeps the link in memory.
func (s *Service) claimJob(a App, body claimRequest, note string) jobs.Func {
	return func(ctx context.Context, j *jobs.Job) (err error) {
		if note != "" {
			j.Logf("%s", note)
		}
		defer func() {
			if err == nil {
				return
			}
			var se *statusError
			if errors.As(err, &se) && se.Status == http.StatusConflict {
				// The app says the claim is spent: the admin has a password, so Yard stops asking.
				s.setClaim(a.ID, &claimState{status: "spent"})
				return
			}
			s.setClaim(a.ID, &claimState{status: "failed"})
		}()
		if state, _ := s.deploy.State(a.ID); state != deploy.StateDeployed {
			return fmt.Errorf("%s did not start, so Yard did not set it up", a.Name)
		}
		token, err := s.deploy.Secret(a.ID, a.setupTokenVar())
		if err != nil {
			return fmt.Errorf("read the setup token of %s: %w", a.Name, err)
		}
		j.Progress(20, "Setting up "+a.Name)
		client := loopbackClient()
		deadline := s.opts.Now().Add(s.opts.RetryFor)
		var cl Claim
		for {
			cl, err = postClaim(ctx, client, s.port(a), token, body)
			var se *statusError
			retry := errors.Is(err, errRefused) || (errors.As(err, &se) && se.Status == 503)
			if err == nil || !retry || !s.opts.Now().Before(deadline) {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(s.opts.RetryEvery):
			}
		}
		if errors.Is(err, errRefused) {
			return fmt.Errorf("%s did not answer in time", a.Name)
		}
		if err != nil {
			return err
		}
		s.setClaim(a.ID, &claimState{status: "ready", link: cl})
		s.ensureOwnerRows()
		s.ReconcileApp(a)
		// The link is a secret: the log only says that there is one.
		j.Logf("%s is set up. Its one-time link is ready to open.", a.Name)
		return nil
	}
}

// ClaimLink returns the held link, or false when there is none or it has expired.
func (s *Service) ClaimLink(id string) (Claim, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.claims[id]
	if c == nil || c.status != "ready" {
		return Claim{}, false
	}
	if !s.opts.Now().Before(c.link.ExpiresAt) {
		// Expired, but the claim may still be open: keep a marker so the person can ask for a fresh link.
		s.claims[id] = &claimState{status: "expired"}
		return Claim{}, false
	}
	return c.link, true
}

// claimStatus is what the list endpoint says: none, pending, ready, expired (a fresh link can be asked for), failed or
// spent. After a restart Yard remembers nothing, so a deployed app whose install is in the audit log reads expired.
func (s *Service) claimStatus(id string) string {
	s.mu.Lock()
	c := s.claims[id]
	s.mu.Unlock()
	if c == nil {
		if state, ok := s.deploy.State(id); ok && state == deploy.StateDeployed {
			if _, ok := s.claimBody(id); ok {
				return "expired"
			}
		}
		return "none"
	}
	if c.status == "ready" {
		if _, ok := s.ClaimLink(id); !ok {
			return "expired"
		}
	}
	return c.status
}
