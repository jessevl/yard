// @file portconflict.go
// @description Turns a `docker compose up` failure caused by a published host port that something else holds into one plain sentence: "Port 8080 is in use by Portainer." The parser reads Docker's own error text (the 29.x "Bind for … failed: port is already allocated", the older "listen tcp4 …: bind: address already in use" and 29.x "failed to bind host port … address already in use"); the owner comes from the Engine API's list of containers and their published ports, so no new docker command is allowed on the host.
// Used by: internal/deploy (a deploy, a retry and a reconfigure) and actions.go (recreate, start, restart). It lives here because deploy imports apps.
package apps

import (
	"context"
	"fmt"
	"regexp"
	"strconv"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/docker"
)

// appsCollection is the PocketBase collection apps are stored in (migration 009), repeated from deploy to avoid an import cycle.
const appsCollection = "apps"

// PortConflict is the host port a failed `up` could not publish.
type PortConflict struct {
	Port int
	// Proto is "tcp" or "udp" when Docker's message says so, else "" (the "Bind for" form does not).
	Proto string
}

var portConflictPatterns = []*regexp.Regexp{
	regexp.MustCompile(`Bind for (?:\[[0-9a-fA-F:]*\]|[0-9.]*):(?P<port>\d+) failed: port is already allocated`),
	regexp.MustCompile(`listen (?P<proto>tcp|udp)[46]? (?:\[[0-9a-fA-F:]*\]|[0-9.]*):(?P<port>\d+): bind: address already in use`),
	// "failed to bind host port for 0.0.0.0:8080:172.18.0.2:8080/tcp": the host port comes first, the protocol ends the container side.
	regexp.MustCompile(`failed to bind host port for (?:\[[0-9a-fA-F:]*\]|[0-9.]*):(?P<port>\d+):\S*?/(?P<proto>tcp|udp): address already in use`),
}

// ParsePortConflict finds a port-in-use error in compose's stderr. It is a pure function over Docker's text.
func ParsePortConflict(stderr string) (PortConflict, bool) {
	for _, re := range portConflictPatterns {
		m := re.FindStringSubmatch(stderr)
		if m == nil {
			continue
		}
		var pc PortConflict
		for i, name := range re.SubexpNames() {
			switch name {
			case "port":
				pc.Port, _ = strconv.Atoi(m[i])
			case "proto":
				pc.Proto = m[i]
			}
		}
		if pc.Port >= 1 && pc.Port <= 65535 {
			return pc, true
		}
	}
	return PortConflict{}, false
}

// PortOwner names what holds a host port: the Yard app (by its name) or the compose project or container that publishes
// it, or "another program" when no container does (the host's own sshd, a service outside Docker). The project being
// deployed is skipped: it cannot be in conflict with itself.
func PortOwner(ctx context.Context, engine docker.Engine, app core.App, pc PortConflict, exceptProject string) string {
	cs, err := engine.Containers(ctx)
	if err != nil {
		return "another program"
	}
	for _, c := range cs {
		if c.State != "running" {
			continue
		}
		proj := c.Labels[docker.LabelProject]
		if proj != "" && proj == exceptProject {
			continue
		}
		for _, p := range c.Ports {
			if int(p.PublicPort) != pc.Port || (pc.Proto != "" && p.Type != "" && p.Type != pc.Proto) {
				continue
			}
			if proj != "" {
				if rec, err := app.FindFirstRecordByFilter(appsCollection, "project = {:p}", dbx.Params{"p": proj}); err == nil {
					if name := rec.GetString("name"); name != "" {
						return name
					}
				}
				return proj
			}
			return c.Name()
		}
	}
	return "another program"
}

// PortMessage is the sentence a person reads for a port that is taken.
func PortMessage(pc PortConflict, owner string) string {
	return fmt.Sprintf("Port %d is in use by %s. Change this app's port, or stop what holds it, and try again.", pc.Port, owner)
}
