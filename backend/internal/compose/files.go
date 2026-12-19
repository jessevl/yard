// @file files.go
// @description The compose files of a Yard-managed app: its own plus the rollback pin Yard's updater writes next to it, so every `docker compose` call for the app agrees on the images to run.
// Used by: internal/updates (writes and removes the pin), internal/deploy (redeploy, remove), internal/apps (recreate).
//
// Lives here, not in internal/updates, so deploy and apps can share it without importing the updater.
package compose

import (
	"os"
	"path"
)

// PinFile is the name of the rollback override, inside the app's directory.
const PinFile = "yard.rollback.yml"

// HasPin reports whether dir holds a rollback pin on the file system this process sees.
func HasPin(dir string) bool {
	_, err := os.Stat(path.Join(dir, PinFile))
	return err == nil
}

// Files are the -f files for an app's compose commands: nil when there is no pin (compose finds its own files), else
// the given config files (compose.yml in dir when none are given) followed by the pin. Without the pin a restart or
// redeploy would recreate the containers from the tags again.
func Files(dir string, configFiles []string) []string { return WithPin(dir, configFiles, HasPin(dir)) }

// WithPin is Files for a caller that already knows whether the pin exists (deploy asks hostfs).
func WithPin(dir string, configFiles []string, pinned bool) []string {
	if !pinned {
		return nil
	}
	if len(configFiles) == 0 {
		configFiles = []string{path.Join(dir, "compose.yml")}
	}
	return append(append([]string(nil), configFiles...), path.Join(dir, PinFile))
}
