// @file plan.go
// @description Works out what an app's backup consists of: its compose directory, bind mounts and volumes, the databases to dump, what to leave out (Yard folders the app only uses), and whether to dump, pause or copy live. Also stops and starts an app's containers around a copy.
// Used by: run.go, restore_app.go, coverage.go, hook.go.
package backups

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"yard/internal/compose"
	"yard/internal/docker"
	"yard/internal/hostexec"
)

// appPlan is everything needed to back up, and later restore, one app.
type appPlan struct {
	Slug    string
	Project string
	Dir     string
	// Paths are what restic is given, as this container sees them.
	Paths    []string
	Excludes []string
	DBs      []DBSpec
	// Mode is the resolved consistency: dump, stop or live.
	Mode        string
	ConfigFiles []string
	Containers  []docker.ContainerDetails
	Running     bool
	// LeftOut names the Yard folders the app uses that are not part of its backup.
	LeftOut []string
}

// skipMount lists container paths that are not data: sockets, devices and kernel file systems.
var skipSource = []string{"/var/run", "/run", "/proc", "/sys", "/dev", "/etc/localtime", "/etc/timezone", "/etc/hosts", "/etc/resolv.conf"}

func skippable(src string) bool {
	// Docker's own data is not an app's, except the named volumes inside it.
	if src == "/var/lib/docker" || strings.HasPrefix(src, "/var/lib/docker/") && !strings.HasPrefix(src, "/var/lib/docker/volumes/") {
		return true
	}
	for _, p := range skipSource {
		if src == p || strings.HasPrefix(src, p+"/") {
			return true
		}
	}
	return src == "" || src == "/"
}

// appTarget finds an app's compose project, directory and containers.
func (s *Service) appTarget(ctx context.Context, slug string) (project, dir string, cs []docker.Container, err error) {
	project, dir = slug, path.Join(s.o.AppsDir, slug)
	if rec, e := s.o.App.FindFirstRecordByData("apps", "slug", slug); e == nil {
		if p := rec.GetString("project"); p != "" {
			project = p
		}
		if d := rec.GetString("dir"); d != "" {
			dir = d
		}
	}
	all, err := s.o.Docker.Containers(ctx)
	if err != nil {
		return "", "", nil, fmt.Errorf("list containers: %w", err)
	}
	for _, c := range all {
		if c.Labels[docker.LabelProject] == project && c.Labels[docker.LabelOneoff] != "True" {
			cs = append(cs, c)
		}
	}
	return project, dir, cs, nil
}

// planApp builds the plan for slug. consistency is the person's choice for the app ("" or auto lets labels and
// detection decide); def is the job's default. The app's own files folders are in.
func (s *Service) planApp(ctx context.Context, slug, consistency, def string) (appPlan, error) {
	return s.plan(ctx, slug, consistency, def, false)
}

