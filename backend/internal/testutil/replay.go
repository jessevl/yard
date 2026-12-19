// @file replay.go
// @description Test helper for the media stack: a replay server that answers from the recorded exchanges of the real apps (testdata/media/<app>/NN-*.json), and an environment that points the recipes at it. A replay keeps a queue per method and path: the first call gets the first recorded answer, the next call the next one, and the last one repeats. So a first run sees the app as it was before Yard and a second run sees it as Yard left it, which is exactly what idempotence has to be proved against. A call that was never recorded is answered 501 and listed in Unexpected.
package testutil

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
)

type recordedExchange struct {
	Request struct {
		Method string `json:"method"`
		Path   string `json:"path"`
		Body   any    `json:"body"`
	} `json:"request"`
	Response struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    any               `json:"body"`
	} `json:"response"`
}

// Call is one request a replay got.
type Call struct {
	Method, Path string
	Body         string
	Header       http.Header
}

// Replay serves recorded exchanges.
type Replay struct {
	*httptest.Server
	mu         sync.Mutex
	queues     map[string][]recordedExchange
	pos        map[string]int
	subst      map[string]string
	Calls      []Call
	Unexpected []string
	// headerCheck, when set, is run for every request: a non-empty answer makes the replay answer 401.
	HeaderCheck func(h http.Header) string
}

func normKey(method, rawPath string) string {
	u, err := url.Parse(rawPath)
	if err != nil {
		return method + " " + rawPath
	}
	q := u.Query()
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		for _, v := range q[k] {
			parts = append(parts, k+"="+v)
		}
	}
	return method + " " + u.Path + "?" + strings.Join(parts, "&")
}

func (r *Replay) sub(s string) string {
	for k, v := range r.subst {
		s = strings.ReplaceAll(s, "<"+k+">", v)
	}
	return s
}

// NewReplay loads testdata/media/<app> and serves it. subst maps a placeholder name (SONARR_API_KEY) to the value the test uses.
// NewReplay loads <dir>/<app> and serves it.
func NewReplay(t *testing.T, dir, app string, subst map[string]string, skip ...string) *Replay {
	t.Helper()
	r := &Replay{queues: map[string][]recordedExchange{}, pos: map[string]int{}, subst: subst}
	files, err := filepath.Glob(filepath.Join(dir, app, "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures for %s", app)
	}
	sort.Strings(files)
	for _, f := range files {
		if slices.ContainsFunc(skip, func(p string) bool { return strings.HasPrefix(filepath.Base(f), p) }) {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		raw = []byte(r.sub(string(raw)))
		var ex recordedExchange
		if err := json.Unmarshal(raw, &ex); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		k := normKey(ex.Request.Method, ex.Request.Path)
		r.queues[k] = append(r.queues[k], ex)
	}
	r.Server = httptest.NewServer(http.HandlerFunc(r.serve))
	t.Cleanup(r.Close)
	return r
}

func (r *Replay) serve(w http.ResponseWriter, req *http.Request) {
	body, _ := io.ReadAll(req.Body)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Calls = append(r.Calls, Call{Method: req.Method, Path: req.URL.RequestURI(), Body: string(body), Header: req.Header.Clone()})
	if r.HeaderCheck != nil && req.URL.Path != "/ping" && req.URL.Path != "/api/system/ping" {
		if msg := r.HeaderCheck(req.Header); msg != "" {
			r.Unexpected = append(r.Unexpected, "auth: "+msg+" on "+req.Method+" "+req.URL.RequestURI())
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
	}
	k := normKey(req.Method, req.URL.RequestURI())
	q := r.queues[k]
	if len(q) == 0 {
		r.Unexpected = append(r.Unexpected, req.Method+" "+req.URL.RequestURI())
		w.WriteHeader(http.StatusNotImplemented)
		return
	}
	i := r.pos[k]
	if i >= len(q) {
		i = len(q) - 1
	} else {
		r.pos[k]++
	}
	ex := q[i]
	for h, v := range ex.Response.Headers {
		w.Header().Add(h, v)
	}
	switch b := ex.Response.Body.(type) {
	case nil:
		w.WriteHeader(ex.Response.Status)
	case string:
		w.WriteHeader(ex.Response.Status)
		_, _ = io.WriteString(w, b)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(ex.Response.Status)
		_ = json.NewEncoder(w).Encode(b)
	}
}

func (r *Replay) Reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Calls = nil
}

func (r *Replay) CallsTo(method, pathPrefix string) []Call {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Call
	for _, c := range r.Calls {
		if c.Method == method && strings.HasPrefix(c.Path, pathPrefix) {
			out = append(out, c)
		}
	}
	return out
}

func (r *Replay) NoUnexpected(t *testing.T) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.Unexpected) > 0 {
		t.Errorf("calls that were never recorded: %v", r.Unexpected)
	}
}
