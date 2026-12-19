// @file moves.go
// @description Version moves: which newer tag a service is moved to, and how a move is planned and applied to the app's compose file. The `image:` tag is the one line Yard edits; the old file text is kept so a failed update and a rollback put it back.
// Used by: check.go (targets), flow.go (the update and the rollback), schedule.go (the patch policy).
package updates

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"yard/internal/compose"
	"yard/internal/jobs"
)

// majorKey is appended to a service name in the skipped-versions record for its newer major version.
const majorKey = "@major"

// Limit is how far an update may move version tags.
type Limit string

const (
	// LimitUpdate is a normal update: new builds, and moves to the newest patch or minor tag (a suite app takes majors too).
	LimitUpdate Limit = ""
	// LimitPatch is the patch policy: new builds and moves inside the same minor version only.
	LimitPatch Limit = "patch"
	// LimitMajor is the explicit "update to the new major version".
	LimitMajor Limit = "major"
)

// ErrNoMajor: a major update was asked for and no service has a newer major version.
var ErrNoMajor = errors.New("there is no newer major version")

// Move is one service going to a newer version tag.
type Move struct {
	Service string `json:"service"`
	// From is the image reference running now; To is the tag it moves to.
	From string `json:"from"`
	To   string `json:"to"`
}

// updateKey is what a skip remembers: the target version of a move, else the digest of the new build.
func (i ImageStatus) updateKey() string {
	if i.Target != "" {
		return i.Target
	}
	return i.Latest
}

// planVersion fills Target and Major from Newer and marks a move as an update. A newer version supersedes a rebuild of the
// old tag, so a service with both moves to the version (one round for Update all).
func (c *Checker) planVersion(st *ImageStatus, suite bool) {
	n := st.Newer
	if !suite {
		st.Major = n.Major
	}
	if !n.Any() {
		return
	}
	switch {
	case suite && n.Major != "":
		st.Target = n.Major
	case n.Minor != "":
		st.Target = n.Minor
	default:
		st.Target = n.Patch
	}
	st.Available = st.Target != ""
}

// moveTarget is the tag a service moves to under limit, "" for none.
func moveTarget(i ImageStatus, limit Limit) string {
	switch limit {
	case LimitMajor:
		if i.Major != "" {
			return i.Major
		}
	case LimitPatch:
		if i.Available && i.Target != "" {
			return i.Newer.Patch
		}
		return ""
	}
	if i.Available {
		return i.Target
	}
	return ""
}

// planMoves reads the stored check and lists the version moves an update under limit makes.
func (u *Updater) planMoves(slug string, limit Limit) ([]Move, error) {
	if u.o.Checker == nil {
		return nil, nil
	}
	st, err := u.o.Checker.State(slug)
	if err != nil {
		return nil, err
	}
	var out []Move
	major := false
	for _, i := range st.Images {
		if to := moveTarget(i, limit); to != "" {
			out = append(out, Move{Service: i.Service, From: i.Image, To: to})
			major = major || to == i.Major
		}
	}
	if limit == LimitMajor && !major {
		return nil, ErrNoMajor
	}
	return out, nil
}

// composeEdit is a planned change of the compose file: the text before and after.
type composeEdit struct {
	path        string
	before, now string
}

func (e *composeEdit) changed() bool { return e != nil && e.before != e.now }

// planEdit reads the app's compose file and sets the tag of every service in tags (service → tag), refusing when the
// file does not hold that service's image line as the running image says. nil when tags is empty.
func (u *Updater) planEdit(t target, running []ImageRef, tags map[string]string) (*composeEdit, error) {
	if len(tags) == 0 {
		return nil, nil
	}
	path := u.real(u.composeFile(t.dir))
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read the compose file: %w", err)
	}
	e := &composeEdit{path: path, before: string(b), now: string(b)}
	for _, r := range running {
		tag, ok := tags[r.Service]
		if !ok {
			continue
		}
		line, err := compose.ImageOf(e.now, r.Service)
		if err != nil {
			return nil, fmt.Errorf("Yard cannot change the version in compose.yml: %w. Change the tag there yourself", err)
		}
		if !sameRepoRef(line, r.Image) {
			return nil, fmt.Errorf("compose.yml says %s for %s but %s runs; check for updates again", line, r.Service, r.Image)
		}
		if e.now, err = compose.SetImageTag(e.now, r.Service, tag); err != nil {
			return nil, fmt.Errorf("Yard cannot change the version in compose.yml: %w. Change the tag there yourself", err)
		}
	}
	return e, nil
}

