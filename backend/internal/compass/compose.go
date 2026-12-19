// @file compose.go
// @description Compass's compose file, written by Yard under <DataRoot>/compass: one service, container yard-compass, on its project's own default network only (Yard reaches it there; the apps' networks are joined at run time, network.go), never a published port, its data folder as /data (models, the disposable cache and the token store), and, when the host's NVIDIA card can be used, the card reserved for it. An image built on this box is never pulled.
// Used by: service.go, lifecycle.go.
package compass

import (
	"fmt"
	"strings"
)

// Names Yard uses for Compass. ContainerName is also on internal/apps' list of Yard's own containers.
const (
	Project       = "yard-compass"
	ContainerName = "yard-compass"
	// Port is where Compass listens inside the container.
	Port = 8040
	// URL is the address the apps are given: the network alias and the port.
	URL = "http://compass:8040"
)

// Spec is what the compose file depends on.
type Spec struct {
	Image   string
	DataDir string
	GPU     bool
	// Local is an image built on this box: `pull_policy: never`, so a missing one never comes from Docker Hub.
	Local bool
}

// ComposeFile renders the file. The image and the folder come from Yard (a pinned reference, its own data root),
// never from a person.
func ComposeFile(s Spec) string {
	device := "cpu"
	if s.GPU {
		device = "auto"
	}
	pull := ""
	if s.Local {
		pull = "    pull_policy: never\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `# @file compose.yml
# @description Compass, the suite's local AI companion, written by Yard. Changes are overwritten; switch it in Settings, Compass.
name: %s
services:
  compass:
    image: %s
%s    container_name: %s
    restart: unless-stopped
    environment:
      COMPASS_DEVICE: %s
    volumes:
      - %s:/data
    labels:
      yard.system: "true"
      yard.name: Compass
`, Project, s.Image, pull, ContainerName, device, s.DataDir)
	if s.GPU {
		b.WriteString(`    deploy:
      resources:
        reservations:
          devices:
            - driver: nvidia
              count: 1
              capabilities: [gpu]
`)
	}
	return b.String()
}
