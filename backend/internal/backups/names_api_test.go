// @file names_api_test.go
// @description Tests of the names endpoints (admin only, answers, headers, audit) and of the bounded cache of indexes.
package backups

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNamesEndpoints(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	admin := h.admin()
	base := "/api/yard/backups/destinations/" + dest + "/restore-points/" + snap + "/names"

	res := h.call("GET", base, admin, "")
	var ans NamesAnswer
	decode(t, res.Body.Bytes(), &ans)
	if res.Code != http.StatusOK || !ans.Available || len(ans.Workspaces) != 2 {
		t.Fatalf("names %d %s", res.Code, res.Body)
	}
	res = h.call("GET", base+"/list?workspace=ash2684wmhzmo6v&dir="+url.QueryEscape("Docs"), admin, "")
	var list struct {
		Entries   []NameEntry `json:"entries"`
		Total     int         `json:"total"`
		Truncated bool        `json:"truncated"`
	}
	decode(t, res.Body.Bytes(), &list)
	if res.Code != http.StatusOK || len(list.Entries) != 4 || list.Truncated || list.Entries[0].Name != "Tax returns" {
		t.Fatalf("list %d %s", res.Code, res.Body)
	}
	res = h.call("GET", base+"/list?workspace=ash2684wmhzmo6v&trash=1", admin, "")
	if !strings.Contains(res.Body.String(), `"Docs"`) {
		t.Errorf("trash list: %s", res.Body)
	}
	if res := h.call("GET", base+"/list?workspace=nope", admin, ""); res.Code != http.StatusNotFound {
		t.Errorf("unknown workspace = %d", res.Code)
	}
	if res := h.call("GET", base+"/list?workspace=ash2684wmhzmo6v&dir=..%2Fetc", admin, ""); res.Code != http.StatusBadRequest {
		t.Errorf("dir that climbs = %d", res.Code)
	}

	// A download carries the real name, encoded; it is audited.
	res = h.call("GET", base+"/download?workspace=ash2684wmhzmo6v&path="+url.QueryEscape("Docs/Café menu.txt"), admin, "")
	if res.Code != http.StatusOK || !strings.Contains(res.Header().Get("Content-Disposition"), "filename*=UTF-8''Caf%C3%A9%20menu.txt") || !strings.HasPrefix(res.Body.String(), "bytes of blobs/f4/") {
		t.Fatalf("download %d %q %q", res.Code, res.Header().Get("Content-Disposition"), res.Body)
	}
	res = h.call("GET", base+"/download?workspace=ash2684wmhzmo6v&path=Docs", admin, "")
	if res.Code != http.StatusOK || res.Header().Get("Content-Type") != "application/zip" || !strings.Contains(res.Header().Get("Content-Disposition"), "Docs.zip") {
		t.Errorf("zip %d %q", res.Code, res.Header())
	}
	if res := h.call("GET", base+"/download?workspace=ash2684wmhzmo6v&path=Docs%2Fnothing", admin, ""); res.Code != http.StatusNotFound {
		t.Errorf("missing file = %d", res.Code)
	}
	var found bool
	recs, _ := h.app.FindAllRecords("audit")
	for _, r := range recs {
		if r.GetString("action") == "backups.download" && strings.Contains(r.GetString("target"), "Café") {
			found = true
		}
	}
	if !found {
		t.Error("the download was not audited")
	}
}

func TestContentDispositionEncodesRealNames(t *testing.T) {
	for name, want := range map[string]string{
		"plain.txt":          `attachment; filename=plain.txt`,
		"with space.x":       `attachment; filename="with space.x"`,
		"Café.txt":           `filename*=UTF-8''Caf%C3%A9.txt`,
		"a\r\nb: c.txt":      `a__b: c.txt`,
		`q"uote.txt`:         `filename="q\"uote.txt"`,
		"Übersicht 2024.pdf": `filename="_bersicht 2024.pdf"; filename*=UTF-8''%C3%9Cbersicht%202024.pdf`,
		"写真.jpg":             `filename="__.jpg"; filename*=UTF-8''%E5%86%99%E7%9C%9F.jpg`,
		`a "q"; é;.txt`:      `filename="a _q__ __.txt"; filename*=UTF-8''a%20%22q%22%3B%20%C3%A9%3B.txt`,
		"a;b.txt":            `filename="a;b.txt"`,
	} {
		if got := contentDisposition(name); !strings.Contains(got, want) || strings.ContainsAny(got, "\r\n") {
			t.Errorf("%q -> %q, want %q", name, got, want)
		}
	}
}

