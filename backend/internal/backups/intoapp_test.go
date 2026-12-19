// @file intoapp_test.go
// @description Tests of "Back into <app>": when it is offered (label, running, info), the exact calls of a run against a fake app that implements the contract (plan, streamed blobs, apply), same, new-name and refused rows, folders expanded and natives left out, batches of 1000, a stopped app, a gone workspace, one file failing on the way, answers from the app treated as untrusted text, and cancelling.
package backups

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"yard/internal/hostexec"
	"yard/internal/jobs"
)

const wsPersonal = "ash2684wmhzmo6v"

func TestIntoAppIsOfferedOnlyWhenTheAppCanTakeFiles(t *testing.T) {
	h := newHarness(t)
	app, dest, snap := h.withApp(driftIndexes(t))
	ans, err := h.svc.Names(context.Background(), "t", dest, snap)
	if err != nil || ans.IntoApp == nil || !ans.IntoApp.Available {
		t.Fatalf("available: %+v %v", ans.IntoApp, err)
	}
	check := func(label string, want IntoAppAnswer) {
		t.Helper()
		a, err := h.svc.Names(context.Background(), "t", dest, snap)
		if err != nil || a.IntoApp == nil || *a.IntoApp != want {
			t.Errorf("%s: got %+v want %+v (%v)", label, a.IntoApp, want, err)
		}
	}
	app.restore = 0
	check("info without restore", IntoAppAnswer{Reason: "Update Drift to use this."})
	app.restore = 1
	h.eng.containers[0].State = "exited"
	check("stopped", IntoAppAnswer{Reason: "Start Drift first."})
	h.eng.containers[0].State = "running"
	delete(h.eng.containers[0].Labels, LabelRestore)
	check("no label (an old install)", IntoAppAnswer{Reason: "Update Drift to use this."})
	h.eng.containers[0].Labels[LabelRestore] = "/api/yard/anything"
	check("a label that is not a suite route", IntoAppAnswer{Reason: "Update Drift to use this."})
	h.eng.containers[0].Labels[LabelRestore] = "/api/suite/restore"
	app.srv.Close()
	check("not answering", IntoAppAnswer{Reason: "Drift is not answering just now."})
	// An app Yard does not manage never offers it.
	h.svc.o.Suite = suiteVia{app: app, known: "other"}
	if a, _ := h.svc.Names(context.Background(), "t", dest, snap); a.IntoApp != nil {
		t.Errorf("not a managed app: %+v", a.IntoApp)
	}
	h.svc.o.Suite = nil
	if a, _ := h.svc.Names(context.Background(), "t", dest, snap); a.IntoApp != nil {
		t.Errorf("no suite: %+v", a.IntoApp)
	}
}

func TestRestoreLabelIsValidated(t *testing.T) {
	for v, ok := range map[string]bool{"/api/suite/restore": true, "/api/suite/restore/v2": true, "": false, "/api/suite/": false, "/api/suite/../x": false, "/api/yard/restore": false,
		"/api/suite/restore?x=1": false, "/api/suite/restore/": false, "api/suite/restore": false, "/api/suite/Re store": false, "http://x/api/suite/restore": false} {
		if _, got := parseRestoreLabel(v); got != ok {
			t.Errorf("%q: %v", v, got)
		}
	}
}

