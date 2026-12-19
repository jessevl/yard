// @file plan.go
// @description Planning a move: checking the request against the disks, folders and apps, running rsync's dry run for the totals, the space check, the time estimate and the plan's 30-minute life.
// Used by: api.go (POST /api/yard/moves/plan) and Start.
//
// Nothing is written to the box here except the plan record. The dry run runs directly through hostexec, not in a unit:
// it is short and changes nothing.
package moves

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"yard/internal/disks"
	"yard/internal/folders"
	"yard/internal/hostexec"
)

// Rates for the estimate, bytes per second by the kind of disk. "About": real speed depends on the files, the cable and the other work on the box.
var diskRates = map[string]int64{"HDD": 150e6, "SSD": 400e6, "NVMe": 400e6, "USB": 100e6}

const defaultRate = 150e6

// target is what a request resolves to before the dry runs.
type target struct {
	kind        string
	sources     []string
	destination string
	src, dst    disks.View
	app, folder string
	appStops    []string
	repoints    []Repoint
	useFolder   *UseFolder
	problems    []string
	reuses      []Reuse
	// pairs, when set, say where each source lands instead of the default destination/<name> (unsplit.go).
	pairs []Pair
	// missing names the sources that do not exist yet (missing.go); appName is the app they belong to.
	missing map[string]bool
	appName string
}

// Plan checks a request, runs the dry run and records a plan the person can start within PlanTTL.
func (s *Service) Plan(ctx context.Context, actor, ip string, req Request) (Move, error) {
	opts := Choices{VerifyChecksum: true, LowPriority: true}
	if req.Options != nil {
		opts = *req.Options
	}
	var t target
	var err error
	switch req.Kind {
	case KindCopyIn:
		t, err = s.resolveCopyIn(ctx, req, opts)
	case KindFolder:
		t, err = s.resolveFolder(ctx, req)
	case KindAppFiles:
		t, err = s.resolveAppFiles(ctx, req)
	case KindAppState:
		t, err = s.resolveAppState(ctx, req)
	default:
		return Move{}, invalid("The kind of move must be copy-in, folder, app-files or app-state.")
	}
	if err != nil {
		return Move{}, err
	}
	if opts.NewFolder != "" {
		if req.Kind != KindCopyIn || req.DestFolder != "" {
			return Move{}, invalid("A new folder can be made only for a copy to a place on a disk.")
		}
		if n := strings.TrimSpace(opts.NewFolder); n == "" || len(n) > 80 || strings.ContainsAny(n, "\x00\r\n/\\") {
			return Move{}, invalid("Give the new folder a name of up to 80 characters, without slashes.")
		}
		opts.NewFolder = strings.TrimSpace(opts.NewFolder)
	}

	m := Move{Kind: t.kind, Sources: t.sources, Destination: t.destination}
	plan := Plan{Items: []Item{}, Disks: []DiskSpace{}, AppStops: t.appStops, Problems: t.problems, Reuses: t.reuses, ConfirmName: confirmName(t.sources), Repoints: t.repoints, UseFolder: t.useFolder}
	if plan.Repoints == nil {
		plan.Repoints = []Repoint{}
	}
	if plan.AppStops == nil {
		plan.AppStops = []string{}
	}
	if plan.Notes == nil {
		plan.Notes = []string{}
	}
	if plan.Reuses == nil {
		plan.Reuses = []Reuse{}
	}
	if plan.Problems == nil {
		plan.Problems = []string{}
	}
	pairs := (Move{Kind: t.kind, Sources: t.sources, Destination: t.destination}).pairs()
	if t.pairs != nil {
		pairs = t.pairs
	}
	for _, p := range pairs {
		if plan.RsyncMissing {
			break // one plain problem is enough; every other dry run would say the same
		}
		if s.sourceMissing(p.Src) && t.missing[p.Src] {
			plan.Items = append(plan.Items, Item{Source: p.Src, Dest: p.Dst, Missing: true})
			plan.Notes = append(plan.Notes, fmt.Sprintf("%s has no %s yet. Yard makes the folder on %s and points %s at it; nothing is copied.", t.appName, path.Base(p.Src), t.dst.Name, t.appName))
			continue
		}
		it, problem := s.dryRun(ctx, actor, p)
		if problem == problemRsyncMissing {
			plan.RsyncMissing = true
			plan.Problems = append(plan.Problems, RsyncMissingMessage)
			plan.Items = append(plan.Items, Item{Source: p.Src, Dest: p.Dst})
			continue
		}
		if problem != "" {
			plan.Problems = append(plan.Problems, problem)
		}
		plan.Items = append(plan.Items, it)
		plan.Files += it.Files
		plan.Bytes += it.Bytes
		plan.Conflicts += it.Conflicts
		plan.TotalBytes += it.TotalBytes
	}
	s.space(&plan, t)
	plan.OK = len(plan.Problems) == 0
	plan.Expires = s.opts.Now().Add(PlanTTL)
	m.Plan = &plan

	col, err := s.app.FindCachedCollectionByNameOrId(Collection)
	if err != nil {
		return Move{}, err
	}
	rec := newRecord(col)
	rec.Set("kind", t.kind)
	rec.Set("sources", t.sources)
	rec.Set("destination", t.destination)
	rec.Set("sourceDisk", t.src.Serial)
	rec.Set("destDisk", t.dst.Serial)
	rec.Set("app", t.app)
	rec.Set("folder", t.folder)
	rec.Set("options", opts)
	rec.Set("plan", plan)
	rec.Set("state", StatePlanned)
	rec.Set("actor", actor)
	if err := s.save(rec); err != nil {
		return Move{}, err
	}
	s.auditMove(actor, ip, "move.plan", rec.Id, map[string]any{"kind": t.kind, "files": plan.Files, "bytes": plan.Bytes, "ok": plan.OK, "problems": len(plan.Problems)})
	return moveOf(rec), nil
}

