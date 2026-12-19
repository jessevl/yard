// @file gpu.go
// @description What Compass can run on, as internal/graphics sees the server's NVIDIA card: Compass gets the card only when it is usable and otherwise runs on the processor, also when Docker refuses the card at a start. Detect, never require.
// Used by: service.go (status and the compose file), lifecycle.go (a refused start).
package compass

import (
	"errors"
	"strings"

	"yard/internal/hostexec"
)

// GPU is what Settings, Compass says about the graphics card.
type GPU struct {
	// Present is true when the host has an NVIDIA graphics card.
	Present bool `json:"present"`
	// Name is the card's model ("NVIDIA RTX A2000").
	Name string `json:"name,omitempty"`
	// Usable is true when Docker can hand the card to a container: Compass is started with it.
	Usable bool `json:"usable"`
}

// cardRefused tells a start that failed on the card from any other: Docker has no "nvidia" device driver (it started
// before the toolkit was installed), or NVIDIA's part of the start failed.
func cardRefused(err error) bool {
	msg := err.Error()
	var exit *hostexec.ExitError
	if errors.As(err, &exit) {
		msg = exit.Stderr
	}
	msg = strings.ToLower(msg)
	for _, s := range []string{"could not select device driver", "nvidia-container-cli", "nvidia-container-runtime", "cdi device injection failed"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}
