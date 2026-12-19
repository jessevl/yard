// @file setup.go
// @description POST /api/yard/media/setup: checks what the person chose, makes the media tree on one Files disk with the yardshare owner (through hostfs), the yard-media network (through the Docker engine client) and one job per app: prepare the config, deploy through the deploy service, wait for health, configure. API keys are made by Yard and sealed; the sign-in password is sealed in memory for the length of the jobs and wiped.
// Used by: api.go.
package media

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"yard/internal/accounts"
	"yard/internal/audit"
	"yard/internal/catalogue"
	"yard/internal/deploy"
	"yard/internal/diskguard"
	"yard/internal/disks"
	"yard/internal/folders"
	"yard/internal/hostexec"
	"yard/internal/hostfs"
	"yard/internal/jobs"
	"yard/internal/shares"
)

// SetupRequest is the body of POST /api/yard/media/setup.
type SetupRequest struct {
	Apps      []string `json:"apps"`
	User      string   `json:"user"`
	Password  string   `json:"password"`
	FilesDisk string   `json:"filesDisk"`
}

// AppJob is the job that sets one app up.
type AppJob struct {
	App   string `json:"app"`
	JobID string `json:"jobId"`
}

// SetupResult is what a setup starts.
type SetupResult struct {
	Jobs []AppJob `json:"jobs"`
}

var userPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,32}$`)

const (
	minPassword = 10
	maxPassword = 72
)

func validPassword(p string) error {
	switch {
	case len([]rune(p)) < minPassword:
		return &Problem{fmt.Sprintf("Give a password of at least %d characters.", minPassword)}
	case len(p) > maxPassword:
		return &Problem{fmt.Sprintf("That password is too long: at most %d bytes (fewer with accented letters or emoji).", maxPassword)}
	case strings.ContainsAny(p, "\x00\r\n\t"):
		return &Problem{"The password cannot contain a line break or a tab."}
	}
	return nil
}

func (r SetupRequest) validate(s *Service) ([]string, error) {
	if len(r.Apps) == 0 {
		return nil, &Problem{"Choose at least one app."}
	}
	seen := map[string]bool{}
	for _, id := range r.Apps {
		if !s.known(id) {
			return nil, &Problem{fmt.Sprintf("%q is not one of the media apps.", id)}
		}
		if seen[id] {
			return nil, &Problem{fmt.Sprintf("%s is listed twice.", catalogue.DisplayName(id))}
		}
		seen[id] = true
	}
	if !userPattern.MatchString(r.User) {
		return nil, &Problem{"Give a user name of 1 to 32 letters, digits, dots, dashes or underscores."}
	}
	if err := validPassword(r.Password); err != nil {
		return nil, err
	}
	var ordered []string
	for _, id := range catalogue.MediaIDs {
		if seen[id] {
			ordered = append(ordered, id)
		}
	}
	return ordered, nil
}

// ensureOwner finds the yardshare account's ids, making the account when it is not there yet, and keeps them.
func (s *Service) ensureOwner(ctx context.Context, actor string) (hostfs.Owner, error) {
	if o, ok := s.readOwner(); ok {
		return o, nil
	}
	if _, err := s.o.Exec.Run(ctx, hostexec.Cmd{Name: "useradd", Actor: actor,
		Args: []string{"--system", "--no-create-home", "--user-group", "--shell", "/usr/sbin/nologin", shares.ShareUser}}); err != nil {
		return hostfs.Owner{}, fmt.Errorf("create the %s account: %w", shares.ShareUser, err)
	}
	if o, ok := s.readOwner(); ok {
		return o, nil
	}
	return hostfs.Owner{}, fmt.Errorf("the %s account was created but is not in /etc/passwd", shares.ShareUser)
}

func (s *Service) readOwner() (hostfs.Owner, bool) {
	b, err := s.o.FS.ReadFile("/etc/passwd")
	if err != nil {
		return hostfs.Owner{}, false
	}
	for _, e := range accounts.ParsePasswd(b) {
		if e.Name == shares.ShareUser {
			o := hostfs.Owner{UID: e.UID, GID: e.GID}
			s.mu.Lock()
			s.owner = &o
			s.mu.Unlock()
			return o, true
		}
	}
	return hostfs.Owner{}, false
}

// ownerNow is what the recipes call: the ids found at the start of the setup, or read from the passwd file.
func (s *Service) ownerNow() (hostfs.Owner, error) {
	s.mu.Lock()
	o := s.owner
	s.mu.Unlock()
	if o != nil {
		return *o, nil
	}
	if o, ok := s.readOwner(); ok {
		return o, nil
	}
	return hostfs.Owner{}, fmt.Errorf("the %s account does not exist yet", shares.ShareUser)
}

// existingBase is the media folder the installed media apps (and the suite apps that join them, Reel) already mount
// as /data: later apps join it, because downloads and media must stay on one filesystem.
func (s *Service) existingBase() string {
	for _, id := range treeUsers() {
		if e, ok := s.by[id]; (ok && len(e.Files) == 0) || !s.installed(id) {
			continue
		}
		if text, err := s.o.Deploy.ComposeText(id); err == nil {
			if src := dataSource(text); src != "" {
				return src
			}
		}
	}
	return ""
}

// tree is the media-stack folder: the one the installed apps already use, else one made on the disk asked for (or
// the one Yard would pick). diskName is set only when it was made now. A disk asked for that would split the tree
// from the one in use is refused.
func (s *Service) tree(actor, serial string, owner hostfs.Owner) (base, diskName string, err error) {
	base = s.existingBase()
	if base == "" {
		v, err := s.filesDisk(serial)
		if err != nil {
			return "", "", err
		}
		if base, err = s.makeTree(actor, v, owner); err != nil {
			return "", "", err
		}
		return base, v.Name, nil
	}
	if serial != "" {
		if v, err := s.filesDisk(serial); err == nil && !strings.HasPrefix(base, strings.TrimSuffix(v.Mount, "/")+"/") {
			return "", "", &Problem{"The media apps already use one disk for downloads and media, and a second disk would split them. They stay together on that disk."}
		}
	}
	return base, "", nil
}

// ensureNetwork makes the yard-media network; the engine answers an existing one as made.
func (s *Service) ensureNetwork(ctx context.Context) error {
	if _, err := s.o.Engine.CreateNetwork(ctx, catalogue.MediaNetwork, map[string]string{"yard.managed": "true"}); err != nil {
		return fmt.Errorf("make the %s network: %w", catalogue.MediaNetwork, err)
	}
	return nil
}

// filesDisk is the disk the tree goes on: the one asked for, else the one Yard would pick.
func (s *Service) filesDisk(serial string) (disks.View, error) {
	places := s.o.Storage.StoragePlaces()
	if serial == "" {
		if places.Files == nil {
			reason := places.Reason
			if reason == "" {
				reason = "Yard has no disk for files."
			}
			return disks.View{}, &Problem{reason + " Set a disk to Files in Storage first."}
		}
		serial = places.Files.Serial
	}
	for _, v := range s.o.Storage.Views() {
		if v.Serial != serial {
			continue
		}
		switch {
		case !v.Attached || !v.Mounted || v.Ejected:
			return disks.View{}, &Problem{fmt.Sprintf("Disk %s is not ready. Connect it, then try again.", v.Name)}
		case (v.Role != disks.RoleData && v.Role != disks.RoleSystem) || !slices.Contains(v.Use, disks.UseFiles):
			return disks.View{}, &Problem{fmt.Sprintf("Disk %s is not in use for files. Choose another disk, or set it to Files in Storage.", v.Name)}
		}
		return v, nil
	}
	return disks.View{}, &Problem{"That disk is not known to Yard."}
}

// makeTree creates the media-stack folder on the disk (recorded as a folder, so usage, shares and backups see it) and
// the tree under it, each folder owned by yardshare. It returns the host path.
func (s *Service) makeTree(actor string, v disks.View, owner hostfs.Owner) (string, error) {
	rel := catalogue.MediaDirName
	if v.Mount == "/" {
		// Never at the root of the system disk: /srv is a place Yard may hand to another account.
		rel = "srv/" + catalogue.MediaDirName
	}
	if _, _, err := s.o.Folders.Ensure(actor, folders.Input{Name: "Media stack", Disk: v.ID, Path: rel}); err != nil {
		return "", &Problem{"Yard could not make the media folder on " + v.Name + ". " + err.Error()}
	}
	base := folders.HostPath(v.Mount, rel)
	if _, err := s.o.FS.Own(actor, base, owner, 0o770); err != nil {
		return "", fmt.Errorf("give %s to %s: %w", base, shares.ShareUser, err)
	}
	for _, sub := range catalogue.MediaTree {
		if _, err := s.o.FS.MkdirAll(actor, path.Join(base, sub), 0o775, &owner); err != nil {
			return "", err
		}
	}
	return base, nil
}

// newKey is 16 random bytes in hex: the 32 characters the *arr apps and SABnzbd take.
func (s *Service) newKey() (string, error) {
	if s.o.NewKey != nil {
		return s.o.NewKey()
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("make a key: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Setup validates the choice, makes the tree and the network and starts the jobs.
func (s *Service) Setup(ctx context.Context, actor, ip string, req SetupRequest) (SetupResult, error) {
	chosen, err := req.validate(s)
	if err != nil {
		return SetupResult{}, err
	}
	owner, err := s.ensureOwner(ctx, actor)
	if err != nil {
		return SetupResult{}, err
	}
	base, diskName, err := s.tree(actor, req.FilesDisk, owner)
	if err != nil {
		return SetupResult{}, err
	}
	if err := s.ensureNetwork(ctx); err != nil {
		return SetupResult{}, err
	}
	// The detail names the apps and the disk, never the password.
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "media.setup", Target: "media", IP: ip, Detail: map[string]any{"apps": chosen, "user": req.User, "disk": diskName, "folder": base}}); err != nil {
		return SetupResult{}, err
	}
	if err := s.pass.hold(req.Password, len(chosen)); err != nil {
		return SetupResult{}, err
	}
	var res SetupResult
	started := 0
	fail := func(err error) (SetupResult, error) {
		for ; started < len(chosen); started++ {
			s.pass.release()
		}
		return SetupResult{}, err
	}
	for _, id := range chosen {
		job, err := s.o.Jobs.Start(actor, JobSetup, lane, s.appJob(actor, ip, id, req.User, base))
		if err != nil {
			return fail(fmt.Errorf("queue the setup of %s: %w", id, err))
		}
		started++
		res.Jobs = append(res.Jobs, AppJob{App: id, JobID: job.ID})
	}
	return res, nil
}

func (s *Service) instance(id, actor, ip string) catalogue.Instance {
	user, pw := s.login(id)
	return catalogue.Instance{Slug: id, Actor: actor, IP: ip, User: user, Password: pw}
}

// waitReady polls the app's health call until it answers or the time is up.
func (s *Service) waitReady(ctx context.Context, id string, inst catalogue.Instance) error {
	deadline := s.o.Now().Add(s.o.HealthFor)
	for {
		err := s.recipe(id).Ready(ctx, inst)
		if err == nil {
			return nil
		}
		if !s.o.Now().Before(deadline) {
			return fmt.Errorf("%s did not answer in time", catalogue.DisplayName(id))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.o.HealthEvery):
		}
	}
}

// waitDeploy waits for the deploy job and checks the app came up.
func (s *Service) waitDeploy(ctx context.Context, id, jobID string) error {
	select {
	case <-s.o.Jobs.Done(jobID):
	case <-ctx.Done():
		return ctx.Err()
	}
	if !s.running(id) {
		return fmt.Errorf("%s did not start. Its own job says why.", catalogue.DisplayName(id))
	}
	return nil
}

// appJob is one app's setup: prepare, deploy, wait for health, configure. An app that is there and configured is left
// exactly as it is.
func (s *Service) appJob(actor, ip, id, user, base string) jobs.Func {
	return func(ctx context.Context, j *jobs.Job) error {
		defer s.pass.release()
		name := catalogue.DisplayName(id)
		state, exists := s.o.Deploy.State(id)
		if exists && s.configured(id) {
			j.Logf("%s is already set up. Nothing changed.", name)
			return s.afterSetup(ctx, j, actor, id)
		}
		if err := s.setUser(id, user); err != nil {
			return err
		}
		inst := s.instance(id, actor, ip)
		rec := s.recipe(id)
		switch {
		case !exists:
			j.Progress(5, "Preparing "+name)
			if catalogue.HasKey(id) {
				if _, err := s.key(id); err != nil {
					k, err := s.newKey()
					if err != nil {
						return err
					}
					if err := s.saveKey(id, k); err != nil {
						return err
					}
				}
			}
			if err := rec.Prepare(ctx, inst); err != nil {
				return fmt.Errorf("prepare %s: %w", name, err)
			}
			if err := s.install(ctx, j, actor, ip, id, base); err != nil {
				return err
			}
		case state == deploy.StateFailed:
			j.Progress(10, "Starting "+name+" again")
			_, jobID, err := s.o.Deploy.Retry(ctx, actor, ip, id)
			if err != nil {
				return fmt.Errorf("start %s again: %w", name, err)
			}
			if err := s.waitDeploy(ctx, id, jobID); err != nil {
				return err
			}
		}
		j.Progress(60, "Waiting for "+name+" to answer")
		if err := s.waitReady(ctx, id, inst); err != nil {
			return err
		}
		j.Progress(80, "Setting up "+name)
		inst = s.instance(id, actor, ip)
		if err := rec.Configure(ctx, inst); err != nil {
			return fmt.Errorf("set up %s: %s", name, errText(err))
		}
		if err := s.setConfigured(id, true); err != nil {
			return err
		}
		j.Logf("%s is set up.", name)
		return s.afterSetup(ctx, j, actor, id)
	}
}

// afterSetup is what an app's setup leaves for the apps that joined the stack before it: SABnzbd's address and key
// for Reel, which was installed first.
func (s *Service) afterSetup(ctx context.Context, j *jobs.Job, actor, id string) error {
	if id != "sabnzbd" {
		return nil
	}
	return s.handSABnzbd(ctx, j, actor)
}

// install hands the compose file to the deploy service: the same path as any app, with the same checks.
func (s *Service) install(ctx context.Context, j *jobs.Job, actor, ip, id, base string) error {
	name := catalogue.DisplayName(id)
	text, tag := s.release(ctx, id, string(s.by[id].Compose))
	text = strings.ReplaceAll(text, catalogue.MediaPlaceholder, base)
	j.Logf("%s starts on release %s.", name, tag)
	env := []deploy.EnvEntry{
		{Name: "YARD_PUID", Value: fmt.Sprint(s.mustOwner().UID)},
		{Name: "YARD_PGID", Value: fmt.Sprint(s.mustOwner().GID)},
	}
	j.Progress(15, "Pulling and starting "+name)
	res, err := s.o.Deploy.Create(ctx, actor, ip, deploy.CreateRequest{Name: name, Slug: id, Compose: text, Env: env})
	if err != nil {
		var p *deploy.Problem
		if errors.As(err, &p) {
			return fmt.Errorf("install %s: %s", name, p.Message)
		}
		if missing, ok := diskguard.As(err); ok {
			return fmt.Errorf("install %s: %s", name, missing.Error())
		}
		return fmt.Errorf("install %s: %w", name, err)
	}
	return s.waitDeploy(ctx, id, res.JobID)
}

func (s *Service) mustOwner() hostfs.Owner {
	o, _ := s.ownerNow()
	return o
}

// errText is what a person reads for a recipe's error: the message, and never more than a line.
func errText(err error) string {
	msg := err.Error()
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	return msg
}
