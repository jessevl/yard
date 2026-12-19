// @file apt.go
// @description The example box's apt: a short list of pending updates (three of them security) that `apt-get dist-upgrade` clears, the Docker hold, and the commands host updates and unattended upgrades send.
// Used by: New in fakehost.go; internal/host seeds the dpkg status file the same story needs.
package fakehost

import (
	"slices"
	"strings"
	"sync"

	"yard/internal/hostexec"
)

// aptPending is what `apt-get -s dist-upgrade` prints on the example box, in apt's own format (Ubuntu 24.04).
const aptPending = `Reading package lists...
Calculating upgrade...
Inst libc6 [2.39-0ubuntu8.2] (2.39-0ubuntu8.3 Ubuntu:24.04/noble-updates, Ubuntu:24.04/noble-security [amd64])
Inst openssl [3.0.13-0ubuntu3.2] (3.0.13-0ubuntu3.4 Ubuntu:24.04/noble-updates, Ubuntu:24.04/noble-security [amd64])
Inst python3-urllib3 [2.0.7-1ubuntu0.1] (2.0.7-1ubuntu0.2 Ubuntu:24.04/noble-updates, Ubuntu:24.04/noble-security [all])
Inst tzdata [2024a-3ubuntu1.1] (2024b-0ubuntu0.24.04.1 Ubuntu:24.04/noble-updates [all])
`

// DpkgStatus is the example box's installed packages that Yard reads: Docker from Docker's repository, the running
// kernel and unattended-upgrades.
const DpkgStatus = `Package: docker-ce
Status: install ok installed
Version: 5:28.4.0-1~ubuntu.24.04~noble

Package: docker-ce-cli
Status: install ok installed
Version: 5:28.4.0-1~ubuntu.24.04~noble

Package: containerd.io
Status: install ok installed
Version: 1.7.22-1

Package: docker-compose-plugin
Status: install ok installed
Version: 2.29.7-1~ubuntu.24.04~noble

Package: linux-image-6.8.0-85-generic
Status: install ok installed
Version: 6.8.0-85.85

Package: linux-image-generic
Status: install ok installed
Version: 6.8.0-85.85

Package: unattended-upgrades
Status: install ok installed
Version: 2.9.1+nmu4ubuntu1

`

type apt struct {
	mu      sync.Mutex
	pending bool
}

// installApt registers the apt commands on ex.
func installApt(ex *hostexec.Fake) {
	a := &apt{pending: true}
	ex.Chain(func(c hostexec.Cmd) (hostexec.Answer, bool) {
		switch c.Name {
		case "apt-mark":
			if len(c.Args) == 1 && c.Args[0] == "showhold" {
				return hostexec.Answer{Stdout: "containerd.io\ndocker-ce\ndocker-ce-cli\ndocker-compose-plugin\n"}, true
			}
			return hostexec.Answer{}, true
		case "apt-get":
			return a.get(c.Args)
		}
		return hostexec.Answer{}, false
	})
}

func (a *apt) get(args []string) (hostexec.Answer, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case slices.Equal(args, []string{"update"}):
		return hostexec.Answer{Stdout: "Hit:1 http://archive.ubuntu.com/ubuntu noble InRelease\nReading package lists...\n"}, true
	case slices.Equal(args, []string{"-s", "dist-upgrade"}):
		if a.pending {
			return hostexec.Answer{Stdout: aptPending}, true
		}
		return hostexec.Answer{Stdout: "Reading package lists...\nCalculating upgrade...\n"}, true
	case slices.Contains(args, "dist-upgrade"):
		a.pending = false
		return hostexec.Answer{Stdout: "Reading package lists...\nSetting up libc6:amd64 (2.39-0ubuntu8.3) ...\nProcessing triggers for man-db ...\n"}, true
	case len(args) > 1 && args[0] == "-s":
		return hostexec.Answer{Stdout: "Reading package lists...\n"}, true
	case slices.Contains(args, "unattended-upgrades") || slices.Contains(args, "--only-upgrade") || slices.Contains(args, "-f"):
		return hostexec.Answer{Stdout: strings.Join(args, " ") + "\n"}, true
	}
	return hostexec.Answer{}, false
}
