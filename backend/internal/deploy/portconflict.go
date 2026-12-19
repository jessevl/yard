// @file portconflict.go
// @description The port-in-use parser and its sentence now live in internal/apps (recreate and the start paths need them too, and deploy imports apps); this file keeps deploy's names for them.
// Used by: run.go (step), so a deploy, a retry and a reconfigure all say it.
package deploy

import (
	"context"

	"yard/internal/apps"
)

// PortConflict is the host port a failed `up` could not publish.
type PortConflict = apps.PortConflict

// ParsePortConflict finds a port-in-use error in compose's stderr.
func ParsePortConflict(stderr string) (PortConflict, bool) { return apps.ParsePortConflict(stderr) }

func (s *Service) portOwner(ctx context.Context, pc PortConflict, exceptProject string) string {
	return apps.PortOwner(ctx, s.engine, s.app, pc, exceptProject)
}

func portMessage(pc PortConflict, owner string) string { return apps.PortMessage(pc, owner) }
