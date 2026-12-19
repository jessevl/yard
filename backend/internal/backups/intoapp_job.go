// @file intoapp_job.go
// @description The job behind "Back into <app>": the chosen files and folders are expanded to their file rows from the cached index, then in batches of at most 1000 rows the app is asked what it would do (plan), each file it does not hold yet is streamed to it straight out of the restore point (`restic dump` into the request body through a pipe, never a copy in memory or on disk), and the app is told to apply. The app puts a file in its original folder, never replaces anything and gives a taken name " (2)". Pages, task lists and whiteboards (rows of kind native) are not sent: they come back with a restore of the whole app.
// Used by: api_names.go.
//
// Everything the app answers is untrusted text: names and reasons are cleaned and cut before they reach the log, and the
// number of answers must match the number of rows. Bytes sent are applied at once, because the app collects what was
// not applied within 24 hours.
package backups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"yard/internal/audit"
	"yard/internal/jobs"
)

// IntoAppRequest says which files and folders (paths inside one workspace) to put back into the app they came from.
type IntoAppRequest struct {
	Destination string   `json:"destination"`
	Snapshot    string   `json:"snapshot"`
	Workspace   string   `json:"workspace"`
	Paths       []string `json:"paths"`
	// Trash reads the paths from the trash instead of the live files.
	Trash bool `json:"trash,omitempty"`
}

const (
	// intoBatch is the most rows one plan or apply call carries (the contract's limit).
	intoBatch = 1000
	// intoListMax is how many names a log line list shows before "and N more".
	intoListMax = 20
	// intoStreamMin is the size from which a file is streamed out of `restic dump` instead of being read back into the scratch folder.
	intoStreamMin = 64 << 20
	// intoGroupFiles and intoGroupBytes bound what one `restic restore --include-file` call reads back for a group of small files.
	intoGroupFiles = 500
	intoGroupBytes = 256 << 20
	// intoBodyMax keeps one plan or apply request under the app's 1 MB body limit (the contract's), with room for the envelope:
	// a thousand rows with long names would not fit otherwise, and the app would refuse the whole call.
	intoBodyMax = 900 << 10
	// intoAnswerMax bounds what is read of a plan or apply answer.
	intoAnswerMax = 16 << 20
)

// appRow is one index row as the app's restore routes take it.
type appRow struct {
	State    string `json:"state"`
	Kind     string `json:"kind"`
	Path     string `json:"path"`
	Blob     string `json:"blob"`
	Size     int64  `json:"size"`
	Modified string `json:"modified,omitempty"`
}

func toAppRow(r IndexRow) appRow {
	row := appRow{State: r.State, Kind: r.Kind, Path: r.Path, Blob: r.Blob, Size: r.Size}
	if !r.Modified.IsZero() {
		row.Modified = r.Modified.UTC().Format(time.RFC3339)
	}
	return row
}

type planAnswer struct {
	Rows []struct {
		Fate   string `json:"fate"`
		As     string `json:"as"`
		Need   bool   `json:"need"`
		Reason string `json:"reason"`
	} `json:"rows"`
}

type applyAnswer struct {
	Rows []struct {
		Result string `json:"result"`
		As     string `json:"as"`
		Reason string `json:"reason"`
	} `json:"rows"`
}

// StartRestoreIntoApp queues the restore into the app.
func (s *Service) StartRestoreIntoApp(actor string, req IntoAppRequest) (*jobs.Job, error) {
	if s.o.Suite == nil {
		return nil, invalid("Putting files back into the app is not available on this box.")
	}
	if _, err := s.o.App.FindRecordById(ColDestinations, req.Destination); err != nil {
		return nil, ErrNotFound
	}
	if !wsIDRe.MatchString(req.Workspace) {
		return nil, invalid("Choose a workspace.")
	}
	if len(req.Paths) == 0 || len(req.Paths) > 1000 {
		return nil, invalid("Choose between 1 and 1000 files or folders.")
	}
	for _, p := range req.Paths {
		if _, ok := SafeRel(p); !ok {
			return nil, invalid("%q is not a file or folder in this backup.", p)
		}
	}
	return s.o.Jobs.Start(s.actorFor(actor), KindRestore, "backup-restore:"+req.Destination, func(ctx context.Context, j *jobs.Job) error {
		return s.restoreIntoApp(ctx, j, actor, req)
	})
}

