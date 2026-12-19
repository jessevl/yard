// @file media.go
// @description The media stack as catalogue entries: the downloader SABnzbd with its embedded compose file and floor, the MediaRecipe it implements beyond Recipe (readiness, key rotation), and the MediaEnv recipes reach the world through. Every recipe lives in its own media_<app>.go and is tested against the recorded exchanges of the real apps.
// Used by: internal/media (setup, passwords), internal/server (wiring).
package catalogue

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"strings"

	"yard/internal/hostfs"
)

//go:embed files/*.yml
var mediaFiles embed.FS

// The network and the tree every media app mounts as /data.
const (
	// MediaNetwork is the external Docker network the media apps share; each joins it with its id as alias.
	MediaNetwork = "yard-media"
	// MediaDirName is the folder on the Files disk that holds the tree.
	MediaDirName = "media-stack"
	// Tree is the container's view of the tree.
	dataDir = "/data"
	// MediaPlaceholder in an embedded compose file stands for the media-stack folder's host path.
	MediaPlaceholder = "__MEDIA_DIR__"
)

// MediaTree is the folders below the media-stack folder, created with the yardshare owner.
var MediaTree = []string{
	"usenet", "usenet/incomplete", "usenet/complete", "usenet/complete/reel-series", "usenet/complete/reel-films",
	"media", "media/tv", "media/movies",
}

// MediaRecipe is a Recipe with what the media stack needs on top.
type MediaRecipe interface {
	Recipe
	// Ready makes one probe of the app's health call and returns nil when it answers.
	Ready(ctx context.Context, inst Instance) error
	// RotateKey puts a new key into the app's config file, with the app stopped.
	RotateKey(ctx context.Context, inst Instance, key string) error
}

// MediaFiles is the part of hostfs the recipes write config files through.
type MediaFiles interface {
	ReadFile(hostPath string) ([]byte, error)
	WriteFile(actor, hostPath string, data []byte, mode fs.FileMode, owner *hostfs.Owner) error
	MkdirAll(actor, hostPath string, mode fs.FileMode, owner *hostfs.Owner) (bool, error)
}

// MediaEnv is what the recipes reach the world through; everything is injected so a test can point it at a fake.
type MediaEnv struct {
	Client *http.Client
	// URL is where Yard reaches an app: http://127.0.0.1:<published port>.
	URL func(id string) string
	// Key is Yard's key for the app, or "" and an error when it has none.
	Key func(id string) (string, error)
	// ConfigDir is the host path of the app's /config.
	ConfigDir func(id string) string
	Files     MediaFiles
	// Owner is yardshare's ids.
	Owner func() (hostfs.Owner, error)
	// Stop and Start control the app's container, for passwords and keys that live in a file the app rewrites.
	Stop, Start func(ctx context.Context, id string) error
	// Names are the host names the app is reached by besides its id and loopback: its .local route names.
	Names func(id string) []string
}

// MediaIDs are the ids of the media entries, in the order they are set up.
var MediaIDs = []string{"sabnzbd"}

// DisplayName is an app's name as entries refer to it ("SABnzbd").
func DisplayName(id string) string {
	switch id {
	case "sabnzbd":
		return "SABnzbd"
	}
	return strings.ToUpper(id[:1]) + id[1:]
}

// internalPort is the port an app listens on inside the yard-media network, where the other apps reach it.
var internalPort = map[string]int{"sabnzbd": 8080}

// InternalPort is the port of an app on the yard-media network.
func InternalPort(id string) int { return internalPort[id] }

func mediaCompose(id string) ([]byte, error) {
	b, err := mediaFiles.ReadFile("files/" + id + ".yml")
	if err != nil {
		return nil, fmt.Errorf("read bundled file of %s: %w", id, err)
	}
	return b, nil
}

// MediaEntries are the media apps as entries.
func MediaEntries(env MediaEnv) ([]Entry, error) {
	type def struct {
		id, summary, image, floor string
		recipe                    MediaRecipe
	}
	defs := []def{
		{"sabnzbd", "Downloads from Usenet.", "lscr.io/linuxserver/sabnzbd", "5.1.3", newSABnzbd(env)},
	}
	var out []Entry
	for _, d := range defs {
		text, err := mediaCompose(d.id)
		if err != nil {
			return nil, err
		}
		var files []string
		if strings.Contains(string(text), "yard.files: "+dataDir) {
			files = []string{dataDir}
		}
		out = append(out, Entry{ID: d.id, Name: DisplayName(d.id), Summary: d.summary, Section: SectionMedia, Image: d.image, Floor: d.floor,
			Compose: text, WebPort: internalPort[d.id], Files: files, Recipe: d.recipe, InstallPath: "/api/yard/media/setup"})
	}
	return out, nil
}

// ensureConfigDir makes the app's /config folder, owned by yardshare, before the first start: left to Docker it would
// be root's and the app, running as yardshare, could not write to it.
func ensureConfigDir(env MediaEnv, inst Instance, id string, sub ...string) (string, error) {
	owner, err := env.Owner()
	if err != nil {
		return "", err
	}
	dir := env.ConfigDir(id)
	// MkdirAll gives the owner to the last folder only, so every level is made on its own.
	cur := dir
	var chain []string
	for _, s := range sub {
		cur += "/" + s
		chain = append(chain, cur)
	}
	for _, d := range append([]string{dir}, chain...) {
		if _, err := env.Files.MkdirAll(inst.Actor, d, 0o755, &owner); err != nil {
			return "", fmt.Errorf("make %s: %w", d, err)
		}
	}
	return cur, nil
}

// writeOnce writes a config file owned by yardshare only when it is not there: a file the app or a person has is
// never replaced.
func writeOnce(env MediaEnv, inst Instance, path string, data []byte, mode fs.FileMode) (bool, error) {
	if _, err := env.Files.ReadFile(path); err == nil {
		return false, nil
	}
	owner, err := env.Owner()
	if err != nil {
		return false, err
	}
	if err := env.Files.WriteFile(inst.Actor, path, data, mode, &owner); err != nil {
		return false, err
	}
	return true, nil
}

// serverNames is what an app's host name check lists: its id, loopback and its .local names.
func serverNames(env MediaEnv, id string) []string {
	names := []string{id, "localhost", "127.0.0.1"}
	if env.Names != nil {
		for _, n := range env.Names(id) {
			if n != "" {
				names = append(names, n)
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, n := range names {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// HasKey says whether Yard makes and keeps an API key for the app.
func HasKey(id string) bool { return id == "sabnzbd" }