func TestIntoAppPutsFilesBackStreamingThemFromTheRestorePoint(t *testing.T) {
	h := newHarness(t)
	app, dest, snap := h.withApp(driftIndexes(t))
	budget := "blobs/fa/faba9ab0aaa17a0382fdbb8b711a52242bbd43da9f31d00ed8e8cc274145d6fd"
	cafe := "blobs/f4/f4d505bf7a1ad4696471db78fa54fc05752b48b95e3b2e1e244727a4039cc4c2"
	app.have[cafe] = true // already stored for another file: no bytes are sent
	app.fate = func(r appRow) (string, string, string) {
		switch path.Base(r.Path) {
		case "budget.txt":
			return "restore", "Docs/budget (2).txt", ""
		case "IMG_0001 copy.jpg":
			return "same", r.Path, ""
		}
		return "restore", r.Path, ""
	}
	// A folder, a file inside a chosen folder again, a page (native) and a whole folder of natives.
	j, err := h.svc.StartRestoreIntoApp("tester", intoReq(dest, snap, wsPersonal, "Docs", "Docs/budget.txt", "Holiday photos 2024/Day 1", "Pages"))
	if err != nil {
		t.Fatal(err)
	}
	log := jobLog(h, j)
	if rec := h.wait(j); rec.GetString("status") != "succeeded" {
		t.Fatalf("job failed: %s\n%s", rec.GetString("error"), log)
	}
	if app.badAuth != 0 {
		t.Errorf("%d calls without the key", app.badAuth)
	}
	// One plan with the file rows only (no dirs, no natives, each file once, original paths and blobs).
	if len(app.plans) != 1 {
		t.Fatalf("plans: %d", len(app.plans))
	}
	got := app.sentPaths(app.plans, 0)
	want := []string{"Docs/Café menu.txt", "Docs/Tax returns/2024 return.pdf", "Docs/budget.txt", "Holiday photos 2024/Day 1/IMG_0001 copy.jpg", "Holiday photos 2024/Day 1/IMG_0001.jpg"}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("rows sent\n got %q\nwant %q", got, want)
	}
	for _, r := range app.plans[0] {
		if r.State != "live" || r.Kind != "file" || !strings.HasPrefix(r.Blob, "blobs/") || r.Modified != "2026-12-08T10:48:13Z" {
			t.Errorf("row %+v", r)
		}
	}
	// The bytes of what was needed arrived exactly, once per blob, and nothing else was sent.
	if string(app.blobs[budget]) != string(blobBytes(budget)) || app.blobs[cafe] != nil {
		t.Errorf("blobs: %d, budget %q", len(app.blobs), app.blobs[budget])
	}
	if n := len(app.blobs); n != 3 { // budget, the tax return, the photo (twice named, once sent)
		t.Errorf("blobs sent: %d", n)
	}
	// Apply goes after every blob and leaves the "same" row out.
	if len(app.applies) != 1 || len(app.applies[0]) != 4 {
		t.Fatalf("applies: %v", app.applies)
	}
	if i := slices.Index(app.order, "apply"); slices.Contains(app.order[i:], "blob") || app.order[0] != "plan" {
		t.Errorf("order %v", app.order)
	}
	for _, s := range []string{
		"Putting back 5 files into Drift.",
		"Put back 4 files into Drift.",
		"1 file was already there and was left as it is.",
		"“budget.txt” came back as “budget (2).txt” because another file has that name now.",
		"Left out 3 pages and task lists. They come back when you restore all of Drift.",
	} {
		if !strings.Contains(log, s) {
			t.Errorf("log lacks %q:\n%s", s, log)
		}
	}
	// Small files are read back with one restore into the scratch folder and streamed from there: restic is started once for
	// the three blobs, not once per blob (every dump opens the repository again). Only the index files were dumped.
	if n := len(h.resticCalls("restore")); n != 1 {
		t.Errorf("restore calls: %d, want 1 for the three blobs sent", n)
	}
	if n := len(h.resticCalls("dump")); n != 2 {
		t.Errorf("dump calls: %d, want only the 2 index files", n)
	}
	// One audit record: who, which app, the counts.
	var n int
	recs, _ := h.app.FindAllRecords("audit")
	for _, r := range recs {
		if r.GetString("action") == "backups.restore.into-app" {
			n++
			d := r.GetString("detail")
			if r.GetString("actor") != "tester" || r.GetString("target") != "drift" || !strings.Contains(d, `"restored":4`) || !strings.Contains(d, `"alreadyThere":1`) || !strings.Contains(d, `"renamed":1`) || !strings.Contains(d, `"leftOut":3`) {
				t.Errorf("audit: %s %s %s", r.GetString("actor"), r.GetString("target"), d)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d audit records", n)
	}
}

func TestIntoAppRefusedRowsAndPlurals(t *testing.T) {
	h := newHarness(t)
	app, dest, snap := h.withApp(driftIndexes(t))
	app.fate = func(r appRow) (string, string, string) {
		switch path.Base(r.Path) {
		case "budget.txt":
			return "refused", "", "Drift does not allow the name \"budget.txt\"."
		case "2024 return.pdf":
			return "same", r.Path, ""
		}
		return "restore", r.Path, ""
	}
	j, _ := h.svc.StartRestoreIntoApp("t", intoReq(dest, snap, wsPersonal, "Docs"))
	log := jobLog(h, j)
	for _, s := range []string{"Put back 1 file into Drift.", "1 file was already there and was left as it is.", "“budget.txt” was not put back: Drift does not allow the name \"budget.txt\"."} {
		if !strings.Contains(log, s) {
			t.Errorf("log lacks %q:\n%s", s, log)
		}
	}
	if rec := h.wait(j); rec.GetString("status") != "succeeded" {
		t.Errorf("a refusal by the app is a note, not a failure: %s", rec.GetString("error"))
	}
}

func TestIntoAppListsAtMostTwentyNewNames(t *testing.T) {
	h := newHarness(t)
	app, dest, snap := h.withApp(map[string][]byte{"manyws.tsv": manyIndex(30)})
	app.fate = func(r appRow) (string, string, string) {
		return "restore", strings.TrimSuffix(r.Path, ".txt") + " (2).txt", ""
	}
	j, _ := h.svc.StartRestoreIntoApp("t", intoReq(dest, snap, "manyws", "Many"))
	log := jobLog(h, j)
	if c := strings.Count(log, "because another file has that name now."); c != 20 {
		t.Errorf("%d new-name lines:\n%s", c, log)
	}
	if !strings.Contains(log, "and 10 more came back under a new name.") || !strings.Contains(log, "Put back 30 files into Drift.") {
		t.Errorf("log:\n%s", log)
	}
}

// manyIndex is an index of n small files in one folder "Many" (blobs are made up from the number).
func manyIndex(n int) []byte {
	var b strings.Builder
	b.WriteString("# drift index v1\n# workspace: Many\n# id: manyws\n# written: 2026-12-08T10:48:24Z\n# columns: state kind path blob size modified note\nlive\tdir\tMany\t\t0\t2026-12-08T10:48:13Z\t\n")
	for i := 0; i < n; i++ {
		h := fmt.Sprintf("%064x", i+1)
		fmt.Fprintf(&b, "live\tfile\tMany/file %04d.txt\tblobs/%s/%s\t10\t2026-12-08T10:48:13Z\t\n", i, h[:2], h)
	}
	return []byte(b.String())
}

func TestIntoAppSendsMoreThanAThousandFilesInBatches(t *testing.T) {
	h := newHarness(t)
	app, dest, snap := h.withApp(map[string][]byte{"manyws.tsv": manyIndex(2300)})
	// The app already holds every blob: only plan and apply are called.
	app.fate = nil
	j, _ := h.svc.StartRestoreIntoApp("t", intoReq(dest, snap, "manyws", "Many"))
	for _, r := range app.plans { // none is held yet
		_ = r
	}
	log := jobLog(h, j)
	if rec := h.wait(j); rec.GetString("status") != "succeeded" {
		t.Fatalf("%s\n%s", rec.GetString("error"), log)
	}
	var sizes []int
	for _, p := range app.plans {
		sizes = append(sizes, len(p))
	}
	if !slices.Equal(sizes, []int{1000, 1000, 300}) {
		t.Errorf("plan batches %v", sizes)
	}
	if len(app.applies) != 3 || len(app.blobs) != 2300 {
		t.Errorf("applies %d blobs %d", len(app.applies), len(app.blobs))
	}
	if !strings.Contains(log, "Put back 2300 files into Drift.") {
		t.Errorf("log:\n%s", log)
	}
}

func TestIntoAppAWorkspaceThatIsGoneIsOnePlainSentence(t *testing.T) {
	h := newHarness(t)
	app, dest, snap := h.withApp(driftIndexes(t))
	app.gone = true
	j, _ := h.svc.StartRestoreIntoApp("t", intoReq(dest, snap, wsPersonal, "Docs"))
	rec := h.wait(j)
	if rec.GetString("status") != "failed" || rec.GetString("error") != "This workspace is no longer in Drift. Copy the files to a folder instead." {
		t.Errorf("%s %q", rec.GetString("status"), rec.GetString("error"))
	}
}

func TestIntoAppAStoppedAppOrOnlyPagesFailsWithAPlainReason(t *testing.T) {
	h := newHarness(t)
	_, dest, snap := h.withApp(driftIndexes(t))
	h.eng.containers[0].State = "exited"
	j, _ := h.svc.StartRestoreIntoApp("t", intoReq(dest, snap, wsPersonal, "Docs"))
	if rec := h.wait(j); rec.GetString("status") != "failed" || rec.GetString("error") != "Start Drift first." {
		t.Errorf("stopped: %s %q", rec.GetString("status"), rec.GetString("error"))
	}
	h.eng.containers[0].State = "running"
	j, _ = h.svc.StartRestoreIntoApp("t", intoReq(dest, snap, wsPersonal, "Pages"))
	rec := h.wait(j)
	if rec.GetString("status") != "failed" || !strings.Contains(rec.GetString("error"), "Pages and task lists come back when you restore all of Drift.") {
		t.Errorf("only pages: %s %q", rec.GetString("status"), rec.GetString("error"))
	}
}

func TestIntoAppOneFileFailingDoesNotStopTheRest(t *testing.T) {
	h := newHarness(t)
	app, dest, snap := h.withApp(driftIndexes(t))
	budget := "blobs/fa/faba9ab0aaa17a0382fdbb8b711a52242bbd43da9f31d00ed8e8cc274145d6fd"
	tax := "blobs/aa/aa46f1f3927ba7674bd0fd232c3c244db9e8db8ae3b2df80ab56162ea98081ff"
	cafe := "blobs/f4/f4d505bf7a1ad4696471db78fa54fc05752b48b95e3b2e1e244727a4039cc4c2"
	app.put = func(blob string) int {
		switch blob {
		case budget:
			return 422
		case tax:
			return 413
		}
		return 200
	}
	// And the restore point cannot read one more file: the group's restore fails, so every file falls back to its own dump,
	// and the dump fails halfway for this one.
	h.fr.Fail = func(c hostexec.Cmd, sub string) *hostexec.Answer {
		if sub == "restore" {
			return &hostexec.Answer{ExitCode: 1, Stderr: "Fatal: cannot restore"}
		}
		if sub == "dump" && strings.HasSuffix(c.Args[len(c.Args)-1], cafe) {
			return &hostexec.Answer{ExitCode: 1, Stderr: "Fatal: blob missing"}
		}
		return nil
	}
	j, _ := h.svc.StartRestoreIntoApp("t", intoReq(dest, snap, wsPersonal, "Docs", "Music/song one.mp3"))
	log := jobLog(h, j)
	rec := h.wait(j)
	if rec.GetString("status") != "failed" || rec.GetString("error") != "3 files could not be put back" {
		t.Errorf("%s %q", rec.GetString("status"), rec.GetString("error"))
	}
	for _, s := range []string{
		"Put back 1 file into Drift.",
		"“budget.txt” could not be put back: what Yard read from the restore point is not what Drift expected, so it was not kept.",
		"“2024 return.pdf” could not be put back: there is not enough room in Drift for it.",
		"“Café menu.txt” could not be put back: it could not be read from the restore point.",
	} {
		if !strings.Contains(log, s) {
			t.Errorf("log lacks %q:\n%s", s, log)
		}
	}
	// Only the file that arrived was applied; a cut upload kept nothing in the app.
	if len(app.applies) != 1 || len(app.applies[0]) != 1 || app.applies[0][0].Path != "Music/song one.mp3" {
		t.Errorf("applies %v", app.applies)
	}
	if app.blobs[cafe] != nil {
		t.Error("a half-read file was kept")
	}
}

func TestIntoAppTreatsWhatTheAppAnswersAsUntrustedText(t *testing.T) {
	h := newHarness(t)
	app, dest, snap := h.withApp(driftIndexes(t))
	evil := "bad\nINJECTED LINE\x1b[31m red\x00 \u202e" + strings.Repeat("x", 5000)
	app.fate = func(r appRow) (string, string, string) {
		switch path.Base(r.Path) {
		case "budget.txt":
			return "refused", "", evil
		case "2024 return.pdf":
			return "restore", "Docs/Tax returns/" + evil + ".pdf", ""
		}
		return "restore", r.Path, ""
	}
	j, _ := h.svc.StartRestoreIntoApp("t", intoReq(dest, snap, wsPersonal, "Docs"))
	log := jobLog(h, j)
	b, _ := os.ReadFile(filepath.Join(h.root, "jobs", j.ID+".log"))
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if len(line) > 1200 || strings.ContainsAny(line, "\x1b\x00\u202e") {
			t.Errorf("unsafe log line (%d bytes): %.80q", len(line), line)
		}
	}
	if strings.Contains(log, "\nINJECTED LINE") {
		t.Errorf("a reason started a log line of its own:\n%.600s", log)
	}
	if !strings.Contains(log, "“budget.txt” was not put back: bad INJECTED LINE") {
		t.Errorf("log:\n%.800s", log)
	}
}