// intoTally is what a run did, for the log and the audit record.
type intoTally struct {
	restored, same, natives, unsafe, notFound int
	renamed                                   []string
	left                                      []string // refused by the app, with its reason
	failed                                    []string // could not be read or sent, with why
}

func (s *Service) restoreIntoApp(ctx context.Context, j *jobs.Job, user string, req IntoAppRequest) (runErr error) {
	actor := "job:" + j.ID
	var t intoTally
	app, slug := "the app", ""
	defer func() {
		detail := map[string]any{"destination": req.Destination, "snapshot": req.Snapshot, "workspace": req.Workspace, "trash": req.Trash, "chosen": len(req.Paths),
			"restored": t.restored, "alreadyThere": t.same, "renamed": len(t.renamed), "notPutBack": len(t.left), "failed": len(t.failed), "leftOut": t.natives}
		if runErr != nil {
			detail["error"] = logText(runErr.Error(), 200)
		}
		_ = audit.Log(s.o.App, audit.Entry{Actor: s.actorFor(user), Action: "backups.restore.into-app", Target: slug, Detail: detail})
	}()
	ns, _, err := s.nameSet(ctx, actor, req.Destination, req.Snapshot)
	if err != nil {
		return err
	}
	if ns == nil {
		return invalid("This restore point has no list of file names.")
	}
	if slug, err = s.nameApp(ctx, actor, ns); err != nil {
		return err
	}
	if name, ok := s.o.Suite.Managed(slug); ok {
		app = name
	}
	base, can := s.intoApp(ctx, slug)
	if can == nil || !can.Available {
		reason := "Putting files back into " + app + " is not available."
		if can != nil && can.Reason != "" {
			reason = can.Reason
		}
		return invalid("%s", reason)
	}
	f, _, err := ns.open(s, req.Workspace)
	if err != nil {
		return err
	}
	rows, err := SelectRows(f, stateOf(req.Trash), req.Paths)
	f.Close()
	if err != nil {
		return err
	}
	files := s.intoFiles(j, req.Paths, rows, &t)
	if len(files) == 0 {
		if t.natives > 0 {
			logNatives(j, t.natives, app)
		}
		return invalid("There is nothing in what you chose that can be put back as files. Pages and task lists come back when you restore all of %s.", app)
	}
	_, r, err := s.destRepo(ctx, req.Destination)
	if err != nil {
		return err
	}
	defer r.Close()

	j.Logf("Putting back %s into %s.", plural(len(files), "file", "files"), app)
	e := &intoRun{s: s, j: j, ctx: ctx, actor: actor, slug: slug, base: base, app: app, ws: req.Workspace, ns: ns, r: r, t: &t, total: len(files)}
	for _, b := range splitBatches(files) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if runErr = e.batch(b); runErr != nil {
			return runErr
		}
	}
	e.report()
	if len(t.failed) > 0 {
		return fmt.Errorf("%s could not be put back", plural(len(t.failed), "file", "files"))
	}
	return nil
}

// splitBatches cuts the files into calls of at most intoBatch rows whose JSON stays under intoBodyMax bytes.
func splitBatches(files []IndexRow) [][]IndexRow {
	var out [][]IndexRow
	from, size := 0, 0
	for i, f := range files {
		raw, _ := json.Marshal(toAppRow(f))
		n := len(raw) + 1
		if i > from && (i-from >= intoBatch || size+n > intoBodyMax) {
			out = append(out, files[from:i])
			from, size = i, 0
		}
		size += n
	}
	if from < len(files) {
		out = append(out, files[from:])
	}
	return out
}

// intoFiles expands the chosen paths to the file rows below them (each file once), counting what is left out.
func (s *Service) intoFiles(j *jobs.Job, paths []string, rows []SelectedRow, t *intoTally) []IndexRow {
	var out []IndexRow
	seen := map[string]bool{}
	for i, sel := range paths {
		if !hasSel(rows, i) {
			t.notFound++
			j.Logf("%s is not in this restore point; skipped.", logText(sel, 200))
			continue
		}
		pd := below(rows, i, sel)
		t.unsafe += pd.Unsafe
		for _, w := range pd.Files {
			if !seen[w.Row.Path] {
				seen[w.Row.Path] = true
				out = append(out, w.Row)
			}
		}
		for _, r := range rows {
			if r.Sel == i && r.Kind == IdxNative && !seen["native:"+r.Path] {
				seen["native:"+r.Path] = true
				t.natives++
			}
		}
	}
	return out
}

