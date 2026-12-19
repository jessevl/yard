// @file registries.go
// @description Sign-ins for private image registries: stored sealed, listed masked, tested with a token-authenticated GET on /v2/, and written as a Yard-owned docker config for `docker compose pull`.
// Used by: internal/server (wiring), internal/updates (Registry.Credentials), deploy and updates (through Runner).
//
// Docker's own config in the container's home is never read or written. Yard keeps its own directory under /srv/yard
// (mode 700, config.json mode 600, written through hostfs) and points DOCKER_CONFIG at it for docker commands, so a
// sign-in made here cannot leak into, or be changed by, anything else.
package registries

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/audit"
	"yard/internal/hostfs"
	"yard/internal/secrets"
	"yard/internal/updates"
)

// Mask stands in for a stored secret in API reads and is never stored itself.
const Mask = "********"

// DefaultDir is where the docker config lives; /srv/yard is mounted at the same path in the container.
const DefaultDir = "/srv/yard/registries"

// ErrInvalid marks input the person can fix.
var ErrInvalid = errors.New("invalid")

// ErrNotFound: no sign-in is stored for that registry.
var ErrNotFound = errors.New("no sign-in is stored for this registry")

var hostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?(:[0-9]{1,5})?$`)

// Service stores the credentials.
type Service struct {
	app    core.App
	box    *secrets.Box
	fs     *hostfs.FS
	client *updates.Registry
	dir    string
}

// New returns the service. client is the registry client used to test a sign-in; dir "" means DefaultDir.
func New(app core.App, box *secrets.Box, fs *hostfs.FS, client *updates.Registry, dir string) *Service {
	if dir == "" {
		dir = DefaultDir
	}
	return &Service{app: app, box: box, fs: fs, client: client, dir: dir}
}

// View is one sign-in as the API shows it.
type View struct {
	Host     string `json:"host"`
	Username string `json:"username"`
	// Secret is always Mask: the password or token is write-only.
	Secret string `json:"secret"`
}

// NormalizeHost turns what a person typed ("https://GHCR.io/", "index.docker.io") into the registry name image
// references use ("ghcr.io", "docker.io").
func NormalizeHost(s string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(s))
	h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
	h = strings.TrimRight(h, "/")
	switch h {
	case "index.docker.io", "registry-1.docker.io", "registry.hub.docker.com", "hub.docker.com":
		h = updates.DockerHub
	}
	if !hostRe.MatchString(h) {
		return "", fmt.Errorf("%w: %q is not a registry name like ghcr.io or nas.lan:5000", ErrInvalid, s)
	}
	return h, nil
}

// List returns every sign-in, by host, with the secrets masked.
func (s *Service) List() ([]View, error) {
	recs, err := s.app.FindAllRecords("registry_credentials")
	if err != nil {
		return nil, fmt.Errorf("list registry credentials: %w", err)
	}
	out := make([]View, 0, len(recs))
	for _, r := range recs {
		out = append(out, View{Host: r.GetString("host"), Username: r.GetString("username"), Secret: Mask})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out, nil
}

// Add stores a sign-in, replacing the one for the same registry. For an existing registry an empty or masked secret
// keeps the stored one, so the user name can be edited without retyping the token.
func (s *Service) Add(ctx context.Context, actor, host, username, secret string) (View, error) {
	h, err := NormalizeHost(host)
	if err != nil {
		return View{}, err
	}
	username = strings.TrimSpace(username)
	if username == "" || len(username) > 200 || strings.ContainsAny(username, ":\r\n") {
		return View{}, fmt.Errorf("%w: the user name is required and cannot contain a colon", ErrInvalid)
	}
	rec, err := s.app.FindFirstRecordByData("registry_credentials", "host", h)
	existing := err == nil
	if !existing {
		col, cerr := s.app.FindCollectionByNameOrId("registry_credentials")
		if cerr != nil {
			return View{}, fmt.Errorf("registry credentials: %w", cerr)
		}
		rec = core.NewRecord(col)
	}
	switch {
	case secret == "" || secret == Mask:
		if !existing {
			return View{}, fmt.Errorf("%w: the password or token is required", ErrInvalid)
		}
	case len(secret) > 3000 || strings.ContainsAny(secret, "\r\n"):
		return View{}, fmt.Errorf("%w: the password or token is not valid", ErrInvalid)
	default:
		sealed, serr := s.box.Seal(secret)
		if serr != nil {
			return View{}, fmt.Errorf("seal registry secret: %w", serr)
		}
		rec.Set("secret", sealed)
	}
	rec.Set("host", h)
	rec.Set("username", username)
	if err := s.app.Save(rec); err != nil {
		return View{}, fmt.Errorf("save registry credentials for %s: %w", h, err)
	}
	s.audit(actor, "registry.save", h, username)
	view := View{Host: h, Username: username, Secret: Mask}
	if err := s.Sync(ctx, actor); err != nil {
		return view, fmt.Errorf("saved, but the docker sign-in file was not written: %w", err)
	}
	return view, nil
}

// InstallUser is the user name install.sh and the self-update credential use with the token; ghcr.io ignores it.
const InstallUser = "yard"

// AddFromInstall stores the token install.sh handed over as the sign-in for ghcr.io, so the proxy and the apps pull
// their private images from the first start. A ghcr.io sign-in that already exists (a repair run on a box where the
// person set their own) is left untouched. The audit actor is "install"; Add seals, audits and writes the docker config.
func (s *Service) AddFromInstall(ctx context.Context, token string) error {
	if _, err := s.app.FindFirstRecordByData("registry_credentials", "host", "ghcr.io"); err == nil {
		return nil
	}
	_, err := s.Add(ctx, "install", "ghcr.io", InstallUser, token)
	return err
}

// Remove deletes the sign-in for host.
func (s *Service) Remove(ctx context.Context, actor, host string) error {
	h, err := NormalizeHost(host)
	if err != nil {
		return err
	}
	rec, err := s.app.FindFirstRecordByData("registry_credentials", "host", h)
	if err != nil {
		return ErrNotFound
	}
	if err := s.app.Delete(rec); err != nil {
		return fmt.Errorf("remove registry credentials for %s: %w", h, err)
	}
	s.audit(actor, "registry.remove", h, rec.GetString("username"))
	if err := s.Sync(ctx, actor); err != nil {
		return fmt.Errorf("removed, but the docker sign-in file was not updated: %w", err)
	}
	return nil
}

// Test asks the registry whether the stored sign-in works: a GET on /v2/ answered with the credentials the
// registry's challenge asks for. nil means it works; updates.ErrUnauthorized means the registry said no.
func (s *Service) Test(ctx context.Context, host string) error {
	h, err := NormalizeHost(host)
	if err != nil {
		return err
	}
	cred, ok := s.Lookup(h)
	if !ok {
		return ErrNotFound
	}
	return s.client.CheckLogin(ctx, h, cred)
}

// Lookup is updates.Registry.Credentials: the sign-in for a registry name, unsealed. A secret that cannot be opened
// (the key changed) counts as none, so the check shows "needs sign-in" instead of sending garbage.
func (s *Service) Lookup(registry string) (updates.Credential, bool) {
	rec, err := s.app.FindFirstRecordByData("registry_credentials", "host", registry)
	if err != nil {
		return updates.Credential{}, false
	}
	plain, err := s.box.Open(rec.GetString("secret"))
	if err != nil {
		s.app.Logger().Error("registry credentials cannot be opened", "host", registry)
		return updates.Credential{}, false
	}
	return updates.Credential{Username: rec.GetString("username"), Secret: plain}, true
}

// ConfigDir is the DOCKER_CONFIG directory docker commands should use, or "" while no sign-in is stored.
func (s *Service) ConfigDir() string {
	n, err := s.app.CountRecords("registry_credentials")
	if err != nil || n == 0 {
		return ""
	}
	return s.dir
}

// configKey is the name docker's config.json uses for a registry: Docker Hub has a historical URL.
func configKey(host string) string {
	if host == updates.DockerHub {
		return "https://index.docker.io/v1/"
	}
	return host
}

// Sync rewrites <dir>/config.json from the stored credentials (mode 600 in a 700 directory), or removes it when none
// are left. Only Yard's own directory is touched; the audit record of the write carries a hash, never the content.
func (s *Service) Sync(_ context.Context, actor string) error {
	recs, err := s.app.FindAllRecords("registry_credentials")
	if err != nil {
		return fmt.Errorf("list registry credentials: %w", err)
	}
	path := s.dir + "/config.json"
	if len(recs) == 0 {
		return s.fs.Remove(actor, path)
	}
	auths := map[string]map[string]string{}
	for _, r := range recs {
		h := r.GetString("host")
		cred, ok := s.Lookup(h)
		if !ok {
			continue
		}
		auths[configKey(h)] = map[string]string{"auth": base64.StdEncoding.EncodeToString([]byte(cred.Username + ":" + cred.Secret))}
	}
	data, err := json.MarshalIndent(map[string]any{"auths": auths}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode docker config: %w", err)
	}
	if _, err := s.fs.MkdirAll(actor, s.dir, 0o700, nil); err != nil {
		return err
	}
	return s.fs.WriteFile(actor, path, append(data, '\n'), 0o600, nil)
}

// audit records a change. The detail names the user, never the secret.
func (s *Service) audit(actor, action, host, username string) {
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: action, Target: host, Detail: map[string]any{"username": username}}); err != nil {
		s.app.Logger().Error("audit write failed", "action", action, "error", err)
	}
}