func TestIntoAppAnswerOfTheWrongSizeIsRefused(t *testing.T) {
	h := newHarness(t)
	app, dest, snap := h.withApp(driftIndexes(t))
	app.srv.Config.Handler = nil
	app.srv.Config.Handler = wrongCount{app}
	j, _ := h.svc.StartRestoreIntoApp("t", intoReq(dest, snap, wsPersonal, "Docs"))
	rec := h.wait(j)
	if rec.GetString("status") != "failed" || rec.GetString("error") != "Drift answered in a way Yard cannot read" {
		t.Errorf("%s %q", rec.GetString("status"), rec.GetString("error"))
	}
}

func TestIntoAppCancelStopsTheRun(t *testing.T) {
	h := newHarness(t)
	app, dest, snap := h.withApp(driftIndexes(t))
	started := make(chan struct{})
	app.planHook = func(ctx context.Context) {
		close(started)
		select {
		case <-ctx.Done():
		case <-time.After(10 * time.Second):
		}
	}
	j, _ := h.svc.StartRestoreIntoApp("t", intoReq(dest, snap, wsPersonal, "Docs"))
	<-started
	if err := h.jobs.Cancel(j.ID); err != nil {
		t.Fatal(err)
	}
	if rec := h.wait(j); rec.GetString("status") != "cancelled" {
		t.Errorf("status %s %q", rec.GetString("status"), rec.GetString("error"))
	}
	if len(app.applies) != 0 {
		t.Error("applied after cancel")
	}
}

