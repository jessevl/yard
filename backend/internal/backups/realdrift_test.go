//go:build realrestic

// @file realdrift_test.go
// @description The two halves of "restore into Drift" against each other: Yard's real code (names fetch from a real restic repository, listing, the "Back into <app>" job, restore to a folder) driven against a real, managed Drift over HTTP, with the push key derived by Frameer's suitetoken, as Yard derives it. Assertions are made on Drift's side through Drift's own API. Not part of `make check`; see the variables below and backend/internal/backups/testdata/realdrift for the helper that fills Drift, backs up and changes it.
//
// Run (restic binary of the version Yard pins; a Drift that was filled, backed up with `restic backup --tag app:drift <box>/mnt/data1/apps/drift/data`, then changed; the recipe is in testdata/realdrift/main.go):
//
//	YARD_REAL_RESTIC=/path/restic YARD_REAL_BOX=<box> YARD_REAL_REPO_PASSWORD=<pw> YARD_REAL_DRIFT=http://127.0.0.1:17510 \
//	YARD_REAL_DRIFT_SECRET=<64 hex> YARD_REAL_DRIFT_YARD_URL=<the DRIFT_YARD_URL Drift runs with> YARD_REAL_DRIFT_BEFORE=before.json \
//	go test -p 2 -tags realrestic -run TestRealDrift -v -count=1 ./internal/backups/
//
// The destination is the local repository <box>/mnt/b unless YARD_REAL_DEST_JSON holds a DestinationInput (kind, config, credentials) for an S3 or SFTP repository that holds the same snapshot.
package backups

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jessevl/frameer/go/suitetoken"

	"yard/internal/hostexec"
	"yard/internal/jobs"
)

// --- Drift, from the outside --------------------------------------------------------------------------------

type driftSide struct {
	t           *testing.T
	base, token string
	ws          string
}