// sourcesOnOneDisk checks each source is an existing directory on a recorded, mounted disk and that they share one disk.
//
// missingOK, when set, says a source that does not exist yet is fine (an app's known files folder that the app has not made: see
// missing.go); the folder is then not stat'ed beyond its parent's disk.
func (s *Service) sourcesOnOneDisk(paths []string, missingOK func(string) bool) ([]string, disks.View, error) {
	var out []string
	var disk disks.View
	seen := map[string]bool{}
	for i, raw := range paths {
		p := path.Clean(strings.TrimSpace(raw))
		if err := hostexec.ValidMovePath(p); err != nil {
			return nil, disk, invalid("%s cannot be moved: %v.", raw, err)
		}
		fi, err := s.opts.FS.Stat(p)
		if err != nil && errors.Is(err, fs.ErrNotExist) && missingOK != nil && missingOK(p) {
			fi, err = nil, nil
		} else if err != nil || !fi.IsDir() {
			return nil, disk, invalid("%s is not a folder on this server.", p)
		}
		d, ok := s.diskOfPath(p)
		if !ok {
			return nil, disk, invalid("%s is not on a disk Yard knows and can use.", p)
		}
		if i > 0 && d.Serial != disk.Serial {
			return nil, disk, invalid("Choose folders from one disk at a time.")
		}
		if seen[path.Base(p)] {
			return nil, disk, invalid("Two of the folders are called %s. Move them one at a time.", path.Base(p))
		}
		seen[path.Base(p)] = true
		disk = d
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, disk, invalid("Choose at least one folder.")
	}
	return out, disk, nil
}

// destRoot resolves where copy-in puts things: a folder (and a subfolder), or a place on a disk.
func (s *Service) destRoot(req Request) (root string, disk disks.View, folderID string, err error) {
	switch {
	case req.DestFolder != "":
		if s.opts.Folders == nil {
			return "", disk, "", invalid("Folders are not available.")
		}
		v, ferr := s.opts.Folders.Get(req.DestFolder)
		if ferr != nil {
			return "", disk, "", invalid("That folder is not known to Yard.")
		}
		if !v.Available {
			return "", disk, "", conflict("The disk of the folder %q is not ready.", v.Name)
		}
		root = v.Abs
		if req.Subpath != "" {
			rel, cerr := folders.CleanPath(req.Subpath)
			if cerr != nil {
				return "", disk, "", invalid("The subfolder cannot leave the folder.")
			}
			root = path.Join(root, rel)
		}
		for _, d := range s.opts.Disks.Views() {
			if d.ID == v.DiskID {
				disk = d
			}
		}
		if disk.ID == "" {
			return "", disk, "", invalid("The folder's disk is not known to Yard.")
		}
		return root, disk, v.ID, nil
	case req.DestDisk != "":
		return s.placeOnDisk(req.DestDisk, req.DestPath)
	}
	return "", disk, "", invalid("Choose where the files go: a folder, or a place on a disk.")
}

