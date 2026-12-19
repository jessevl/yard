// @file rsync.go
// @description The argv check for `rsync` and the builders for the three passes a mass move makes: copy, plan (dry run with totals) and verify (dry run that lists what differs).
// Used by: allowlist.go; internal/moves builds every rsync argv with CopyArgs, PlanArgs and VerifyArgs.
//
// Both the copy and the verify pass add `--stats`: its closing "total size is" line is the only proof, in the log, that
// rsync ran to the end and was not killed (a power cut, a stopped unit), which a verify must never mistake for a pass.
//
// Why a strict check. rsync can delete, rewrite over ssh and remove its sources. A move uses none of that, so the
// allowlist accepts only the exact flag sets below, in order, followed by one absolute source and one absolute
// destination under the places Yard keeps data. `--delete` is allowed only into an app's files, where the last pass of
// a move must make the destination match the source. `--remove-source-files`, `--rsh`, `-e` and every other flag are
// refused because they are simply not in a shape.
package hostexec

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

var (
	rsyncBase     = []string{"-aHAX", "--numeric-ids"}
	rsyncCopyTail = []string{"--info=progress2", "--partial", "--no-inc-recursive", "--stats"}
)

// rsyncRoots are the places a move may read from or write to: Yard's data disks under /mnt, disks mounted by the desktop
// style under /media, and folders on the system disk under /srv. Yard's own state under /srv/yard is refused except for apps.
var rsyncRoots = []string{"/mnt/", "/media/", "/srv/"}

// RepairList is the file a repair pass reads its names from: the files a failed check listed, one per line, relative to the source.
func RepairList(id string) string { return MovesDir + "/" + id + "/repair.list" }

// repairFlag is the one --files-from a copy pass may carry.
func repairFlag(id string) string { return "--files-from=" + RepairList(id) }

// RepairArgs is the copy pass that fixes what a failed check listed: it re-reads both sides by content (--checksum) and,
// when files is true, only the files named in the move's repair.list. src and dst are directories as in CopyArgs.
func RepairArgs(id, src, dst string, files bool) []string {
	a := slices.Concat(rsyncBase, []string{"--checksum"})
	if files {
		a = append(a, repairFlag(id))
	}
	a = append(a, rsyncCopyTail...)
	return append(a, slash(src), slash(dst))
}

// CopyArgs is the pass that copies src into dst, with progress on stdout. src and dst are directories: both get a trailing slash,
// so the contents of src land in dst. delete makes dst match src (the last pass of an app's files).
func CopyArgs(src, dst string, delete bool) []string {
	a := slices.Concat(rsyncBase, rsyncCopyTail)
	if delete {
		a = append(a, "--delete")
	}
	return append(a, slash(src), slash(dst))
}

// PlanArgs is the dry run that prints the totals a copy would move.
func PlanArgs(src, dst string) []string {
	return append(slices.Concat(rsyncBase, []string{"--dry-run", "--stats"}), slash(src), slash(dst))
}

// VerifyArgs is the dry run that lists every file that differs between src and dst, one itemized line each: by content when
// checksum is true, by size and time otherwise.
func VerifyArgs(src, dst string, checksum bool) []string {
	a := slices.Clone(rsyncBase)
	if checksum {
		a = append(a, "--checksum")
	}
	a = append(a, "--dry-run", "--itemize-changes", "--stats")
	return append(a, slash(src), slash(dst))
}

func slash(p string) string {
	if strings.HasSuffix(p, "/") {
		return p
	}
	return p + "/"
}

// rsyncMoves allows only the shapes CopyArgs, PlanArgs and VerifyArgs build.
func rsyncMoves(args []string) error { return rsyncMovesFor("", args) }