func driftSignIn(t *testing.T, base, secret, yardURL string) *driftSide {
	t.Helper()
	keys, err := suitetoken.Derive(secret)
	key := keys.Signin
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	tok, err := suitetoken.Sign(suitetoken.Claims{Iss: yardURL, Aud: "drift", Sub: "e2e-person", Iat: now, Exp: now + 120, Nonce: "n2", Jti: fmt.Sprint("real-", now, "-", time.Now().Nanosecond()), Name: "E2E Person", Email: "owner@example.test", Role: "owner"}, key)
	if err != nil {
		t.Fatal(err)
	}
	d := &driftSide{t: t, base: base}
	var ans struct {
		Token string `json:"token"`
	}
	st, raw := d.req("POST", "/api/suite/signin", mustJSON(map[string]string{"idToken": tok, "nonce": "n2"}), "application/json")
	if st != 200 || json.Unmarshal(raw, &ans) != nil {
		t.Fatalf("sign in to Drift: %d %s", st, raw)
	}
	d.token = ans.Token
	var ws struct {
		Items []struct{ ID string } `json:"items"`
	}
	_, raw = d.req("GET", "/api/collections/workspaces/records?filter="+url.QueryEscape("isPersonal=true"), nil, "")
	if json.Unmarshal(raw, &ws) != nil || len(ws.Items) == 0 {
		t.Fatalf("no personal workspace: %s", raw)
	}
	d.ws = ws.Items[0].ID
	return d
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

// sha256Of hashes the body of a GET while it streams.
func (d *driftSide) sha256Of(p string) string {
	d.t.Helper()
	req, err := http.NewRequest("GET", d.base+p, nil)
	if err != nil {
		d.t.Fatal(err)
	}
	if d.token != "" {
		req.Header.Set("Authorization", d.token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		d.t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		d.t.Fatalf("download %s: %d", p, res.StatusCode)
	}
	h := sha256.New()
	if _, err := io.Copy(h, res.Body); err != nil {
		d.t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (d *driftSide) req(method, p string, body []byte, ctype string) (int, []byte) {
	d.t.Helper()
	req, err := http.NewRequest(method, d.base+p, bytes.NewReader(body))
	if err != nil {
		d.t.Fatal(err)
	}
	if d.token != "" {
		req.Header.Set("Authorization", d.token)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		d.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

// driftRow is one entry of what Drift shows.
type driftRow struct {
	Path    string `json:"path"`
	Type    string `json:"type"`
	Size    int64  `json:"size"`
	SHA     string `json:"sha,omitempty"`
	Updated string `json:"updated"`
	ID      string `json:"-"`
}

type driftTree struct {
	Counters struct {
		StorageUsed float64 `json:"storageUsed"`
	} `json:"counters"`
	Live  []driftRow `json:"live"`
	Trash []driftRow `json:"trash"`
}

func (tr driftTree) byPath() map[string]driftRow {
	m := map[string]driftRow{}
	for _, r := range tr.Live {
		m[r.Path] = r
	}
	return m
}

// tree reads every live item with the SHA-256 of every file's bytes, and the workspace's storage counter.
func (d *driftSide) tree() driftTree {
	d.t.Helper()
	type item struct {
		ID, Type, Name, Parent, Updated string
		Size                            int64
	}
	var items []item
	for page := 1; ; page++ {
		var r struct {
			Items      []item `json:"items"`
			TotalPages int    `json:"totalPages"`
		}
		st, raw := d.req("GET", fmt.Sprintf("/api/collections/items/records?perPage=500&page=%d&filter=%s", page, url.QueryEscape(fmt.Sprintf("workspace='%s' && deleted=''", d.ws))), nil, "")
		if st != 200 || json.Unmarshal(raw, &r) != nil {
			d.t.Fatalf("list items: %d %s", st, raw)
		}
		items = append(items, r.Items...)
		if page >= r.TotalPages {
			break
		}
	}
	byID := map[string]item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	var pathOf func(id string) string
	pathOf = func(id string) string {
		it, ok := byID[id]
		if !ok {
			return ""
		}
		if p := pathOf(it.Parent); p != "" {
			return p + "/" + it.Name
		}
		return it.Name
	}
	var out driftTree
	for _, it := range items {
		r := driftRow{Path: pathOf(it.ID), Type: it.Type, Size: it.Size, Updated: it.Updated, ID: it.ID}
		if it.Type == "folder" {
			r.Type = "dir"
		}
		if it.Type == "file" {
			r.SHA = d.sha256Of("/api/items/" + it.ID + "/download") // streamed: a multi-GB file must not be held in memory
		}
		out.Live = append(out.Live, r)
	}
	sort.Slice(out.Live, func(i, j int) bool { return out.Live[i].Path < out.Live[j].Path })
	var ws struct {
		StorageUsed float64 `json:"storageUsed"`
	}
	_, raw := d.req("GET", "/api/collections/workspaces/records/"+d.ws, nil, "")
	_ = json.Unmarshal(raw, &ws)
	out.Counters.StorageUsed = ws.StorageUsed
	return out
}

// --- Yard's side: the real suite key, a counting transport --------------------------------------------------

// realSuite is a SuiteApps that reaches the real Drift over HTTP the way suite.Service.Do does (same header, same
// streaming), with the key derived by Frameer's suitetoken (as Yard derives it), counting what it sends.
type realSuite struct {
	base, key string
	label     string // the bundled-label fallback is not used: the container carries the label
	// stripRestore removes "restore" from /api/suite/info, as an older Drift would answer.
	stripRestore bool

	mu     sync.Mutex
	puts   []string // the blob of every PUT
	calls  map[string]int
	status map[int]int
}

func newRealSuite(t *testing.T, base, secret string) *realSuite {
	keys, err := suitetoken.Derive(secret)
	key := keys.Push
	if err != nil {
		t.Fatal(err)
	}
	return &realSuite{base: base, key: key, calls: map[string]int{}, status: map[int]int{}}
}

func (s *realSuite) Managed(slug string) (string, bool) { return "Drift", slug == "drift" }

func (s *realSuite) BundledLabel(slug, label string) string { return "" }

func (s *realSuite) Do(ctx context.Context, slug, method, target string, body io.Reader, size int64, limit int64) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.base+target, body)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.ContentLength = size
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	req.Header.Set("Authorization", "Suite "+s.key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, limit))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls[method+" "+strings.SplitN(target, "?", 2)[0]]++
	s.status[res.StatusCode]++
	if method == http.MethodPut {
		if u, err := url.Parse(target); err == nil {
			s.puts = append(s.puts, u.Query().Get("blob"))
		}
	}
	if s.stripRestore && strings.HasPrefix(target, "/api/suite/info") {
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil {
			delete(m, "restore")
			raw, _ = json.Marshal(m)
		}
	}
	return res.StatusCode, raw, nil
}

func (s *realSuite) takePuts() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.puts
	s.puts = nil
	return p
}

// --- The test -------------------------------------------------------------------------------------------------

func envOr(t *testing.T, names ...string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = os.Getenv(n)
		if out[i] == "" {
			t.Skipf("%s is not set", n)
		}
	}
	return out
}

// realDrift sets up Yard's service against a real repository and the real Drift.
type realDrift struct {
	h      *harness
	t      *testing.T
	su     *realSuite
	dev    *driftSide
	dest   string
	snap   string
	ws     string
	box    string
	outDir string
	before driftTree
}

func (r *realDrift) run(j *jobs.Job, err error) (string, string) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
	select {
	case <-r.h.jobs.Done(j.ID):
	case <-time.After(30 * time.Minute):
		r.t.Fatal("job did not finish")
	}
	rec, e := r.h.app.FindRecordById(jobs.Collection, j.ID)
	if e != nil {
		r.t.Fatal(e)
	}
	b, _ := os.ReadFile(filepath.Join(r.h.root, "jobs", j.ID+".log"))
	return string(b), rec.GetString("status") + ": " + rec.GetString("error")
}