func hasSel(rows []SelectedRow, i int) bool {
	for _, r := range rows {
		if r.Sel == i {
			return true
		}
	}
	return false
}

// intoRun is one run's working state.
type intoRun struct {
	s            *Service
	j            *jobs.Job
	ctx          context.Context
	actor        string
	slug, base   string
	app, ws      string
	ns           *nameSet
	r            resolved
	t            *intoTally
	total, doneN int
}

// errGone is the app saying the workspace is not there any more.
var errGone = errors.New("workspace gone")

// call makes one JSON call to the app's route and decodes the answer into out.
func (e *intoRun) call(step string, body, out any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	status, ans, err := e.s.o.Suite.Do(e.ctx, e.slug, http.MethodPost, e.base+"/"+step, strings.NewReader(string(raw)), int64(len(raw)), intoAnswerMax)
	if err != nil {
		if e.ctx.Err() != nil {
			return e.ctx.Err()
		}
		return fmt.Errorf("%s did not answer", e.app)
	}
	if err := e.statusErr(status, ans); err != nil {
		return err
	}
	if err := json.Unmarshal(ans, out); err != nil {
		return fmt.Errorf("%s answered in a way Yard cannot read", e.app)
	}
	return nil
}

// statusErr turns a non-200 answer into one plain error; the app's own message is cleaned and cut.
func (e *intoRun) statusErr(status int, ans []byte) error {
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return errGone
	}
	var m struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(ans, &m)
	if msg := logText(m.Message, 200); msg != "" {
		return fmt.Errorf("%s answered %d: %s", e.app, status, msg)
	}
	return fmt.Errorf("%s answered %d", e.app, status)
}

// label is how a file is named in the log.
func label(p string) string { return "“" + logText(path.Base(p), 120) + "”" }

func (e *intoRun) batch(files []IndexRow) error {
	rows := make([]appRow, len(files))
	for i, f := range files {
		rows[i] = toAppRow(f)
	}
	body := map[string]any{"workspace": e.ws, "rows": rows}
	var plan planAnswer
	if err := e.call("plan", body, &plan); err != nil {
		return e.fatal(err)
	}
	if len(plan.Rows) != len(rows) {
		return fmt.Errorf("%s answered in a way Yard cannot read", e.app)
	}
	// Send the bytes of every distinct file the app does not hold yet.
	sendFail := map[string]string{}
	var need []IndexRow
	sent := map[string]bool{}
	for i, p := range plan.Rows {
		if p.Fate != "restore" || !p.Need || sent[files[i].Blob] {
			continue
		}
		sent[files[i].Blob] = true
		need = append(need, files[i])
	}
	if err := e.sendAll(need, sendFail); err != nil {
		return e.fatal(err)
	}
	var applyIdx []int
	var applyRows []appRow
	for i, p := range plan.Rows {
		switch {
		case p.Fate == "same":
			e.t.same++
			e.progress(1)
		case p.Fate == "restore":
			if why, bad := sendFail[files[i].Blob]; bad {
				e.t.failed = append(e.t.failed, label(files[i].Path)+" could not be put back: "+why+".")
				e.progress(1)
				continue
			}
			applyIdx = append(applyIdx, i)
			applyRows = append(applyRows, rows[i])
		default:
			e.t.left = append(e.t.left, label(files[i].Path)+" was not put back: "+e.reason(p.Reason))
			e.progress(1)
		}
	}
	if len(applyRows) == 0 {
		return nil
	}
	var ans applyAnswer
	if err := e.call("apply", map[string]any{"workspace": e.ws, "rows": applyRows}, &ans); err != nil {
		return e.fatal(err)
	}
	if len(ans.Rows) != len(applyRows) {
		return fmt.Errorf("%s answered in a way Yard cannot read", e.app)
	}
	for k, a := range ans.Rows {
		f := files[applyIdx[k]]
		switch a.Result {
		case "restored":
			e.t.restored++
			if as := logText(a.As, 300); as != "" && as != logText(f.Path, 300) {
				from, to := label(f.Path), label(as)
				if from == to {
					from, to = "“"+logText(f.Path, 200)+"”", "“"+as+"”"
				}
				e.t.renamed = append(e.t.renamed, fmt.Sprintf("%s came back as %s because another file has that name now.", from, to))
			}
		case "same":
			e.t.same++
		default:
			e.t.left = append(e.t.left, label(f.Path)+" was not put back: "+e.reason(a.Reason))
		}
		e.progress(1)
	}
	return nil
}

