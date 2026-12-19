// @file apps.go
// @description The four bundled suite apps: their ids, ports and env prefixes, the compose file each ships (embedded, copied from the app's deploy/yard.yml at release) and the minimum release version (versions.json: the first release that carries the setup claim). A new install writes the newest release its registry lists into that file, and the bundled version only when that cannot be found or is older (resolve.go). The list is fixed: there is no remote index and no way to add an entry.
// Used by: install.go, api.go, suiteapps.go.
package suite

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed files/*.yml versions.json
var bundled embed.FS

// App is one bundled app.
type App struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Summary string `json:"summary"`
	// Port is the container port the compose file publishes on 127.0.0.1; the claim call goes to it.
	Port int `json:"port"`
	// Prefix is the env prefix: <Prefix>_PUBLIC_URL, <Prefix>_SETUP_TOKEN and <Prefix>_TRUSTED_PROXY_HEADERS.
	Prefix string `json:"-"`
	// Repo is the image repository without a tag.
	Repo string `json:"-"`
	// EnvReset is the variable that resets the admin password at start: <PREFIX>_RESET_ADMIN_PASSWORD.
	EnvReset string `json:"-"`
	// EnvResetEmail names the account to reset (<PREFIX>_RESET_ADMIN_EMAIL).
	EnvResetEmail string `json:"-"`
	// ResetSince is the first release that honours EnvReset; older ones ignore it. Empty means every release does.
	ResetSince string `json:"-"`
	// LinkedSince is the first release that reads <PREFIX>_LINKED (Drift's linked folders); empty means the app
	// has no linked folders.
	LinkedSince string `json:"-"`
	// PasswordMin (characters) and PasswordMax (bytes) are the app's own password rules; 0 takes Yard's defaults (8
	// and 72, bcrypt's limit). A reset outside them would be refused by the app at start, where only its log says so.
	PasswordMin int `json:"-"`
	PasswordMax int `json:"-"`
	// DBAdmin is true when the app runs on PocketBase and honours <PREFIX>_ALLOW_ADMIN_UI (Harbour 0.1.0, Drift 0.1.8,
	// Lighthouse 0.2.0, the PocketBase port, and Reel 0.1.0: every release Yard installs).
	DBAdmin bool `json:"-"`
	// SecretKey is true when the app also takes a generated SECRET_KEY (Lighthouse, Reel).
	SecretKey bool `json:"-"`
	// Media is true for an app that joins the media stack (Reel): it mounts the media-stack tree as /data like
	// the media apps, runs as yardshare (PUID, PGID), joins the yard-media network and is handed SABnzbd's address and
	// key when Yard installed SABnzbd (media.go).
	Media bool `json:"-"`
	// SuiteAppsVar names the variable that hands the app Yard's address and the other installed suite apps' addresses
	// ("Name=https://address" pairs, suiteapps.go): <PREFIX>_SUITE_APPS. Every app takes it: the app switcher in its rail
	// lists them.
	SuiteAppsVar string `json:"-"`
	// KeyedPaths are the paths the app protects with its own key, not with a sign-in: public share links, sync clients
	// and signed streams. A route with "keyed doors" lets exactly these past Yard's sign-in when the app is public.
	// Patterns as Caddy's path matcher reads them (a trailing /* is a prefix).
	KeyedPaths []string `json:"-"`
}

// DriftLinkedSince is the first Drift release that reads DRIFT_LINKED: see docs/api/linked.md
// in Drift.
const DriftLinkedSince = "0.2.0"

// DriftKeyedPaths are Drift's key-checked paths (read from Drift's routes): public share links, file requests and public
// forms with their pages (/s/, /r/, /f/) and their APIs (/api/public/...: a link's token is the key, a password a second
// one), WebDAV with app passwords, and the static files the share pages load (they carry no data).
var DriftKeyedPaths = []string{"/s/*", "/r/*", "/f/*", "/api/public/s/*", "/api/public/r/*", "/api/public/r-tus/*", "/api/public/f/*", "/dav/*", "/assets/*"}

// IDs are the slugs of the bundled apps.
func IDs() []string {
	out := make([]string, 0, len(Apps))
	for _, a := range Apps {
		out = append(out, a.ID)
	}
	return out
}

// KeyedDoorPaths maps each app to its key-checked paths, for the proxy (network.Options.KeyedPaths).
func KeyedDoorPaths() map[string][]string {
	out := map[string][]string{}
	for _, a := range Apps {
		if len(a.KeyedPaths) > 0 {
			out[a.ID] = append([]string(nil), a.KeyedPaths...)
		}
	}
	return out
}

// Apps are the suite, in the order they are offered.
var Apps = []App{
	{ID: "harbour", Name: "Harbour", Summary: "Mail, calendar and contacts for the household.", Port: 8070, Prefix: "HARBOUR", Repo: "ghcr.io/jessevl/harbour", EnvReset: "HARBOUR_RESET_ADMIN_PASSWORD", EnvResetEmail: "HARBOUR_RESET_ADMIN_EMAIL", ResetSince: "0.1.2", PasswordMin: 10, PasswordMax: 71, DBAdmin: true, SuiteAppsVar: "HARBOUR_SUITE_APPS", KeyedPaths: []string{"/s/*", "/dav/*", "/.well-known/caldav", "/.well-known/carddav", "/api/feed/*"}},
	{ID: "drift", Name: "Drift", Summary: "Notes, tasks and files.", Port: 8090, Prefix: "DRIFT", Repo: "ghcr.io/jessevl/drift", EnvReset: "DRIFT_RESET_ADMIN_PASSWORD", EnvResetEmail: "DRIFT_RESET_ADMIN_EMAIL", ResetSince: "0.1.9", LinkedSince: DriftLinkedSince, PasswordMax: 71, DBAdmin: true, SuiteAppsVar: "DRIFT_SUITE_APPS", KeyedPaths: DriftKeyedPaths},
	{ID: "lighthouse", Name: "Lighthouse", Summary: "Reading, kept in one place.", Port: 3011, Prefix: "LIGHTHOUSE", Repo: "ghcr.io/jessevl/lighthouse", SecretKey: true, EnvReset: "LIGHTHOUSE_RESET_ADMIN_PASSWORD", EnvResetEmail: "LIGHTHOUSE_RESET_ADMIN_EMAIL", ResetSince: "0.2.0", DBAdmin: true, SuiteAppsVar: "LIGHTHOUSE_SUITE_APPS"},
	// Reel takes 8 characters to 72 bytes (its accounts.ValidPassword), Yard's defaults, and honours the reset and
	// REEL_ALLOW_ADMIN_UI from its first release.
	{ID: "reel", Name: "Reel", Summary: "Films and series: find, download through SABnzbd, watch.", Port: 3014, Prefix: "REEL", Repo: "ghcr.io/jessevl/reel", SecretKey: true, EnvReset: "REEL_RESET_ADMIN_PASSWORD", EnvResetEmail: "REEL_RESET_ADMIN_EMAIL", ResetSince: "0.1.0", DBAdmin: true, Media: true, SuiteAppsVar: "REEL_SUITE_APPS", KeyedPaths: []string{"/stream/*"}},
}

// DashboardApps are the slugs of the apps with a database admin switch, for the proxy's /_/ rule.
func DashboardApps() []string {
	var out []string
	for _, a := range Apps {
		if a.DBAdmin {
			out = append(out, a.ID)
		}
	}
	return out
}

// Find returns the bundled app with this id.
func Find(id string) (App, bool) {
	for _, a := range Apps {
		if a.ID == id {
			return a, true
		}
	}
	return App{}, false
}

// Version is the minimum release: the one the bundled file names, and the floor for a new install.
func (a App) Version() (string, error) {
	b, err := bundled.ReadFile("versions.json")
	if err != nil {
		return "", fmt.Errorf("read versions: %w", err)
	}
	var v map[string]string
	if err := json.Unmarshal(b, &v); err != nil {
		return "", fmt.Errorf("parse versions: %w", err)
	}
	if v[a.ID] == "" {
		return "", fmt.Errorf("no version for %s", a.ID)
	}
	return v[a.ID], nil
}

// Image is the image reference of the minimum release, as the bundled file has it.
func (a App) Image() (string, error) {
	v, err := a.Version()
	if err != nil {
		return "", err
	}
	return a.Repo + ":" + v, nil
}

// Compose is the bundled compose file.
func (a App) Compose() (string, error) {
	b, err := bundled.ReadFile("files/" + a.ID + ".yml")
	if err != nil {
		return "", fmt.Errorf("read bundled file of %s: %w", a.ID, err)
	}
	return string(b), nil
}

// ComposeFor is the bundled compose file with the image set to repo:tag, the release a new install starts on. repo is
// a.Repo except on a dev box with a local suite registry (Service.repo).
func (a App) ComposeFor(repo, tag string) (string, error) {
	text, err := a.Compose()
	if err != nil {
		return "", err
	}
	min, err := a.Image()
	if err != nil {
		return "", err
	}
	old := "image: " + min + "\n"
	if !strings.Contains(text, old) {
		return "", fmt.Errorf("bundled file of %s does not name %s", a.ID, min)
	}
	return strings.Replace(text, old, "image: "+repo+":"+tag+"\n", 1), nil
}

// Variable names for this app.
func (a App) publicURLVar() string      { return a.Prefix + "_PUBLIC_URL" }
func (a App) setupTokenVar() string     { return a.Prefix + "_SETUP_TOKEN" }
func (a App) adminUIVar() string        { return a.Prefix + "_ALLOW_ADMIN_UI" }
func (a App) trustedHeadersVar() string { return a.Prefix + "_TRUSTED_PROXY_HEADERS" }

// TrustedProxyHeader is the header Yard's proxy (Caddy) sets, and so the one every app is told to trust.
const TrustedProxyHeader = "X-Forwarded-For"