func newRealDrift(t *testing.T) *realDrift {
	envOr(t, "YARD_REAL_DRIFT_BEFORE")
	return newRealDriftAt(t, "")
}

// newRealDriftAt is newRealDrift for the speed runs: the restore point is the newest one that carries tag (any when empty), and
// YARD_REAL_DRIFT_BEFORE is read only when set.
func newRealDriftAt(t *testing.T, tag string) *realDrift {
	v := envOr(t, "YARD_REAL_RESTIC", "YARD_REAL_BOX", "YARD_REAL_REPO_PASSWORD", "YARD_REAL_DRIFT", "YARD_REAL_DRIFT_SECRET", "YARD_REAL_DRIFT_YARD_URL")
	bin, box, pw, base, secret, yardURL := v[0], v[1], v[2], v[3], v[4], v[5]
	beforeFile := os.Getenv("YARD_REAL_DRIFT_BEFORE")
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	h.eng.containers[len(h.eng.containers)-1].Labels[LabelRestore] = "/api/suite/restore"
	d := h.eng.details["drift-1"]
	d.Config.Labels[LabelRestore] = "/api/suite/restore"
	h.eng.details["drift-1"] = d
	su := newRealSuite(t, base, secret)
	h.svc.o.Suite = su
	local := hostexec.NewLocal(hostexec.Options{Allow: hostexec.Allowlist{"restic": {Path: bin}}})
	h.svc.o.Local, h.svc.restic.Run, h.svc.o.HostRoot = local, local, box
	outRoot := h.withHostFS()

	in := DestinationInput{Name: "real", Kind: KindLocal, Config: DestConfig{Path: "/mnt/b"}, RepoPassword: pw}
	if j := os.Getenv("YARD_REAL_DEST_JSON"); j != "" {
		if err := json.Unmarshal([]byte(j), &in); err != nil {
			t.Fatal(err)
		}
		in.RepoPassword = pw
	}
	dest, err := h.svc.CreateDestination(context.Background(), "t", in)
	if err != nil {
		t.Fatalf("destination: %v", err)
	}
	pts, err := h.svc.RestorePoints(context.Background(), "t", dest.ID, "")
	if err != nil || len(pts) == 0 {
		t.Fatalf("restore points: %v %d", err, len(pts))
	}
	var before driftTree
	if beforeFile != "" {
		raw, err := os.ReadFile(beforeFile)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &before); err != nil {
			t.Fatal(err)
		}
	}
	snap := ""
	for _, p := range pts { // newest first
		if tag == "" || slices.Contains(p.Tags, tag) {
			snap = p.ID
			break
		}
	}
	if snap == "" {
		t.Fatalf("no restore point tagged %q", tag)
	}
	dev := driftSignIn(t, base, secret, yardURL)
	return &realDrift{h: h, t: t, su: su, dev: dev, dest: dest.ID, snap: snap, ws: dev.ws, box: box, outDir: outRoot, before: before}
}

var putBackRe = regexp.MustCompile(`Put back (\d+) files?`)

// restored reads "Put back N files into Drift." out of a job log (0 when the line is absent).
func restored(log string) int {
	m := putBackRe.FindStringSubmatch(log)
	if m == nil {
		return 0
	}
	var n int
	fmt.Sscan(m[1], &n)
	return n
}