// placeOnDisk resolves a path relative to a disk, with the rules folders have: a data or backup disk anywhere, the system disk under srv/.
func (s *Service) placeOnDisk(serial, rel string) (root string, disk disks.View, folderID string, err error) {
	d, ok := s.diskBySerial(serial)
	if !ok {
		return "", disk, "", invalid("That disk is not known to Yard.")
	}
	if !d.Mounted || d.Mount == "" || d.Ejected {
		return "", d, "", conflict("The disk %s is not ready.", d.Name)
	}
	clean, cerr := folders.CleanPath(rel)
	if cerr != nil {
		return "", d, "", invalid("Choose a path on the disk such as Media or photos/2024; it cannot start with a slash or leave the disk.")
	}
	switch d.Role {
	case disks.RoleData, disks.RoleBackup:
	case disks.RoleSystem:
		if clean != "srv" && !strings.HasPrefix(clean, "srv/") {
			return "", d, "", invalid("On the system disk, folders live under srv/ (for example srv/data).")
		}
	default:
		return "", d, "", invalid("Files can go to a data, backup or system disk.")
	}
	return folders.HostPath(d.Mount, clean), d, "", nil
}

func (s *Service) resolveCopyIn(_ context.Context, req Request, opts Choices) (target, error) {
	srcs, srcDisk, err := s.sourcesOnOneDisk(req.Sources, nil)
	if err != nil {
		return target{}, err
	}
	root, dstDisk, folderID, err := s.destRoot(req)
	if err != nil {
		return target{}, err
	}
	if err := hostexec.ValidMovePath(root); err != nil {
		return target{}, invalid("The destination %s is not somewhere a move may write: %v.", root, err)
	}
	for _, src := range srcs {
		if within(root, src) || within(src, root) {
			return target{}, invalid("%s and the destination %s hold each other. Choose a destination beside it, not inside it.", src, root)
		}
	}
	return target{kind: KindCopyIn, sources: srcs, destination: root, src: srcDisk, dst: dstDisk, folder: folderID}, nil
}

func (s *Service) resolveFolder(ctx context.Context, req Request) (target, error) {
	if s.opts.Folders == nil {
		return target{}, invalid("Folders are not available.")
	}
	v, err := s.opts.Folders.Get(req.Folder)
	if err != nil {
		return target{}, invalid("That folder is not known to Yard.")
	}
	if !v.Available {
		return target{}, conflict("The disk of the folder %q is not ready.", v.Name)
	}
	srcs, srcDisk, err := s.sourcesOnOneDisk([]string{v.Abs}, nil)
	if err != nil {
		return target{}, err
	}
	rel := req.DestPath
	if rel == "" {
		rel = v.Path
	}
	root, dstDisk, _, err := s.placeOnDisk(req.DestDisk, rel)
	if err != nil {
		return target{}, err
	}
	if err := hostexec.ValidMovePath(root); err != nil {
		return target{}, invalid("The destination %s is not somewhere a move may write: %v.", root, err)
	}
	t := target{kind: KindFolder, sources: srcs, destination: root, src: srcDisk, dst: dstDisk, folder: v.ID}
	if root == srcs[0] {
		return target{}, invalid("The folder is already there.")
	}
	if within(root, srcs[0]) || within(srcs[0], root) {
		return target{}, invalid("The new place holds the old one or sits inside it. Choose a place beside it.")
	}
	// The apps that mount the folder (or something in it) are pointed at the new place at the switch (shared.go); one Yard cannot
	// point, or that mounts a folder around this one, makes the plan refuse.
	reps, probs, aerr := s.folderUsers(ctx, srcs[0], root)
	if aerr != nil {
		return target{}, conflict("Yard could not ask Docker which apps use this folder, so it cannot plan the move.")
	}
	t.problems = append(t.problems, probs...)
	t.repoints = reps
	for _, rp := range reps {
		t.appStops = append(t.appStops, rp.Name)
	}
	t.problems = append(t.problems, s.notEmpty(KindFolder, root)...)
	return t, nil
}