// sameRepoRef compares the file's image line with what runs, ignoring the tag (the pin label may carry another spelling).
func sameRepoRef(a, b string) bool {
	ra, err := ParseRef(a)
	rb, err2 := ParseRef(b)
	return err == nil && err2 == nil && ra.SameRepo(rb)
}

// write puts the new text in the file, in place so owner and mode stay.
func (e *composeEdit) write() error { return writeKeep(e.path, e.now) }

// restore puts the old text back.
func (e *composeEdit) restore() error { return writeKeep(e.path, e.before) }

// writeKeep replaces path atomically: the text goes to a temp file in the same directory with the original's mode and
// owner, is synced, then renamed over it. A chown that fails is fine only when the owner is already right.
func writeKeep(path, text string) error {
	fail := func(err error) error { return fmt.Errorf("write the compose file: %w", err) }
	st, err := os.Stat(path)
	if err != nil {
		return fail(err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".yard-compose-*")
	if err != nil {
		return fail(err)
	}
	done := false
	defer func() {
		if !done {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.WriteString(text); err != nil {
		return fail(err)
	}
	if err := tmp.Chmod(st.Mode().Perm()); err != nil {
		return fail(err)
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); ok {
		if err := tmp.Chown(int(sys.Uid), int(sys.Gid)); err != nil {
			ts, serr := tmp.Stat()
			ns, ok := ts.Sys().(*syscall.Stat_t)
			if serr != nil || !ok || ns.Uid != sys.Uid || ns.Gid != sys.Gid {
				return fail(fmt.Errorf("keep the file's owner: %w", err))
			}
		}
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		return fail(err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fail(err)
	}
	done = true
	return nil
}

// tagOf is the tag of an image reference, "" when it has none.
func tagOf(image string) string {
	ref, err := ParseRef(image)
	if err != nil {
		return ""
	}
	return ref.Tag
}

// rollbackTags are the tags the compose file must go back to for a rollback to images: the services whose tag differs
// from the one running now.
func rollbackTags(current, images []ImageRef) map[string]string {
	cur := map[string]string{}
	for _, c := range current {
		cur[c.Service] = tagOf(c.Image)
	}
	out := map[string]string{}
	for _, i := range images {
		if tag := tagOf(i.Image); tag != "" && !strings.EqualFold(tag, cur[i.Service]) {
			out[i.Service] = tag
		}
	}
	return out
}

// editCompose writes a planned edit and audits it (the file is a change like any other update step).
func (u *Updater) editCompose(who Who, slug string, j *jobs.Job, e *composeEdit, moves []Move, rollback bool) error {
	if !e.changed() {
		return nil
	}
	if err := e.write(); err != nil {
		return err
	}
	detail := map[string]any{"file": filepath.Base(e.path), "rollback": rollback}
	if len(moves) > 0 {
		detail["moves"] = moves
	}
	u.audit(who, "app.image_tag", slug, detail)
	j.Logf("Changed the image tag in %s", filepath.Base(e.path))
	return nil
}

// undoCompose puts the file back as it was before editCompose; a failure is logged and audited, never hides the cause.
func (u *Updater) undoCompose(who Who, slug string, j *jobs.Job, e *composeEdit) {
	if !e.changed() {
		return
	}
	if err := e.restore(); err != nil {
		j.Logf("Putting compose.yml back failed: %v", err)
		return
	}
	u.audit(who, "app.image_tag", slug, map[string]any{"file": filepath.Base(e.path), "restored": true})
	j.Logf("Put the image tag in %s back", filepath.Base(e.path))
}
