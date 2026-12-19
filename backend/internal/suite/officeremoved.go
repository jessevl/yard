// @file officeremoved.go
// @description Takes a separate document server out of Drift's compose file. Some installs have Euro-Office there,
// added by Yard: a second service named office with Yard's label, three
// volumes, a route of its own (drift-office) and four variables. Drift edits documents itself and
// ignores those variables, so on Yard's start and after every deploy of Drift a Drift whose file still has Yard's
// service is rewritten without it: the service, its volumes block and its variable lines leave the file, the variables
// leave .env and the sealed record, the recreate removes the container (--remove-orphans), the route goes, and the
// three volumes go too, but only those compose made for Drift's own project (the labels say so): they hold the editor's
// cache, logs and proof keys, never a document. Every step is in the job's log; the volumes are audited one by one.
// Used by: suiteapps.go (SyncAll, Sync), internal/server (the route and the engine).
package suite

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"yard/internal/audit"
	"yard/internal/deploy"
	"yard/internal/docker"
	"yard/internal/jobs"
)

// JobOfficeRemoved is the kind of the job that takes the document server out of Drift.
const JobOfficeRemoved = "suite.office-removed"

// officeApp is the only app Yard ever gave the document server.
const officeApp = "drift"

// OfficeRouteApp is the key of the former editor's route in the routes list.
const OfficeRouteApp = "drift-office"

// officeMarker is the label Yard put on the service: a service named office without it is the person's, left alone.
const officeMarker = "yard.name: Euro-Office"

// officeVars are the variables the switch gave Drift.
var officeVars = []string{"DRIFT_OFFICE_URL", "DRIFT_OFFICE_PUBLIC_URL", "DRIFT_WOPI_HOST_URL", "DRIFT_OFFICE_SECRET"}

// officeVolumes are the compose volumes of the service: the editor's proof keys, cache and logs.
var officeVolumes = []string{"office-data", "office-lib", "office-log"}

// OfficeCleanup is what removing the document server needs from outside the suite: its route and the engine's volumes.
type OfficeCleanup interface {
	RemoveOfficeRoute(ctx context.Context, actor string) error
	Volumes(ctx context.Context) ([]docker.Volume, error)
	RemoveVolume(ctx context.Context, name string) error
}

// hasYardOffice reports whether the compose file still has the service Yard added.
func hasYardOffice(text string) bool {
	return strings.Contains(text, "\n  office:\n") && strings.Contains(text, officeMarker)
}

// withoutOffice takes the service, its volumes block and Drift's variable lines out of the file.
func withoutOffice(text string) string {
	text = withoutEnvLines(text, officeVars...)
	if i := strings.Index(text, "\n  office:\n"); i >= 0 {
		text = strings.TrimRight(text[:i], "\n") + "\n"
	}
	if i := strings.Index(text, "\nvolumes:\n  office-data:"); i >= 0 {
		text = text[:i+1]
	}
	return text
}

// formerOfficeVolumes picks the volumes compose made for the service in Drift's project: the compose labels name the
// project and the volume, and the name is compose's <project>_<volume>. A volume made by hand or by another project
// with the same name has other labels and stays.
func formerOfficeVolumes(vs []docker.Volume, project string) []string {
	var out []string
	for _, v := range vs {
		if v.Labels[docker.LabelProject] != project {
			continue
		}
		for _, name := range officeVolumes {
			if v.Labels[docker.LabelVolume] == name && v.Name == project+"_"+name {
				out = append(out, v.Name)
			}
		}
	}
	return out
}

// RemoveFormerOffice queues the job when Drift's file still has Yard's document server and returns its id, or "" when
// there is nothing to do. A Drift that is not deployed waits: its next deploy calls Sync, which calls this again.
func (s *Service) RemoveFormerOffice(actor string) string {
	if state, installed := s.deploy.State(officeApp); !installed || state != deploy.StateDeployed {
		return ""
	}
	text, err := s.deploy.ComposeText(officeApp)
	if err != nil {
		s.app.Logger().Error("document server removal: read Drift's file", "error", err)
		return ""
	}
	if !hasYardOffice(text) {
		return ""
	}
	if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: JobOfficeRemoved, Target: "app:" + officeApp, Detail: map[string]any{"app": officeApp}}); err != nil {
		s.app.Logger().Error("document server removal: audit", "error", err)
		return ""
	}
	job, err := s.jobs.Start(actor, JobOfficeRemoved, "app:"+officeApp, s.officeRemovedJob(actor))
	if err != nil {
		s.app.Logger().Error("document server removal: queue the job", "error", err)
		return ""
	}
	return job.ID
}

// officeRemovedJob checks again when it runs (it may have queued behind other jobs on Drift).
func (s *Service) officeRemovedJob(actor string) jobs.Func {
	return func(ctx context.Context, j *jobs.Job) error {
		if state, installed := s.deploy.State(officeApp); !installed || state != deploy.StateDeployed {
			j.Logf("Drift is not deployed; the document server is taken out at its next deploy.")
			return nil
		}
		text, err := s.deploy.ComposeText(officeApp)
		if err != nil {
			return fmt.Errorf("read Drift's file: %w", err)
		}
		if !hasYardOffice(text) {
			j.Logf("Drift's file no longer has the document server.")
			return nil
		}
		project, err := s.deploy.Project(officeApp)
		if err != nil {
			return err
		}
		j.Progress(10, "Taking the document server out of Drift")
		j.Logf("Drift edits documents itself now; removing the office service, its volumes block and %s.", strings.Join(officeVars, ", "))
		if err := s.deploy.Reconfigure(ctx, j, actor, officeApp, deploy.Change{Compose: withoutOffice, Remove: officeVars}); err != nil {
			return err
		}
		j.Logf("Removed the office container (Drift was recreated without it).")
		c := s.opts.OfficeCleanup
		if c == nil {
			return nil
		}
		j.Progress(70, "Removing the document server's address")
		if err := c.RemoveOfficeRoute(ctx, actor); err != nil {
			return fmt.Errorf("remove the route %s: %w", OfficeRouteApp, err)
		}
		j.Logf("Removed the route %s, if it was there.", OfficeRouteApp)
		j.Progress(85, "Removing the document server's volumes")
		return s.removeOfficeVolumes(ctx, j, actor, c, project)
	}
}

func (s *Service) removeOfficeVolumes(ctx context.Context, j *jobs.Job, actor string, c OfficeCleanup, project string) error {
	vs, err := c.Volumes(ctx)
	if err != nil {
		return err
	}
	names := formerOfficeVolumes(vs, project)
	if len(names) == 0 {
		j.Logf("No volume of the document server was left.")
		return nil
	}
	var errs []error
	for _, name := range names {
		if err := c.RemoveVolume(ctx, name); err != nil {
			j.Logf("Could not remove the volume %s: %v", name, err)
			errs = append(errs, err)
			continue
		}
		j.Logf("Removed the volume %s.", name)
		s.app.Logger().Info("document server removal: volume removed", "volume", name)
		if err := audit.Log(s.app, audit.Entry{Actor: actor, Action: "docker.volume.remove", Target: "volume:" + name, Detail: map[string]any{"project": project, "reason": JobOfficeRemoved}}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