func (s *Service) resolveAppFiles(ctx context.Context, req Request) (target, error) {
	if s.opts.Apps == nil {
		return target{}, invalid("Apps are not available.")
	}
	name, err := s.opts.Apps.Name(ctx, req.App)
	if err != nil {
		return target{}, invalid("That app is not managed by Yard.")
	}
	binds, err := s.opts.Apps.Binds(ctx, req.App)
	if err != nil {
		return target{}, conflict("Yard could not read the folders of %s: %v", name, err)
	}
	// An app-files move carries the files binds (the yard.files label), never state: ./data stays where it is, and a state
	// folder named in sources is refused. With no sources it takes every files bind that is not on the destination already.
	labelled := false
	for _, b := range binds {
		labelled = labelled || b.Files
	}
	// An app can keep its files inside ./data. They have no bind of their own to move: the move
	// copies the folder they are in and, at the switch, gives them one (see switchApp).
	splitSrc := map[string]bool{}
	var splitList []string
	if !labelled {
		if text, cerr := s.opts.Apps.Compose(req.App); cerr == nil {
			for _, sp := range s.opts.Apps.Splits(req.App, text) {
				splitSrc[path.Clean(sp.Source)] = true
				splitList = append(splitList, path.Clean(sp.Source))
			}
		}
	}
	sources := req.Sources
	if len(sources) == 0 {
		sources = splitList
	}
	if len(sources) == 0 {
		for _, b := range binds {
			src := path.Clean(b.Source)
			if !b.Files || slices.Contains(sources, src) {
				continue
			}
			if d, ok := s.diskOfPath(src); ok && d.Serial == req.DestDisk {
				continue
			}
			sources = append(sources, src)
		}
		if len(sources) == 0 {
			return target{}, invalid("%s keeps no separate files folder to move. Its app data moves with Move app data.", name)
		}
	}
	for _, p := range sources {
		ok, files := splitSrc[path.Clean(p)], false
		for _, b := range binds {
			if path.Clean(b.Source) == path.Clean(p) {
				ok = true
				files = files || b.Files
			}
		}
		if !ok {
			return target{}, invalid("%s is not one of %s's folders.", p, name)
		}
		// Only an app that labels its files can tell state from files; without the label a bind the person picks moves as asked.
		// A suite app's whole ./data holds its database, so it is state even before the app has a yard.files label.
		if !files && !splitSrc[path.Clean(p)] && len(splitList) > 0 {
			return target{}, invalid("%s's data folder holds its database. Move only its files with Move files.", name)
		}
		if !files && labelled {
			return target{}, invalid("%s is part of the app data of %s, not its files. Move app data moves it.", p, name)
		}
	}
	srcs, srcDisk, err := s.sourcesOnOneDisk(sources, s.knownMissing(binds, splitSrc))
	if err != nil {
		return target{}, err
	}
	dstDisk, ok := s.diskBySerial(req.DestDisk)
	if !ok {
		return target{}, invalid("That disk is not known to Yard.")
	}
	if dstDisk.Serial == srcDisk.Serial {
		return target{}, invalid("These files are already on %s.", dstDisk.Name)
	}
	if !dstDisk.Mounted || dstDisk.Mount == "" || dstDisk.Ejected {
		return target{}, conflict("The disk %s is not ready.", dstDisk.Name)
	}
	if err := s.noSystemWhileBound(dstDisk); err != nil {
		return target{}, err
	}
	var root string
	switch dstDisk.Role {
	case disks.RoleData:
		root = folders.HostPath(dstDisk.Mount, "apps/"+req.App)
	case disks.RoleSystem:
		root = "/srv/yard/apps/" + req.App
	default:
		return target{}, invalid("App files can go to a data disk or the system disk.")
	}
	t := target{kind: KindAppFiles, sources: srcs, destination: root, src: srcDisk, dst: dstDisk, app: req.App, appStops: []string{name}}
	probs, use, serr := s.sharedFilesProblems(ctx, req.App, name, srcs)
	if serr != nil {
		return target{}, serr
	}
	t.problems, t.useFolder = append(t.problems, probs...), use
	pairs := (Move{Kind: KindAppFiles, Sources: srcs, Destination: root}).pairs()
	if labelled {
		// The disk that holds the app's state takes its files back into that folder: one ./data, no second mount.
		for i, p := range pairs {
			if dst, ok := s.unsplitDest(binds, p.Src, dstDisk); ok {
				pairs[i].Dst = dst
			}
		}
	}
	t.pairs = pairs
	t.appName = name
	for _, src := range srcs {
		if s.sourceMissing(src) {
			if t.missing == nil {
				t.missing = map[string]bool{}
			}
			t.missing[src] = true
		}
	}
	for _, p := range pairs {
		probs, r := s.destProblems(t.kind, t.app, p.Dst)
		t.problems = append(t.problems, probs...)
		if r != nil {
			t.reuses = append(t.reuses, *r)
		}
	}
	return t, nil
}