// plan is planApp with the job's choice to leave the app's own files folders out (AppSource.SkipFiles).
func (s *Service) plan(ctx context.Context, slug, consistency, def string, skipFiles bool) (appPlan, error) {
	project, dir, cs, err := s.appTarget(ctx, slug)
	if err != nil {
		return appPlan{}, err
	}
	if _, err := s.o.App.FindFirstRecordByData("apps", "slug", slug); err != nil && len(cs) == 0 {
		return appPlan{}, fmt.Errorf("%s: %w", slug, ErrNotFound)
	}
	p := appPlan{Slug: slug, Project: project, Dir: dir}
	labelMode := ""
	for _, c := range cs {
		d, err := s.o.Docker.Inspect(ctx, c.ID)
		if err != nil {
			return appPlan{}, fmt.Errorf("inspect %s: %w", c.Name(), err)
		}
		p.Containers = append(p.Containers, d)
		if c.State == "running" {
			p.Running = true
		}
		if p.ConfigFiles == nil && c.Labels[docker.LabelConfigFiles] != "" {
			p.ConfigFiles = strings.Split(c.Labels[docker.LabelConfigFiles], ",")
		}
		if m := c.Labels[LabelMode]; m != "" {
			labelMode = m
		}
	}
	s.nameImages(ctx, p.Containers)
	p.DBs = detect(p.Containers, func(d docker.ContainerDetails) map[string]string { return d.Config.Labels })

	p.Mode = resolveMode(consistency, labelMode, def, p.DBs)
	if p.Mode == ConsistencyDump && len(p.DBs) == 0 {
		return appPlan{}, fmt.Errorf("%s has no database Yard can dump; choose to stop it briefly or to copy it while it runs", slug)
	}
	// An app that is not running is already consistent on disk, and there is no container to dump from.
	if !p.Running {
		p.Mode = ConsistencyLive
	}

	p.Paths = []string{s.hostPath(dir)}
	dumpDirs := map[string]bool{}
	if p.Mode == ConsistencyDump {
		for _, db := range p.DBs {
			for _, d := range db.DataDirs {
				dumpDirs[db.Container+":"+d] = true
			}
		}
		p.Paths = append(p.Paths, s.stagingDir(slug))
	}
	shared, err := s.sharedFolders(ctx, slug, skipFiles)
	if err != nil {
		return appPlan{}, err
	}
	leaveOut := func(f FolderInfo) {
		if !slices.Contains(p.LeftOut, f.Name) {
			p.LeftOut = append(p.LeftOut, f.Name)
		}
	}
	kept := []string{dir}
	for _, d := range p.Containers {
		name := strings.TrimPrefix(d.Name, "/")
		for _, m := range d.Mounts {
			if (m.Type != "bind" && m.Type != "volume") || skippable(m.Source) {
				continue
			}
			src := path.Clean(m.Source)
			if f, ok := folderCovering(src, shared); ok {
				// A Yard folder the app only uses (Reel's and the media apps' media tree, a Documents folder bound into
				// an app) is backed up as a folder, by the jobs that include it, never as a part of every app that
				// binds it.
				leaveOut(f)
				continue
			}
			if dumpDirs[name+":"+m.Destination] {
				// The dump replaces the live files, also when they sit inside the app directory (Immich keeps its
				// postgres folder there): excluded from the snapshot of that directory.
				p.Excludes = append(p.Excludes, s.hostPath(src))
				continue
			}
			if src == dir || strings.HasPrefix(src, strings.TrimSuffix(dir, "/")+"/") {
				continue // inside the app directory, already included
			}
			hp := s.hostPath(src)
			if dumpDirs[name+":"+m.Destination] {
				p.Excludes = append(p.Excludes, hp)
				continue
			}
			if !slices.Contains(p.Paths, hp) {
				p.Paths = append(p.Paths, hp)
				kept = append(kept, src)
			}
		}
	}
	// A Yard folder inside a path that is kept (an app that binds a whole disk) is left out of it all the same.
	for _, f := range shared {
		for _, k := range kept {
			if fp := path.Clean(f.Path); fp != k && covers(fp, k) {
				p.Excludes = append(p.Excludes, s.hostPath(fp))
				leaveOut(f)
				break
			}
		}
	}
	for _, d := range p.Containers {
		p.Excludes = append(p.Excludes, s.labelExcludes(d)...)
	}
	// A path inside another listed path is covered by it.
	p.Paths = dropNested(p.Paths)
	return p, nil
}

// sharedFolders are the Yard folders that are not slug's own: every folder except the files folders Yard made for the
// app at install (suite placement keeps them at apps/<slug>/<name> on a Files disk). An app's own files folder holds
// files its database points at (Drift's photos), so it stays in the app's backup unless the job says skipFiles;
// restoring the app without it would leave the database pointing at files that are not there.
func (s *Service) sharedFolders(ctx context.Context, slug string, skipFiles bool) ([]FolderInfo, error) {
	if s.o.Folders == nil {
		return nil, nil
	}
	all, err := s.o.Folders.Folders(ctx)
	if err != nil {
		return nil, fmt.Errorf("list folders for %s: %w", slug, err)
	}
	out := make([]FolderInfo, 0, len(all))
	for _, f := range all {
		if f.Path != "" && (skipFiles || !ownFolder(f.Path, slug)) {
			out = append(out, f)
		}
	}
	return out, nil
}

// ownFolder reports whether a folder's host path lies in the app's own place on a disk: …/apps/<slug> or below.
func ownFolder(folder, slug string) bool {
	parts := strings.Split(path.Clean(folder), "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "apps" && parts[i+1] == slug {
			return true
		}
	}
	return false
}

// appFolders sorts the Yard folders an app's containers bind (or that lie inside a bind) into its own files folders
// and the others it uses, the way plan treats them. A container that cannot be read is skipped: this is for display.
func (s *Service) appFolders(ctx context.Context, slug string, folders []FolderInfo) (own, uses []FolderRef) {
	_, _, cs, err := s.appTarget(ctx, slug)
	if err != nil {
		return nil, nil
	}
	var srcs []string
	for _, c := range cs {
		d, err := s.o.Docker.Inspect(ctx, c.ID)
		if err != nil {
			continue
		}
		for _, m := range d.Mounts {
			if (m.Type == "bind" || m.Type == "volume") && !skippable(m.Source) {
				srcs = append(srcs, path.Clean(m.Source))
			}
		}
	}
	for _, f := range folders {
		fp := path.Clean(f.Path)
		bound := false
		for _, src := range srcs {
			bound = bound || covers(src, fp) || covers(fp, src)
		}
		if !bound {
			continue
		}
		ref := FolderRef{Path: fp, Name: f.Name}
		if ownFolder(fp, slug) {
			own = append(own, ref)
		} else {
			uses = append(uses, ref)
		}
	}
	return own, uses
}

// folderCovering finds the folder that src is, or lies inside.
func folderCovering(src string, fs []FolderInfo) (FolderInfo, bool) {
	for _, f := range fs {
		if covers(src, path.Clean(f.Path)) {
			return f, true
		}
	}
	return FolderInfo{}, false
}