func TestRealDrift(t *testing.T) {
	r := newRealDrift(t)
	ctx := context.Background()
	h := r.h
	before := r.before
	bp := before.byPath()
	time.Sleep(3 * time.Second) // Drift snapshots page documents shortly after it starts (DRIFT_DOC_SNAPSHOT_IDLE); let that settle first
	after0 := r.dev.tree()
	a0 := after0.byPath()
	t.Logf("Drift before the restore: %d live entries, storageUsed %.0f; the snapshot's tree: %d entries, storageUsed %.0f", len(after0.Live), after0.Counters.StorageUsed, len(before.Live), before.Counters.StorageUsed)

	// --- Names: the real fetch from the snapshot, the offer gated by Drift's own /api/suite/info.
	start := time.Now()
	ans, err := h.svc.Names(ctx, "t", r.dest, r.snap)
	if err != nil || !ans.Available || len(ans.Workspaces) != 1 {
		t.Fatalf("names: %v %+v", err, ans)
	}
	t.Logf("NAMES cold: %s, %+v, intoApp %+v", time.Since(start).Round(time.Millisecond), ans.Workspaces, ans.IntoApp)
	if ans.IntoApp == nil || !ans.IntoApp.Available {
		t.Fatalf("the real Drift's info (restore: 1) must offer Back into Drift, got %+v", ans.IntoApp)
	}
	r.su.stripRestore = true
	if old := h.svc.intoAppAnswer(ctx, "drift"); old == nil || old.Available || old.Reason != "Update Drift to use this." {
		t.Errorf("a Drift without restore in its info must not be offered: %+v", old)
	}
	r.su.stripRestore = false
	start = time.Now()
	_, _ = h.svc.Names(ctx, "t", r.dest, r.snap)
	t.Logf("NAMES warm: %s", time.Since(start).Round(time.Microsecond))

	root, _, err := h.svc.ListNames(ctx, "t", r.dest, r.snap, r.ws, "", false)
	if err != nil || len(root) == 0 {
		t.Fatalf("listing: %v %d", err, len(root))
	}
	var rootPaths []string
	for _, e := range root {
		rootPaths = append(rootPaths, e.Path)
	}
	if es, _, _ := h.svc.ListNames(ctx, "t", r.dest, r.snap, r.ws, "Documents/Old stuff", true); len(es) != 1 || es[0].Name != "old notes.txt" {
		t.Errorf("the trash listing of Documents/Old stuff: %+v", es)
	}

	// --- A wrong push key is refused, by Drift, and nothing changes.
	good := r.su.key
	r.su.key = strings.Repeat("0", len(good))
	log, status := r.run(h.svc.StartRestoreIntoApp("t", intoReq(r.dest, r.snap, r.ws, "Copies/dup-a.txt")))
	r.su.key = good
	if !strings.HasPrefix(status, "failed") && !strings.Contains(status, "401") && !strings.Contains(log, "401") {
		t.Errorf("a wrong key was not refused: %s / %s", status, log)
	}
	t.Logf("WRONG KEY: job %s; log %q", status, strings.TrimSpace(log))
	if n := len(r.dev.tree().Live); n != len(after0.Live) {
		t.Errorf("a refused job changed Drift: %d entries, was %d", n, len(after0.Live))
	}
	if st, _ := r.dev.req("POST", "/api/suite/restore/plan", mustJSON(map[string]any{"workspace": r.ws, "rows": []any{}}), "application/json"); st != 401 {
		t.Errorf("a user token on a push route: %d, want 401", st)
	}

	// The contract's body limit: a call of 1000 rows with long paths (over 1 MB) is refused by Drift, which is why Yard cuts batches by size.
	{
		long := strings.Repeat(strings.Repeat("a", 250)+"/", 15)
		var rows []map[string]any
		for i := 0; i < 1000; i++ {
			h := fmt.Sprintf("%064x", i+1)
			rows = append(rows, map[string]any{"state": "live", "kind": "file", "path": long + fmt.Sprint(i) + ".txt", "blob": "blobs/" + h[:2] + "/" + h, "size": 1, "modified": "2026-12-08T10:48:13Z"})
		}
		body := mustJSON(map[string]any{"workspace": r.ws, "rows": rows})
		req, _ := http.NewRequest("POST", r.dev.base+"/api/suite/restore/plan", bytes.NewReader(body))
		req.Header.Set("Authorization", "Suite "+r.su.key)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		t.Logf("DRIFT body limit: a %d-byte plan call answers %d", len(body), res.StatusCode)
		if len(body) > 1<<20 && res.StatusCode != 400 {
			t.Errorf("a body over 1 MB answered %d, the contract says 400", res.StatusCode)
		}
	}

	// --- Run 1: chosen files and a folder.
	// Files Drift still holds the bytes of: dup-a (its twin dup-b is there) and the old content of "will change" (a version).
	dupSHA := bp["Copies/dup-a.txt"].SHA
	oldChange := bp["Documents/Taxes/will change.txt"].SHA
	var wantPuts []string
	for p, row := range bp {
		if row.Type == "file" && strings.HasPrefix(p, "Projects/2024/") {
			wantPuts = append(wantPuts, row.SHA)
		}
	}
	sort.Strings(wantPuts)
	r.su.takePuts()
	start = time.Now()
	log1, st1 := r.run(h.svc.StartRestoreIntoApp("t", intoReq(r.dest, r.snap, r.ws, "Projects/2024", "Copies/dup-a.txt", "Documents/Taxes/will change.txt", "Documents/Taxes/A page.dpage")))
	t.Logf("INTO-APP run 1 (a folder of %d files, a file whose bytes Drift holds, the changed file, a page): %s, %s\n%s", len(wantPuts), time.Since(start).Round(time.Millisecond), st1, log1)
	var gotPuts []string
	for _, b := range r.su.takePuts() {
		gotPuts = append(gotPuts, path.Base(b))
	}
	sort.Strings(gotPuts)
	if fmt.Sprint(gotPuts) != fmt.Sprint(wantPuts) {
		t.Errorf("blobs sent: got %d, want %d (only files Drift lost; dup-a %s and the old content of 'will change' %s are held)", len(gotPuts), len(wantPuts), dupSHA[:8], oldChange[:8])
	}
	for _, g := range gotPuts {
		if g == dupSHA || g == oldChange {
			t.Errorf("sent bytes Drift already held: %s", g)
		}
	}
	if !strings.Contains(st1, "succeeded") {
		t.Errorf("run 1 status %s", st1)
	}
	for _, want := range []string{"“will change (2).txt”", "Left out 1 page or task list. It comes back when you restore all of Drift."} {
		if !strings.Contains(log1, want) {
			t.Errorf("run 1 log lacks %q", want)
		}
	}
	a1 := r.dev.tree()
	m1 := a1.byPath()
	if row, got := bp["Projects/2024/Reports/big-20MB.bin"], m1["Projects/2024/Reports/big-20MB.bin"]; got.Updated == row.Updated {
		t.Logf("a restored file keeps its modified date in Drift: %s", got.Updated)
	} else {
		t.Logf("MODIFIED DATE: a restored plain file is a new item in Drift, modified %s (it was %s): the date is kept only as the capture date of photos and videos", got.Updated, row.Updated)
	}
	for p, row := range bp {
		if strings.HasPrefix(p, "Projects/2024/") && row.Type == "file" {
			if got, ok := m1[p]; !ok || got.SHA != row.SHA {
				t.Errorf("after run 1 %s: %+v, want sha %s", p, got, row.SHA)
			}
		}
	}
	if got := m1["Copies/dup-a.txt"]; got.SHA != dupSHA {
		t.Errorf("dup-a not back: %+v", got)
	}
	if got := m1["Documents/Taxes/will change (2).txt"]; got.SHA != oldChange {
		t.Errorf("will change (2).txt: %+v, want sha %s", got, oldChange)
	}
	if got := m1["Documents/Taxes/will change.txt"]; got.SHA != a0["Documents/Taxes/will change.txt"].SHA || got.ID != a0["Documents/Taxes/will change.txt"].ID {
		t.Errorf("the current file was touched: %+v", got)
	}

	// --- The trash: chosen from the trash listing.
	r.su.takePuts()
	logT, stT := r.run(h.svc.StartRestoreIntoApp("t", IntoAppRequest{Destination: r.dest, Snapshot: r.snap, Workspace: r.ws, Paths: []string{"Documents/Old stuff/old notes.txt"}, Trash: true}))
	t.Logf("INTO-APP trash run: %s\n%s", stT, logT)
	mT := r.dev.tree().byPath()
	if got, ok := mT["Documents/Old stuff/old notes.txt"]; !ok || got.Size != 37 {
		t.Errorf("the trashed file did not come back: %+v", got)
	}

	// --- Run 2: everything at the top of the workspace. All that is left of the deletions comes back; the rest is "already there".
	start = time.Now()
	log2, st2 := r.run(h.svc.StartRestoreIntoApp("t", intoReq(r.dest, r.snap, r.ws, rootPaths...)))
	t.Logf("INTO-APP run 2 (everything): %s, %s\n%s", time.Since(start).Round(time.Millisecond), st2, log2)
	puts2 := r.su.takePuts()
	a2 := r.dev.tree()
	m2 := a2.byPath()

	// Every file of the snapshot's tree is in Drift at its path with identical bytes; the changed file is the only difference.
	var missing, wrong []string
	for p, row := range bp {
		got, ok := m2[p]
		switch {
		case p == "Documents/Taxes/will change.txt":
			if got.SHA != a0[p].SHA {
				wrong = append(wrong, p+" (current content replaced)")
			}
		case !ok:
			missing = append(missing, p)
		case row.Type == "file" && got.SHA != row.SHA:
			wrong = append(wrong, p)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("not back in Drift: %d, e.g. %q", len(missing), missing[:min(5, len(missing))])
	}
	if len(wrong) > 0 {
		t.Errorf("wrong bytes: %q", wrong)
	}
	// The snapshot's tree, plus the "(2)" copy and the file that was in the trash at backup time (restored from the trash listing).
	if len(a2.Live) != len(before.Live)+2 {
		t.Errorf("entries after: %d, want %d", len(a2.Live), len(before.Live)+2)
	}
	// Untouched files were not recreated: same item ids as before the restore.
	recreated := 0
	for p, row := range a0 {
		if row.Type == "file" || row.Type == "dir" {
			if got := m2[p]; got.ID != row.ID {
				recreated++
				t.Errorf("%s was recreated (id %s -> %s)", p, row.ID, got.ID)
			}
		}
	}
	// Names are not duplicated: no "(2)" except the one.
	for p := range m2 {
		if strings.Contains(path.Base(p), " (2)") && p != "Documents/Taxes/will change (2).txt" {
			t.Errorf("a duplicate appeared: %s", p)
		}
	}
	// Counters: Drift counts a stored file once per workspace, so the counter grows by exactly the bytes Yard sent. The "(2)" copy and the
	// file restored from the trash add nothing: Drift still holds those bytes (as the older version, and in its trash).
	sent := map[string]bool{}
	var sentBytes float64
	for _, b := range append(append([]string{}, gotPuts...), func() []string {
		var o []string
		for _, p := range puts2 {
			o = append(o, path.Base(p))
		}
		return o
	}()...) {
		if !sent[b] {
			sent[b] = true
			for _, row := range bp {
				if row.SHA == b {
					sentBytes += float64(row.Size)
					break
				}
			}
		}
	}
	if got, want := a2.Counters.StorageUsed-after0.Counters.StorageUsed, sentBytes; got != want {
		t.Errorf("storageUsed grew by %.0f, the bytes sent are %.0f", got, want)
	}
	t.Logf("COUNTERS: storageUsed snapshot's Drift %.0f, now %.0f (the difference %.0f is the new version of \"will change\" (25) and page-document snapshots Drift took itself)", before.Counters.StorageUsed, a2.Counters.StorageUsed, a2.Counters.StorageUsed-before.Counters.StorageUsed)
	// Folder sizes: the sum of the files below; the folders above "will change" gained its "(2)" copy and lost 2 bytes.
	for p, row := range bp {
		if row.Type != "dir" {
			continue
		}
		want := folderSize(before, p)
		if p == "Documents" || p == "Documents/Taxes" {
			want += int64(len("changed after the backup\n")) // the file's size now (25) is counted, the old one (27) is back as "(2)"
		}
		if p == "Documents" || p == "Documents/Old stuff" {
			want += 37 // the trashed file, restored from the trash listing
		}
		if got := m2[p].Size; got != want {
			t.Errorf("folder %s: size %d, want %d", p, got, want)
		}
	}
	// Idempotent: again, nothing is restored, nothing is sent.
	r.su.takePuts()
	log3, st3 := r.run(h.svc.StartRestoreIntoApp("t", intoReq(r.dest, r.snap, r.ws, rootPaths...)))
	puts3 := r.su.takePuts()
	a3 := r.dev.tree()
	t.Logf("INTO-APP run 3 (again): %s\n%s", st3, log3)
	if len(a3.Live) != len(a2.Live) || a3.Counters != a2.Counters || len(puts2) < 0 || len(puts3) != 0 {
		t.Errorf("a second run changed things: %d entries (was %d), counters %+v (was %+v), %d blobs sent", len(a3.Live), len(a2.Live), a3.Counters, a2.Counters, len(puts3))
	}
	if n := restored(log3); n != 0 {
		t.Errorf("run 3 restored %d files", n)
	}
	t.Logf("SUMMARY: PUTs run 1 %d, run 2 %d, run 3 %d; drift calls %v; statuses %v", len(gotPuts), len(puts2), len(puts3), r.su.calls, r.su.status)

	// --- Restore to a folder by name, from the same snapshot: the tree equals what Drift showed before the deletions.
	target := "/mnt/restored"
	start = time.Now()
	logF, stF := r.run(h.svc.StartRestoreNames("t", restoreNamesReq(r.dest, r.snap, r.ws, target, rootPaths...)))
	t.Logf("RESTORE TO FOLDER: %s, %s\n%s", time.Since(start).Round(time.Millisecond), stF, logF)
	outDir := filepath.Join(r.outDir, target)
	var treeBad []string
	n := 0
	for p, row := range bp {
		if row.Type == "page" || row.Type == "tasks" || row.Type == "whiteboard" || row.Type == "base" {
			continue // content lives in the database, not in the index's files
		}
		if row.Type == "dir" && onlyNatives(before, p) {
			continue // a folder that holds only pages has nothing to write (a page folder is one page)
		}
		full := filepath.Join(outDir, filepath.FromSlash(p))
		st, err := os.Stat(full)
		if err != nil {
			treeBad = append(treeBad, p+": "+err.Error())
			continue
		}
		n++
		if row.Type == "dir" {
			if !st.IsDir() {
				treeBad = append(treeBad, p+": not a folder")
			}
			continue
		}
		hs := sha256.New()
		if f, ferr := os.Open(full); ferr == nil {
			_, _ = io.Copy(hs, f) // streamed: a multi-GB file must not be held in memory
			f.Close()
		}
		if hex.EncodeToString(hs.Sum(nil)) != row.SHA {
			treeBad = append(treeBad, p+": bytes differ")
		}
		// Modified time: the index holds whole seconds of what Drift called updated.
		want, perr := time.Parse("2006-01-02 15:04:05.000Z", row.Updated)
		if perr == nil && !st.ModTime().UTC().Truncate(time.Second).Equal(want.UTC().Truncate(time.Second)) {
			treeBad = append(treeBad, fmt.Sprintf("%s: modified %s, want %s", p, st.ModTime().UTC(), want.UTC()))
		}
	}
	sort.Strings(treeBad)
	if len(treeBad) > 0 {
		t.Errorf("restore to a folder differs from the snapshot's tree in %d entries, e.g. %q", len(treeBad), treeBad[:min(5, len(treeBad))])
	}
	t.Logf("RESTORE TO FOLDER compared %d entries (names, folders, bytes, modified times) with what Drift showed before the deletions", n)

	// Drift's peak memory, when its pid is known.
	if pid := os.Getenv("YARD_REAL_DRIFT_PID"); pid != "" {
		if b, err := os.ReadFile("/proc/" + pid + "/status"); err == nil {
			for _, l := range strings.Split(string(b), "\n") {
				if strings.HasPrefix(l, "VmHWM") || strings.HasPrefix(l, "VmRSS") {
					t.Logf("DRIFT %s", l)
				}
			}
		}
	}
}

// folderSize is the sum of the sizes of everything (files and pages) below a folder in a tree.
func folderSize(tr driftTree, dir string) int64 {
	var n int64
	for _, r := range tr.Live {
		if r.Type != "dir" && strings.HasPrefix(r.Path, dir+"/") {
			n += r.Size
		}
	}
	return n
}

// onlyNatives reports whether a folder holds no file and no folder but pages, task lists and the like, below it.
func onlyNatives(tr driftTree, dir string) bool {
	n := 0
	for _, r := range tr.Live {
		if strings.HasPrefix(r.Path, dir+"/") {
			if r.Type == "file" {
				return false
			}
			n++
		}
	}
	return n > 0
}