// appRoot is where an app's folders go on a disk: apps/<slug> on a data disk, /srv/yard/apps/<slug> on the system disk.
func appRoot(d disks.View, slug string) (string, bool) {
	switch d.Role {
	case disks.RoleData:
		if d.Mount == "" {
			return "", false
		}
		return folders.HostPath(d.Mount, "apps/"+slug), true
	case disks.RoleSystem:
		return "/srv/yard/apps/" + slug, true
	}
	return "", false
}

// resolveAppState is an app's state moving to an Apps disk: the app's own folders that the yard.files label does not name and that
// sit in an app folder of a disk (apps/<slug>), never the app's folder itself (the compose file lives there) and never a folder
// the person shares with other things. With no sources named it takes all of them that are not on the destination already.
func (s *Service) resolveAppState(ctx context.Context, req Request) (target, error) {
	if s.opts.Apps == nil {
		return target{}, invalid("Apps are not available.")
	}
	name, err := s.opts.Apps.Name(ctx, req.App)
	if err != nil {
		return target{}, invalid("That app is not managed by Yard.")
	}
	binds, err := s.opts.Apps.Binds(ctx, req.App)
	if err != nil {
		return target{}, conflict("Yard could not read the folders of %s: %v", name, err)
	}
	dstDisk, ok := s.diskBySerial(req.DestDisk)
	if !ok {
		return target{}, invalid("That disk is not known to Yard.")
	}
	if !dstDisk.Mounted || dstDisk.Mount == "" || dstDisk.Ejected {
		return target{}, conflict("The disk %s is not ready.", dstDisk.Name)
	}
	if err := s.noSystemWhileBound(dstDisk); err != nil {
		return target{}, err
	}
	root, ok := appRoot(dstDisk, req.App)
	if !ok || !slices.Contains(dstDisk.Use, disks.UseApps) {
		return target{}, invalid("%s is not set up for app data. App data can go to a disk that is used for app data.", dstDisk.Name)
	}
	var state []string
	for _, b := range binds {
		src := path.Clean(b.Source)
		if b.Files || !s.inAppFolder(src, req.App) {
			continue
		}
		if d, ok := s.diskOfPath(src); ok && d.Serial == dstDisk.Serial {
			continue // already there
		}
		if !slices.Contains(state, src) {
			state = append(state, src)
		}
	}
	srcs := state
	if len(req.Sources) > 0 {
		srcs = nil
		for _, p := range req.Sources {
			if !slices.Contains(state, path.Clean(p)) {
				return target{}, invalid("%s is not part of the app data of %s.", p, name)
			}
			srcs = append(srcs, path.Clean(p))
		}
	}
	if len(srcs) == 0 {
		return target{}, invalid("The app data of %s is already on %s, or it keeps none in a folder Yard can move.", name, dstDisk.Name)
	}
	srcs, srcDisk, err := s.sourcesOnOneDisk(srcs, nil)
	if err != nil {
		return target{}, err
	}
	t := target{kind: KindAppState, sources: srcs, destination: root, src: srcDisk, dst: dstDisk, app: req.App, appStops: []string{name}}
	probs, use, serr := s.sharedFilesProblems(ctx, req.App, name, srcs)
	if serr != nil {
		return target{}, serr
	}
	t.problems, t.useFolder = append(t.problems, probs...), use
	for _, p := range (Move{Kind: KindAppState, Sources: srcs, Destination: root}).pairs() {
		probs, r := s.destProblems(t.kind, t.app, p.Dst)
		t.problems = append(t.problems, probs...)
		if r != nil {
			t.reuses = append(t.reuses, *r)
		}
	}
	return t, nil
}