func TestIntoAppRefusesBadRequests(t *testing.T) {
	h := newHarness(t)
	_, dest, snap := h.withApp(driftIndexes(t))
	for name, req := range map[string]IntoAppRequest{
		"no paths":     intoReq(dest, snap, wsPersonal),
		"climbing":     intoReq(dest, snap, wsPersonal, "../etc"),
		"bad ws":       intoReq(dest, snap, "../x", "Docs"),
		"unknown dest": intoReq("nope", snap, wsPersonal, "Docs"),
	} {
		if _, err := h.svc.StartRestoreIntoApp("t", req); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	var _ *jobs.Job
}

func TestBundledLabelsFillInForSuiteAppsInstalledBeforeThem(t *testing.T) {
	bundled := map[string]string{LabelIndex: "/app/pb_data/storage/index", LabelRestore: "/api/suite/restore"}
	// A container with no yard.backup.* labels at all, as an old install has.
	h := newHarness(t)
	h.addIndexedApp("")
	app := newFakeApp(t)
	h.svc.o.Suite = suiteVia{app: app, known: "drift", bundled: bundled}
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	ans, err := h.svc.Names(context.Background(), "t", dest, snap)
	if err != nil || !ans.Available || ans.IntoApp == nil || !ans.IntoApp.Available {
		t.Fatalf("a bundled suite app without labels: %+v %v", ans, err)
	}
	// The index folder still resolves through the container's real mounts.
	if got, _ := h.svc.appIndexDir(context.Background(), "drift"); got != driftData+"/storage/index" {
		t.Errorf("index dir %q", got)
	}
}

func TestAContainerLabelWinsOverTheBundledOne(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/other/index")
	h.eng.containers[len(h.eng.containers)-1].Labels[LabelRestore] = "/api/suite/mine"
	h.svc.o.Suite = suiteVia{app: newFakeApp(t), known: "drift", bundled: map[string]string{LabelIndex: "/app/pb_data/storage/index", LabelRestore: "/api/suite/restore"}}
	if got, _ := h.svc.appIndexDir(context.Background(), "drift"); got != driftData+"/other/index" {
		t.Errorf("index dir %q", got)
	}
	if base, _ := h.svc.intoApp(context.Background(), "drift"); base != "/api/suite/mine" {
		t.Errorf("restore base %q", base)
	}
}

func TestAnAppThatIsNotABundledSuiteAppGetsNoFallback(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("")
	h.svc.o.Suite = suiteVia{app: newFakeApp(t), known: "other", bundled: map[string]string{LabelIndex: "/app/pb_data/storage/index"}}
	if got, _ := h.svc.appIndexDir(context.Background(), "drift"); got != "" {
		t.Errorf("a non-suite app got %q", got)
	}
	h.svc.o.Suite = nil
	if got, _ := h.svc.appIndexDir(context.Background(), "drift"); got != "" {
		t.Errorf("no suite: %q", got)
	}
}

// Drift refuses a request body over 1 MB (docs/api/suite-restore.md): a thousand rows with long paths must be cut by size too.
func TestIntoAppBatchesStayUnderTheAppsBodyLimit(t *testing.T) {
	long := strings.Repeat("a", 250)
	var files []IndexRow
	for i := 0; i < 1000; i++ {
		p := strings.Repeat(long+"/", 15) + fmt.Sprintf("file %04d.txt", i) // about 3.8 KB, within the 4096-byte path limit
		h := fmt.Sprintf("%064x", i+1)
		files = append(files, IndexRow{State: IdxLive, Kind: IdxFile, Path: p, Blob: "blobs/" + h[:2] + "/" + h, Size: 1})
	}
	batches := splitBatches(files)
	n := 0
	for _, b := range batches {
		raw, _ := json.Marshal(map[string]any{"workspace": "manyws", "rows": func() []appRow {
			rows := make([]appRow, len(b))
			for i, f := range b {
				rows[i] = toAppRow(f)
			}
			return rows
		}()})
		if len(raw) > 1<<20 || len(b) > intoBatch {
			t.Errorf("a batch of %d rows is %d bytes", len(b), len(raw))
		}
		if b[0].Path != files[n].Path {
			t.Errorf("order lost at %d", n)
		}
		n += len(b)
	}
	if n != 1000 || len(batches) < 3 {
		t.Errorf("rows %d in %d batches", n, len(batches))
	}
	if got := splitBatches(nil); len(got) != 0 {
		t.Errorf("empty input: %v", got)
	}
}

// A big file is streamed out of `restic dump` (no room needed on disk); the small ones around it come from one restore.
func TestIntoAppStreamsBigFilesAndReadsSmallOnesInOneRestore(t *testing.T) {
	h := newHarness(t)
	idx := manyIndex(3)
	// Make the second file "70 MB" in the index; the fake repository holds a few bytes for it, which is all this test needs.
	lines := strings.Split(string(idx), "\n")
	for i, l := range lines {
		if strings.Contains(l, "file 0001.txt") {
			lines[i] = strings.Replace(l, "\t10\t", "\t73400320\t", 1)
		}
	}
	app, dest, snap := h.withApp(map[string][]byte{"manyws.tsv": []byte(strings.Join(lines, "\n"))})
	j, _ := h.svc.StartRestoreIntoApp("t", intoReq(dest, snap, "manyws", "Many"))
	log := jobLog(h, j)
	if rec := h.wait(j); rec.GetString("status") != "succeeded" {
		t.Fatalf("%s\n%s", rec.GetString("error"), log)
	}
	if len(app.blobs) != 3 {
		t.Errorf("blobs %d", len(app.blobs))
	}
	if n := len(h.resticCalls("restore")); n != 1 {
		t.Errorf("restore calls %d, want 1 for the two small files", n)
	}
	if n := len(h.resticCalls("dump")); n != 2 { // the index, and the big file
		t.Errorf("dump calls %d, want the index and the big file", n)
	}
}

// An app that refuses a big file before it has read it (quota, size) must be reported as what it said, not as a restore point
// that could not be read: the dump killed when the request ends is the effect, not the cause (found against a real Drift).
func TestIntoAppBlobResultBlamesTheAppThatAnsweredNotTheCutOffDump(t *testing.T) {
	e := &intoRun{app: "Drift"}
	killed := errors.New("signal: killed")
	for _, c := range []struct {
		name      string
		status    int
		err, derr error
		want      string
	}{
		{"kept", 200, nil, nil, ""},
		{"too big, dump killed after the answer", 413, nil, killed, "there is not enough room in Drift for it"},
		{"server error, dump killed after the answer", 500, nil, killed, "Drift answered 500"},
		{"dump failed halfway, request cut short", 0, io.ErrUnexpectedEOF, killed, "it could not be read from the restore point"},
		{"dump failed, app answered the short body", 400, nil, nil, "Drift answered 400"},
		{"app unreachable", 0, errors.New("refused"), nil, "Drift did not take it"},
		{"app hung up, pipe closed", 0, io.ErrClosedPipe, io.ErrClosedPipe, "Drift did not take it"},
	} {
		err := e.blobResult(c.status, []byte(`{"message":""}`), c.err, c.derr)
		switch {
		case c.want == "" && err != nil, c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}