// rsyncMovesFor is rsyncMoves for a move's unit: id, when set, is the only move whose repair.list a pass may read.
func rsyncMovesFor(id string, args []string) error {
	if len(args) < 3 {
		return errors.New("rsync needs a flag set, a source and a destination")
	}
	src, dst := args[len(args)-2], args[len(args)-1]
	flags := args[:len(args)-2]
	if err := rsyncPath(src); err != nil {
		return fmt.Errorf("source: %w", err)
	}
	if err := rsyncPath(dst); err != nil {
		return fmt.Errorf("destination: %w", err)
	}
	if path.Clean(src) == path.Clean(dst) {
		return errors.New("the source and the destination are the same place")
	}
	if err := repairFlags(id, flags); err != nil {
		return err
	}
	copyFlags := slices.Concat(rsyncBase, rsyncCopyTail)
	switch {
	case slices.Equal(flags, slices.Concat(rsyncBase, []string{"--checksum"}, rsyncCopyTail)):
		return nil
	case len(flags) == len(copyFlags)+2 && flags[2] == "--checksum" && strings.HasPrefix(flags[3], "--files-from="):
		if !slices.Equal(flags[4:], rsyncCopyTail) {
			return errors.New("a repair pass is a copy pass with --checksum and --files-from")
		}
		return nil
	case slices.Equal(flags, copyFlags):
		return nil
	case slices.Equal(flags, append(slices.Clone(copyFlags), "--delete")):
		if !rsyncAppsDest(dst) {
			return errors.New("--delete is allowed only into an app's files (under /mnt/<disk>/apps/ or /srv/yard/apps/)")
		}
		return nil
	case slices.Equal(flags, append(slices.Clone(rsyncBase), "--dry-run", "--stats")):
		return nil
	case slices.Equal(flags, append(slices.Clone(rsyncBase), "--checksum", "--dry-run", "--itemize-changes", "--stats")),
		slices.Equal(flags, append(slices.Clone(rsyncBase), "--dry-run", "--itemize-changes", "--stats")):
		return nil
	}
	return fmt.Errorf("rsync flags %q are not one of the move passes", strings.Join(flags, " "))
}

// repairFlags refuses a --files-from that is not a move's own repair.list (of move id, when one is given).
func repairFlags(id string, flags []string) error {
	for _, f := range flags {
		v, ok := strings.CutPrefix(f, "--files-from=")
		if !ok {
			continue
		}
		rest, ok := strings.CutPrefix(v, MovesDir+"/")
		got, tail, _ := strings.Cut(rest, "/")
		if !ok || !moveID.MatchString(got) || tail != "repair.list" || (id != "" && got != id) {
			return fmt.Errorf("--files-from may name only a move's own %s/<id>/repair.list", MovesDir)
		}
		if !slices.Equal(flags[:3], slices.Concat(rsyncBase, []string{"--checksum"})) {
			return errors.New("--files-from is allowed only on a repair pass (copy with --checksum)")
		}
	}
	return nil
}

// rsyncPath checks one end of a pass: absolute, clean of `..` and control characters, under an allowed root.
func rsyncPath(p string) error {
	if !strings.HasPrefix(p, "/") {
		return fmt.Errorf("%q is not an absolute path", p)
	}
	if slices.Contains(strings.Split(p, "/"), "..") {
		return fmt.Errorf("%q climbs with ..", p)
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("%q has a control character", p)
		}
	}
	if !slices.ContainsFunc(rsyncRoots, func(root string) bool { return strings.HasPrefix(p, root) && len(p) > len(root) }) {
		return fmt.Errorf("%q is not under /mnt, /media or /srv", p)
	}
	// Yard's own state (database, key, logs) is not data to move; only the apps directory under it is.
	if p == "/srv/yard" || (strings.HasPrefix(p, "/srv/yard/") && !strings.HasPrefix(p, "/srv/yard/apps/")) {
		return fmt.Errorf("%q is Yard's own state", p)
	}
	return nil
}

// rsyncAppsDest is true for a destination inside an app's files: /srv/yard/apps/<…> or /mnt/<disk>/apps/<…>.
func rsyncAppsDest(dst string) bool {
	if strings.HasPrefix(dst, "/srv/yard/apps/") && len(dst) > len("/srv/yard/apps/") {
		return true
	}
	rest, ok := strings.CutPrefix(dst, "/mnt/")
	if !ok {
		return false
	}
	_, after, ok := strings.Cut(rest, "/")
	return ok && strings.HasPrefix(after, "apps/") && len(after) > len("apps/")
}

// ValidMovePath reports why p cannot be the source or destination of a move, so callers can say so before any command runs.
func ValidMovePath(p string) error { return rsyncPath(p) }