// inAppFolder says p is inside the folder Yard keeps for the app on some disk, below it.
func (s *Service) inAppFolder(p, slug string) bool {
	for _, d := range s.opts.Disks.Views() {
		if root, ok := appRoot(d, slug); ok && p != root && strings.HasPrefix(p, root+"/") {
			return true
		}
	}
	return false
}

// notEmpty returns a problem when dir exists and holds something: a move that deletes at the destination, or becomes a folder there, must start from nothing.
func (s *Service) notEmpty(kind, dir string) []string {
	p, err := s.opts.FS.Resolve(dir)
	if err != nil {
		return []string{fmt.Sprintf("Yard cannot look at %s: %v", dir, err)}
	}
	entries, err := os.ReadDir(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return []string{fmt.Sprintf("%s exists but is not a folder Yard can read.", dir)}
	case len(entries) > 0:
		return []string{notEmptyMessage(kind, dir)}
	}
	return nil
}

// dryRun asks rsync what a pass would do. A failure becomes a problem on the plan, not an error: the person sees why.
func (s *Service) dryRun(ctx context.Context, actor string, p Pair) (Item, string) {
	it := Item{Source: p.Src, Dest: p.Dst}
	res, err := s.opts.Exec.Run(ctx, hostexec.Cmd{Name: "rsync", Args: hostexec.PlanArgs(p.Src, p.Dst), Actor: actor})
	var ee *hostexec.ExitError
	if err != nil && !(errors.As(err, &ee) && ee.Code == 24) {
		if RsyncMissing(err, res) {
			return it, problemRsyncMissing
		}
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = err.Error()
		}
		return it, fmt.Sprintf("rsync could not read %s: %s", p.Src, firstLines(msg, 3))
	}
	st, ok := ParseStats(string(res.Stdout))
	if !ok {
		return it, fmt.Sprintf("rsync gave no totals for %s.", p.Src)
	}
	it.Files, it.Bytes, it.Conflicts, it.TotalBytes = st.Transferred, st.TransferBytes, st.Conflicts, st.TotalBytes
	return it, ""
}

func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, " ")
}

// space fills the plan's disks, the estimate and, when the copy does not fit, a problem.
func (s *Service) space(plan *Plan, t target) {
	free := func(d disks.View) (uint64, bool) {
		if d.Usage == nil || d.Usage.Size < d.Usage.Used {
			return 0, false
		}
		return d.Usage.Size - d.Usage.Used, true
	}
	need := uint64(max(plan.Bytes, 0))
	total := uint64(max(plan.TotalBytes, 0))
	add := func(d disks.View, role string) {
		f, known := free(d)
		sp := DiskSpace{Serial: d.Serial, Name: d.Name, Kind: d.Kind, Size: d.Size, FreeBefore: f, Role: role, Fits: true}
		if d.Usage != nil {
			sp.Size = d.Usage.Size
		}
		margin := min(sp.Size/100, 1<<30)
		switch role {
		case "destination":
			if !known {
				sp.Fits = false
				plan.Problems = append(plan.Problems, fmt.Sprintf("Yard cannot read how much room %s has.", d.Name))
			} else if f < need+margin {
				sp.Fits = false
				plan.Problems = append(plan.Problems, fmt.Sprintf("%s does not have the room: it has %s free and the files need %s.", d.Name, human(f), human(need)))
			}
			sp.FreeAfter = f - min(f, need)
			sp.FreeAfterRemoval = sp.FreeAfter
		default:
			sp.FreeAfter = f
			sp.FreeAfterRemoval = f + total
		}
		plan.Disks = append(plan.Disks, sp)
	}
	add(t.dst, "destination")
	if t.src.Serial != t.dst.Serial {
		add(t.src, "source")
	}
	rate := min(rateOf(t.src.Kind), rateOf(t.dst.Kind))
	plan.EstimateSeconds = max(plan.Bytes/rate, 1)
	if plan.Bytes == 0 {
		plan.EstimateSeconds = 0
	}
}

func rateOf(kind string) int64 {
	if r, ok := diskRates[kind]; ok {
		return r
	}
	return int64(defaultRate)
}

// human writes bytes as "3.2 TB" for a sentence.
func human(b uint64) string {
	units := []string{"B", "kB", "MB", "GB", "TB", "PB"}
	f := float64(b)
	i := 0
	for f >= 1000 && i < len(units)-1 {
		f /= 1000
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", b)
	}
	return fmt.Sprintf("%.1f %s", f, units[i])
}
