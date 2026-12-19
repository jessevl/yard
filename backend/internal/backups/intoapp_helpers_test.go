// @file intoapp_helpers_test.go
// @description A fake app that implements the restore contract over real HTTP (push key checked, plan, blob streamed, apply), and the setup around it for the "Back into <app>" tests.
package backups

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"testing"

	"yard/internal/docker"
)

const testPushKey = "feedface"

// fakeApp is the app side of the contract, with knobs for what it answers.
type fakeApp struct {
	t   *testing.T
	srv *httptest.Server
	mu  sync.Mutex
	// What it answers.
	restore int  // "restore" in /api/suite/info
	gone    bool // every route answers 404 for the workspace
	// have are the blobs it already holds; a row whose blob is in it needs nothing sent.
	have map[string]bool
	// fate decides one row's plan answer (fate, as, reason); nil restores every row under its own name.
	fate func(r appRow) (string, string, string)
	// result decides one row's apply answer; nil restores under the plan's name.
	result func(r appRow, as string) (string, string, string)
	// put overrides the status of a blob PUT.
	put func(blob string) int
	// planHook is called at the start of every plan call.
	planHook func(ctx context.Context)
	// Seen.
	plans, applies [][]appRow
	blobs          map[string][]byte
	badAuth        int
	order          []string
}

func newFakeApp(t *testing.T) *fakeApp {
	a := &fakeApp{t: t, restore: 1, have: map[string]bool{}, blobs: map[string][]byte{}}
	a.srv = httptest.NewServer(http.HandlerFunc(a.serve))
	t.Cleanup(a.srv.Close)
	return a
}

func (a *fakeApp) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/suite/info" && r.Header.Get("Authorization") != "Suite "+testPushKey {
		a.mu.Lock()
		a.badAuth++
		a.mu.Unlock()
		http.Error(w, `{"message":"Missing or invalid suite key."}`, http.StatusUnauthorized)
		return
	}
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	switch {
	case r.URL.Path == "/api/suite/info":
		reply(200, map[string]any{"name": "Drift", "restore": a.restore})
	case r.URL.Path == "/api/suite/restore/plan" || r.URL.Path == "/api/suite/restore/apply":
		var in struct {
			Workspace string   `json:"workspace"`
			Rows      []appRow `json:"rows"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Rows) > 1000 {
			reply(400, map[string]any{"message": "At most 1000 rows per call."})
			return
		}
		if a.gone {
			reply(404, map[string]any{"message": "This workspace is no longer in Drift. Copy the files to a folder instead."})
			return
		}
		plan := strings.HasSuffix(r.URL.Path, "/plan")
		a.mu.Lock()
		if plan {
			a.plans = append(a.plans, in.Rows)
			a.order = append(a.order, "plan")
		} else {
			a.applies = append(a.applies, in.Rows)
			a.order = append(a.order, "apply")
		}
		a.mu.Unlock()
		if plan && a.planHook != nil {
			a.planHook(r.Context())
		}
		rows := make([]map[string]any, len(in.Rows))
		for i, row := range in.Rows {
			fate, as, reason := "restore", row.Path, ""
			if a.fate != nil {
				fate, as, reason = a.fate(row)
			}
			if plan {
				m := map[string]any{"fate": fate, "need": fate == "restore" && !a.hasBlob(row.Blob)}
				if as != "" {
					m["as"] = as
				}
				if reason != "" {
					m["reason"] = reason
				}
				rows[i] = m
				continue
			}
			res, ras, rreason := map[string]string{"restore": "restored", "same": "same", "refused": "refused"}[fate], as, reason
			if a.result != nil {
				res, ras, rreason = a.result(row, as)
			}
			m := map[string]any{"result": res}
			if ras != "" {
				m["as"] = ras
			}
			if rreason != "" {
				m["reason"] = rreason
			}
			rows[i] = m
		}
		reply(200, map[string]any{"rows": rows})
	case r.URL.Path == "/api/suite/restore/blob" && r.Method == http.MethodPut:
		blob := r.URL.Query().Get("blob")
		b, err := io.ReadAll(r.Body)
		if err != nil { // the sender cut the stream short: nothing is kept
			reply(400, map[string]any{"message": "The upload was cut short."})
			return
		}
		a.mu.Lock()
		a.order = append(a.order, "blob")
		a.mu.Unlock()
		if a.put != nil {
			if st := a.put(blob); st != 200 {
				reply(st, map[string]any{"message": "no"})
				return
			}
		}
		a.mu.Lock()
		a.blobs[blob] = b
		a.have[blob] = true
		a.mu.Unlock()
		reply(200, map[string]any{"ok": true})
	default:
		http.NotFound(w, r)
	}
}

func (a *fakeApp) hasBlob(b string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.have[b]
}

// suiteVia is a SuiteApps that reaches the fake app over HTTP the way suite.Service.Do does.
type suiteVia struct {
	app   *fakeApp
	known string
	// bundled is what the bundled file of the app carries.
	bundled map[string]string
}

func (s suiteVia) Managed(slug string) (string, bool) { return "Drift", slug == s.known }

func (s suiteVia) BundledLabel(slug, label string) string { return s.bundled[label] }

func (s suiteVia) Do(ctx context.Context, slug, method, target string, body io.Reader, size int64, limit int64) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, s.app.srv.URL+target, body)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.ContentLength = size
	}
	req.Header.Set("Authorization", "Suite "+testPushKey)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, limit))
	return res.StatusCode, raw, nil
}

// withApp sets up the indexed app "drift" with the restore label, the fake app behind it and a snapshot.
func (h *harness) withApp(indexes map[string][]byte) (*fakeApp, string, string) {
	h.t.Helper()
	h.addIndexedApp("/app/pb_data/storage/index")
	h.eng.containers[len(h.eng.containers)-1].Labels[LabelRestore] = "/api/suite/restore"
	app := newFakeApp(h.t)
	h.svc.o.Suite = suiteVia{app: app, known: "drift"}
	dest, snap := h.indexedSnapshot(indexes)
	return app, dest, snap
}

func intoReq(dest, snap, ws string, paths ...string) IntoAppRequest {
	return IntoAppRequest{Destination: dest, Snapshot: snap, Workspace: ws, Paths: paths}
}

func (a *fakeApp) sentPaths(call [][]appRow, i int) []string {
	var out []string
	for _, r := range call[i] {
		out = append(out, r.Path)
	}
	return out
}

var _ = path.Base
var _ = docker.LabelProject

// wrongCount answers a plan with one row too few.
type wrongCount struct{ a *fakeApp }

func (w wrongCount) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/suite/info" {
		w.a.serve(rw, r)
		return
	}
	rw.Header().Set("Content-Type", "application/json")
	_, _ = rw.Write([]byte(`{"rows":[]}`))
}