func (e *intoRun) reason(r string) string {
	if r = logText(r, 200); r != "" {
		return r
	}
	return e.app + " did not say why"
}

func (e *intoRun) progress(n int) {
	e.doneN += n
	e.j.Progress(float64(e.doneN)/float64(e.total)*100, fmt.Sprintf("%d of %d", e.doneN, e.total))
}

// fatal logs what was done so far and returns the error, with the plain sentence when the workspace is gone.
func (e *intoRun) fatal(err error) error {
	e.report()
	if errors.Is(err, errGone) {
		return invalid("This workspace is no longer in %s. Copy the files to a folder instead.", e.app)
	}
	return err
}

// sendAll sends the bytes of the files the app asked for. Small files are read back from the restore point a group at a time
// with one `restic restore --include-file` into Yard's scratch folder (the way restore to a folder reads), because every
// `restic dump` opens the repository again, which costs about as much as a small file is worth; each file is then streamed
// to the app from the scratch folder. A file of intoStreamMin or more is streamed straight out of `restic dump`, so a big file
// never needs room on disk. A group that cannot be read back (no room, restic failing) falls back to one dump per file.
// Failures of single files go to fail, keyed by blob; only a gone workspace or a cancelled run is an error.
func (e *intoRun) sendAll(need []IndexRow, fail map[string]string) error {
	var small [][]IndexRow
	var cur []IndexRow
	var curBytes int64
	for _, row := range need {
		if row.Size >= intoStreamMin || row.Size < 0 || !SafeBlob(row.Blob) {
			if err := e.sendOne(row, fail); err != nil {
				return err
			}
			continue
		}
		if len(cur) > 0 && (len(cur) >= intoGroupFiles || curBytes+row.Size > intoGroupBytes) {
			small = append(small, cur)
			cur, curBytes = nil, 0
		}
		cur = append(cur, row)
		curBytes += row.Size
	}
	if len(cur) > 0 {
		small = append(small, cur)
	}
	for _, group := range small {
		if err := e.ctx.Err(); err != nil {
			return err
		}
		done := map[string]bool{}
		refs := make([]blobRef, len(group))
		byBlob := map[string]IndexRow{}
		for i, row := range group {
			refs[i] = blobRef{Blob: row.Blob, Size: row.Size}
			byBlob[row.Blob] = row
		}
		var fatal error
		err := e.s.forBatches(e.ctx, e.r, e.actor, e.ns.snap, e.ns.meta.Storage, refs, func(batch []blobRef, local func(string) (string, error)) error {
			for _, b := range batch {
				row := byBlob[b.Blob]
				p, lerr := local(b.Blob)
				if lerr != nil {
					continue // sent by the fallback below, which reports why it cannot be read
				}
				done[b.Blob] = true
				if err := e.sendFile(row, p, fail); err != nil {
					fatal = err
					return err
				}
			}
			return nil
		})
		if fatal != nil {
			return fatal
		}
		if e.ctx.Err() != nil {
			return e.ctx.Err()
		}
		_ = err // whatever stopped the group, what is not sent yet is sent one by one
		for _, row := range group {
			if !done[row.Blob] {
				if err := e.sendOne(row, fail); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// sendOne streams one file out of `restic dump`; its failure is recorded for the file, except when the run cannot go on.
func (e *intoRun) sendOne(row IndexRow, fail map[string]string) error {
	if err := e.ctx.Err(); err != nil {
		return err
	}
	if err := e.sendBlob(row); err != nil {
		if errors.Is(err, errGone) || e.ctx.Err() != nil {
			return err
		}
		fail[row.Blob] = err.Error()
	}
	return nil
}

// sendFile streams a file of the scratch folder to the app.
func (e *intoRun) sendFile(row IndexRow, p string, fail map[string]string) error {
	f, err := os.Open(p)
	if err != nil {
		fail[row.Blob] = "it could not be read from the restore point"
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		fail[row.Blob] = "it could not be read from the restore point"
		return nil
	}
	target := e.base + "/blob?workspace=" + url.QueryEscape(e.ws) + "&blob=" + url.QueryEscape(row.Blob)
	status, ans, err := e.s.o.Suite.Do(e.ctx, e.slug, http.MethodPut, target, f, st.Size(), 4<<10)
	if e.ctx.Err() != nil {
		return e.ctx.Err()
	}
	if err := e.blobAnswer(status, ans, err); err != nil {
		if errors.Is(err, errGone) {
			return err
		}
		fail[row.Blob] = err.Error()
	}
	return nil
}

// sendBlob streams one stored file out of the restore point into the app's blob route. The bytes pass through a pipe:
// restic writes, the HTTP request reads, nothing is kept. A failed dump cuts the request short, so the app never
// stores a partial file (it also checks the hash).
func (e *intoRun) sendBlob(row IndexRow) error {
	if !SafeBlob(row.Blob) {
		return errors.New("this file cannot be read back safely")
	}
	ctx, cancel := context.WithCancel(e.ctx)
	defer cancel()
	pr, pw := io.Pipe()
	dumped := make(chan error, 1)
	go func() {
		err := e.s.restic.Dump(ctx, e.r.Repo, e.actor, e.ns.snap, path.Join(e.ns.meta.Storage, row.Blob), pw)
		_ = pw.CloseWithError(err) // nil reads as the end of the file
		dumped <- err
	}()
	target := e.base + "/blob?workspace=" + url.QueryEscape(e.ws) + "&blob=" + url.QueryEscape(row.Blob)
	status, ans, err := e.s.o.Suite.Do(ctx, e.slug, http.MethodPut, target, pr, -1, 4<<10)
	cancel()
	_ = pr.CloseWithError(io.ErrClosedPipe)
	derr := <-dumped
	if e.ctx.Err() != nil {
		return e.ctx.Err()
	}
	return e.blobResult(status, ans, err, derr)
}

// blobResult decides what a dump-and-PUT came to. When the app answered with a refusal before the stream ended (over the
// quota, too big, a hash it did not expect), its answer is the cause and the cut-off dump only the effect: restic is killed
// when the request is over, so its error must not be read as "could not be read from the restore point".
func (e *intoRun) blobResult(status int, ans []byte, err, derr error) error {
	if err == nil && status != http.StatusOK {
		return e.blobAnswer(status, ans, nil)
	}
	if derr != nil && !errors.Is(derr, io.ErrClosedPipe) {
		return errors.New("it could not be read from the restore point")
	}
	if err != nil {
		return fmt.Errorf("%s did not take it", e.app)
	}
	return e.blobAnswer(status, ans, nil)
}

// blobAnswer turns the app's answer to a blob PUT into one plain error (nil when it was kept).
func (e *intoRun) blobAnswer(status int, ans []byte, err error) error {
	if err != nil {
		return fmt.Errorf("%s did not take it", e.app)
	}
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusRequestEntityTooLarge:
		return fmt.Errorf("there is not enough room in %s for it", e.app)
	case http.StatusUnprocessableEntity:
		return fmt.Errorf("what Yard read from the restore point is not what %s expected, so it was not kept", e.app)
	case http.StatusNotFound:
		return errGone
	}
	return e.statusErr(status, ans)
}

// report writes the summary lines of the run.
func (e *intoRun) report() {
	t, j, app := e.t, e.j, e.app
	if t.restored+t.same+len(t.left)+len(t.failed) == 0 {
		return
	}
	j.Logf("Put back %s into %s.", plural(t.restored, "file", "files"), app)
	if t.same == 1 {
		j.Logf("1 file was already there and was left as it is.")
	} else if t.same > 1 {
		j.Logf("%d files were already there and were left as they are.", t.same)
	}
	list(j, t.renamed, "came back under a new name")
	logNatives(j, t.natives, app)
	if t.unsafe > 0 {
		if t.unsafe == 1 {
			j.Logf("Left out 1 entry whose name or stored file could not be used safely.")
		} else {
			j.Logf("Left out %d entries whose names or stored files could not be used safely.", t.unsafe)
		}
	}
	list(j, t.left, "were not put back")
	list(j, t.failed, "could not be put back")
}

// list writes up to intoListMax sentences and then "and N more ...".
func list(j *jobs.Job, lines []string, more string) {
	for i, l := range lines {
		if i == intoListMax {
			j.Logf("and %d more %s.", len(lines)-intoListMax, more)
			return
		}
		j.Logf("%s", l)
	}
}