func TestCacheEvictsTheOldestWhenOverItsBounds(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	c := &nameCache{dir: dir, maxBytes: 250, maxAge: 10 * 24 * time.Hour, now: func() time.Time { return now }}
	mk := func(dest, snap string, size int, age time.Duration) string {
		d := filepath.Join(dir, dest, snap)
		_ = os.MkdirAll(d, 0o700)
		_ = os.WriteFile(filepath.Join(d, "a.tsv"), make([]byte, size), 0o600)
		meta := filepath.Join(d, metaFile)
		_ = os.WriteFile(meta, []byte(`{"workspaces":[]}`), 0o600)
		at := now.Add(-age)
		_ = os.Chtimes(meta, at, at)
		_ = os.Chtimes(filepath.Join(d, "a.tsv"), at, at)
		return d
	}
	oldest := mk("d1", "aaaaaaaa", 100, 5*time.Hour)
	middle := mk("d1", "bbbbbbbb", 100, 3*time.Hour)
	newest := mk("d2", "cccccccc", 100, time.Hour)
	expired := mk("d2", "dddddddd", 1, 11*24*time.Hour)
	stale := filepath.Join(dir, "d1", ".stage-old")
	_ = os.MkdirAll(stale, 0o700)
	_ = os.WriteFile(filepath.Join(stale, "x"), []byte("x"), 0o600)
	at := now.Add(-2 * time.Hour)
	_ = os.Chtimes(filepath.Join(stale, "x"), at, at)

	c.evict(newest)
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if exists(expired) || exists(oldest) || exists(stale) || !exists(middle) || !exists(newest) {
		t.Fatalf("expired %v oldest %v stale %v middle %v newest %v", exists(expired), exists(oldest), exists(stale), exists(middle), exists(newest))
	}
	// The entry just written is never the one evicted, even when it alone is over the bound.
	c.maxBytes = 10
	c.evict(newest)
	if !exists(newest) || exists(middle) {
		t.Errorf("keep: newest %v middle %v", exists(newest), exists(middle))
	}
	// A read refreshes the age.
	if _, ok := c.get("d2", "cccccccc"); !ok {
		t.Fatal("not cached")
	}
	st, _ := os.Stat(filepath.Join(newest, metaFile))
	if !st.ModTime().Equal(now) && st.ModTime().Before(now.Add(-time.Second)) {
		t.Errorf("age not refreshed: %v", st.ModTime())
	}
	if _, err := c.snapDir("../x", "abcdef12"); err == nil {
		t.Error("a destination id with dots made a cache path")
	}
	if _, err := c.snapDir("d1", "../../etc"); err == nil {
		t.Error("a snapshot id with dots made a cache path")
	}
}

func TestIndexStoredBeyondTheBoundsFillsAndEvictsThroughTheService(t *testing.T) {
	h := newHarness(t)
	h.addIndexedApp("/app/pb_data/storage/index")
	dest, snap := h.indexedSnapshot(driftIndexes(t))
	h.svc.cacheMax = 1 // everything is over the bound, the entry just written still stays
	if _, err := h.svc.Names(context.Background(), "t", dest, snap); err != nil {
		t.Fatal(err)
	}
	before := len(h.local.Calls())
	if _, err := h.svc.Names(context.Background(), "t", dest, snap); err != nil || len(h.local.Calls()) != before {
		t.Errorf("the entry just written was evicted: %v", err)
	}
}

func asInvalid(err error, target **Invalid) bool {
	for err != nil {
		if inv, ok := err.(*Invalid); ok {
			*target = inv
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}