// labelExcludes are the host paths a container's `yard.backup.exclude` label leaves out of the snapshot. The label
// lists absolute paths inside the container, separated by commas; each is mapped through the container's own bind and
// volume mounts, so the exclusion still holds after the App data move puts the data on another disk. A path no mount
// covers is not in the snapshot anyway and is ignored.
func (s *Service) labelExcludes(d docker.ContainerDetails) []string {
	var out []string
	for _, raw := range strings.Split(d.Config.Labels[LabelExclude], ",") {
		raw = strings.TrimSpace(raw)
		if !path.IsAbs(raw) || path.Clean(raw) == "/" {
			continue
		}
		inner := path.Clean(raw)
		for _, m := range d.Mounts {
			if (m.Type != "bind" && m.Type != "volume") || skippable(m.Source) {
				continue
			}
			dest := path.Clean(m.Destination)
			if inner == dest || strings.HasPrefix(inner, strings.TrimSuffix(dest, "/")+"/") {
				out = append(out, s.hostPath(path.Join(m.Source, strings.TrimPrefix(inner, dest))))
			}
		}
	}
	return out
}

// resolveMode decides dump, stop or live. An explicit choice for the app wins, then the app's own label, then the job's default.
func resolveMode(choice, label, def string, dbs []DBSpec) string {
	for _, m := range []string{choice, label, def} {
		switch m {
		case ConsistencyDump, ConsistencyStop, ConsistencyLive:
			return m
		}
	}
	// auto: dump what can be dumped, otherwise pause the app for the copy.
	if len(dbs) == 0 {
		return ConsistencyStop
	}
	for _, d := range dbs {
		if d.needsStop() {
			return ConsistencyStop
		}
	}
	return ConsistencyDump
}

// dropNested removes paths that lie inside another path of the list.
func dropNested(paths []string) []string {
	slices.Sort(paths)
	out := paths[:0:0]
	for _, p := range paths {
		if n := len(out); n > 0 && (p == out[n-1] || strings.HasPrefix(p, strings.TrimSuffix(out[n-1], "/")+"/")) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// compose runs `docker compose` for the plan's app through the local runner.
func (s *Service) compose(ctx context.Context, actor string, p appPlan, args ...string) error {
	argv := []string{"compose", "-p", p.Project, "--project-directory", p.Dir}
	for _, f := range compose.Files(p.Dir, p.ConfigFiles) {
		argv = append(argv, "-f", f)
	}
	argv = append(argv, args...)
	if _, err := s.o.Local.Run(ctx, hostexec.Cmd{Name: "docker", Args: argv, Actor: actor}); err != nil {
		return fmt.Errorf("docker compose %s %s: %w", args[0], p.Slug, err)
	}
	return nil
}

// stopFor stops the app's containers and returns the function that starts them again. The caller must call it, even
// when the copy failed; it uses its own context so a cancelled job still restarts the app. A failure to restart is
// returned loudly, because an app left stopped is the worst outcome of a backup.
func (s *Service) stopFor(ctx context.Context, actor string, p appPlan, log func(string, ...any)) (restart func() error, err error) {
	if !p.Running {
		return func() error { return nil }, nil
	}
	log("Stopping %s for the copy.", p.Slug)
	if err := s.compose(ctx, actor, p, "stop"); err != nil {
		// Whatever did stop must come back.
		_ = s.compose(context.WithoutCancel(ctx), actor, p, "start")
		return nil, err
	}
	return func() error {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
		defer cancel()
		log("Starting %s again.", p.Slug)
		var last error
		for i := 0; i < 3; i++ {
			if last = s.compose(sctx, actor, p, "start"); last == nil {
				return nil
			}
			time.Sleep(time.Duration(i+1) * 2 * time.Second)
		}
		return fmt.Errorf("%s could not be started again after the backup: %w", p.Slug, last)
	}, nil
}

// nameImages gives a container that runs from an image ID one of the image's names. After an automatic rollback the
// containers come from yard.rollback.yml, which pins image IDs, and a database found by its image name would otherwise
// not be found: the restore that follows the rollback then skipped the dump and left the rows written after the backup.
func (s *Service) nameImages(ctx context.Context, ds []docker.ContainerDetails) {
	pinned := false
	for _, d := range ds {
		pinned = pinned || strings.HasPrefix(d.Config.Image, "sha256:")
	}
	if !pinned {
		return
	}
	imgs, err := s.o.Docker.Images(ctx)
	if err != nil {
		return
	}
	for i := range ds {
		id := ds[i].Config.Image
		if !strings.HasPrefix(id, "sha256:") {
			continue
		}
		for _, im := range imgs {
			if im.ID == id && len(im.RepoTags) > 0 {
				ds[i].Config.Image = im.RepoTags[0]
				break
			}
		}
	}
}
