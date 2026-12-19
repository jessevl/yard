// @file main.go
// @description A helper for the real-Drift restore test (realdrift_test.go): it signs in to a real, managed Drift the way Yard's gate does (a token signed by Frameer's suitetoken, as Yard signs it, under the sign-in key derived from the same secret), fills a workspace with real content through Drift's own API, changes it after a backup, and dumps what Drift shows (paths, sizes, SHA-256 of the bytes, modified times, workspace counters) as JSON. Not part of `go build ./...` (it lives in testdata); run it with `go run ./internal/backups/testdata/realdrift <step> ...`.
// Used by: realdrift_test.go; no production code.
//
// Recipe (all under one scratch folder S, ports of your own): build Drift (`go build ./cmd/drift` in its repo) and take restic of the version
// Yard pins (Dockerfile RESTIC_VERSION, checksum there). Make a 64-hex secret. Start `drift serve --http=127.0.0.1:P --dir=S/box/mnt/data1/apps/drift/data`
// with DRIFT_YARD_URL (any URL), DRIFT_SUITE_SECRET, DRIFT_ADMIN_EMAIL/PASSWORD and DRIFT_DOC_SNAPSHOT_IDLE=1s. Then:
//
//	go run ./internal/backups/testdata/realdrift http://127.0.0.1:P populate          # content through Drift's API
//	(stop Drift with SIGTERM: it writes the index; `restic init` a repository at S/box/mnt/b and `restic backup --tag app:drift S/box/mnt/data1/apps/drift/data`)
//	(start Drift again)  go run ./internal/backups/testdata/realdrift http://127.0.0.1:P dump S/before.json
//	go run ./internal/backups/testdata/realdrift http://127.0.0.1:P mutate            # deletions and one changed file
//	(stop Drift, delete the unreferenced blob rows and files as its nightly collector would after 24 hours, start Drift, wait a minute)
//
// then run TestRealDrift (variables in its header). The test is not repeatable on the same Drift state: restore it from a copy first.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/jessevl/frameer/go/suitetoken"
)

type client struct {
	base, token, ws string
	http            *http.Client
}

func die(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		os.Exit(1)
	}
}

func (c *client) do(method, p string, body io.Reader, ctype string, out any) (int, []byte) {
	req, err := http.NewRequest(method, c.base+p, body)
	die(err)
	if c.token != "" {
		req.Header.Set("Authorization", c.token)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	res, err := c.http.Do(req)
	die(err)
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if out != nil && res.StatusCode < 300 {
		die(json.Unmarshal(raw, out))
	}
	return res.StatusCode, raw
}

func (c *client) js(method, p string, in, out any) {
	b, _ := json.Marshal(in)
	st, raw := c.do(method, p, bytes.NewReader(b), "application/json", out)
	if st >= 300 {
		die(fmt.Errorf("%s %s: %d %s", method, p, st, raw))
	}
}

// signIn mints the token Yard would and posts it.
func signIn(base, secret string) *client {
	keys, err := suitetoken.Derive(secret)
	key := keys.Signin
	die(err)
	now := time.Now().Unix()
	tok, err := suitetoken.Sign(suitetoken.Claims{Iss: os.Getenv("DRIFT_YARD_URL"), Aud: "drift", Sub: "e2e-person", Iat: now, Exp: now + 120, Nonce: "n1", Jti: fmt.Sprint(now, rand.Int()), Name: "E2E Person", Email: "owner@example.test", Role: "owner"}, key)
	die(err)
	c := &client{base: base, http: &http.Client{Timeout: 5 * time.Minute}}
	var ans struct {
		Token string `json:"token"`
	}
	c.js("POST", "/api/suite/signin", map[string]string{"idToken": tok, "nonce": "n1"}, &ans)
	c.token = ans.Token
	var ws struct {
		Items []struct {
			ID         string `json:"id"`
			IsPersonal bool   `json:"isPersonal"`
		} `json:"items"`
	}
	c.do("GET", "/api/collections/workspaces/records?filter="+url.QueryEscape("isPersonal=true"), nil, "", &ws)
	if len(ws.Items) == 0 {
		die(fmt.Errorf("no personal workspace"))
	}
	c.ws = ws.Items[0].ID
	return c
}

func (c *client) folders(paths ...string) map[string]string {
	var out struct {
		Folders map[string]string `json:"folders"`
	}
	c.js("POST", "/api/folders/ensure", map[string]any{"workspace": c.ws, "parent": "", "paths": paths}, &out)
	return out.Folders
}

type file struct {
	dir, name string
	data      []byte
}

// batch uploads files (one folder each) with the replace/suffix mode given.
func (c *client) upload(parent, name string, data []byte, conflict string) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("workspace", c.ws)
	_ = w.WriteField("parent", parent)
	_ = w.WriteField("conflict", conflict)
	_ = w.WriteField("modified", fmt.Sprint(time.Date(2024, 3, 2, 10, 14, 9, 0, time.UTC).UnixMilli()))
	fw, err := w.CreateFormFile("file", name)
	die(err)
	_, _ = fw.Write(data)
	die(w.Close())
	var ans struct {
		Results []struct{ Status, Error, Item string } `json:"results"`
	}
	st, raw := c.do("POST", "/api/uploads/batch", &buf, w.FormDataContentType(), &ans)
	if st != 200 || len(ans.Results) != 1 || ans.Results[0].Error != "" {
		die(fmt.Errorf("upload %s: %d %s", name, st, raw))
	}
}

// tus uploads a file of mb megabytes made of a repeated random 4 MB block, in 16 MB PATCH requests.
func (c *client) tus(parent, name string, mb int, r *rand.Rand) {
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	total := int64(mb) << 20
	req, _ := http.NewRequest("POST", c.base+"/api/uploads/", nil)
	req.Header.Set("Authorization", c.token)
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Upload-Length", fmt.Sprint(total))
	req.Header.Set("Upload-Metadata", "workspace "+b64(c.ws)+",parent "+b64(parent)+",name "+b64(name)+",conflict "+b64("suffix"))
	res, err := c.http.Do(req)
	die(err)
	res.Body.Close()
	if res.StatusCode != 201 {
		die(fmt.Errorf("tus create: %d", res.StatusCode))
	}
	loc, err := res.Location()
	die(err)
	block := make([]byte, 4<<20)
	r.Read(block)
	var off int64
	for off < total {
		n := min(int64(16<<20), total-off)
		chunk := make([]byte, n)
		for i := int64(0); i < n; i += int64(len(block)) {
			copy(chunk[i:], block)
		}
		preq, _ := http.NewRequest("PATCH", loc.String(), bytes.NewReader(chunk))
		preq.Header.Set("Authorization", c.token)
		preq.Header.Set("Tus-Resumable", "1.0.0")
		preq.Header.Set("Upload-Offset", fmt.Sprint(off))
		preq.Header.Set("Content-Type", "application/offset+octet-stream")
		pres, err := c.http.Do(preq)
		die(err)
		pb, _ := io.ReadAll(pres.Body)
		pres.Body.Close()
		if pres.StatusCode != 204 {
			die(fmt.Errorf("tus patch at %d: %d %s", off, pres.StatusCode, pb))
		}
		off += n
	}
}

func content(r *rand.Rand, n int, tag string) []byte {
	b := make([]byte, n)
	r.Read(b)
	return append([]byte(tag+"\n"), b...)
}

func textBytes(r *rand.Rand, tag string) []byte {
	var sb strings.Builder
	sb.WriteString(tag + "\n")
	for i := 0; i < 20+r.Intn(60); i++ {
		fmt.Fprintf(&sb, "line %d %x\n", i, r.Int63())
	}
	return []byte(sb.String())
}

type item struct {
	ID, Type, Name, Mime string
	Size                 int64
	Updated, Deleted     string
	Parent               string
}

type row struct {
	Path     string `json:"path"`
	Type     string `json:"type"`
	Size     int64  `json:"size"`
	SHA      string `json:"sha,omitempty"`
	Updated  string `json:"updated"`
	Trashed  bool   `json:"trashed,omitempty"`
	ID       string `json:"-"`
	Versions int    `json:"versions,omitempty"`
}

func (c *client) all(filter string) []item {
	var out []item
	for page := 1; ; page++ {
		var r struct {
			Items      []item `json:"items"`
			TotalPages int    `json:"totalPages"`
		}
		c.do("GET", fmt.Sprintf("/api/collections/items/records?perPage=500&page=%d&filter=%s", page, url.QueryEscape(filter)), nil, "", &r)
		out = append(out, r.Items...)
		if page >= r.TotalPages {
			return out
		}
	}
}

// dump walks the live tree (and the trash) and writes rows with the SHA-256 of every file's bytes.
func (c *client) dump(trash bool) ([]row, map[string]any) {
	filter := fmt.Sprintf("workspace='%s' && deleted=''", c.ws)
	if trash {
		filter = fmt.Sprintf("workspace='%s' && deleted!=''", c.ws)
	}
	items := c.all(filter)
	byID := map[string]item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	var path func(id string) string
	path = func(id string) string {
		it, ok := byID[id]
		if !ok {
			return ""
		}
		if p := path(it.Parent); p != "" {
			return p + "/" + it.Name
		}
		return it.Name
	}
	var rows []row
	for _, it := range items {
		if it.Type == "folder" && !trash {
			rows = append(rows, row{Path: path(it.ID), Type: "dir", Updated: it.Updated})
			continue
		}
		r := row{Path: path(it.ID), Type: it.Type, Size: it.Size, Updated: it.Updated, Trashed: trash, ID: it.ID}
		if it.Type == "file" && !trash {
			req, err := http.NewRequest("GET", c.base+"/api/items/"+it.ID+"/download", nil)
			die(err)
			req.Header.Set("Authorization", c.token)
			res, err := c.http.Do(req)
			die(err)
			if res.StatusCode != 200 {
				die(fmt.Errorf("download %s: %d", r.Path, res.StatusCode))
			}
			h := sha256.New()
			_, err = io.Copy(h, res.Body) // streamed: a multi-GB file must not be held in memory
			res.Body.Close()
			die(err)
			r.SHA = hex.EncodeToString(h.Sum(nil))
		}
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Path < rows[j].Path })
	var ws map[string]any
	c.do("GET", "/api/collections/workspaces/records/"+c.ws, nil, "", &ws)
	return rows, map[string]any{"storageUsed": ws["storageUsed"], "rootCount": ws["rootCount"], "id": c.ws}
}

func (c *client) find(p string) item {
	items := c.all(fmt.Sprintf("workspace='%s' && deleted=''", c.ws))
	byID := map[string]item{}
	for _, it := range items {
		byID[it.ID] = it
	}
	var path func(id string) string
	path = func(id string) string {
		it, ok := byID[id]
		if !ok {
			return ""
		}
		if q := path(it.Parent); q != "" {
			return q + "/" + it.Name
		}
		return it.Name
	}
	for _, it := range items {
		if path(it.ID) == p {
			return it
		}
	}
	die(fmt.Errorf("no item %q", p))
	return item{}
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: realdrift <base url> <step: populate|mutate|dump> [out.json]   (DRIFT_YARD_URL and DRIFT_SUITE_SECRET set)")
		os.Exit(2)
	}
	c := signIn(os.Args[1], os.Getenv("DRIFT_SUITE_SECRET"))
	r := rand.New(rand.NewSource(42))
	switch os.Args[2] {
	case "populate":
		dirs := []string{"Projects/2024/Reports", "Projects/2024/Drafts", "Projects/2025", "Photos & Videos/Trip \"Alps\" 2024/Day 1", "Photos & Videos/Trip \"Alps\" 2024/Day 2",
			"Café ünïcode/日本語 フォルダ", "Documents/Taxes", "Documents/Old stuff", "Copies", "Empty folder", "Notes with spaces/and more spaces"}
		ids := c.folders(dirs...)
		n := 0
		small := func(dir string, count int) {
			for i := 0; i < count; i++ {
				n++
				c.upload(ids[dir], fmt.Sprintf("file %03d.txt", n), textBytes(r, fmt.Sprint("small ", n)), "suffix")
			}
		}
		small("Projects/2024/Reports", 60)
		small("Projects/2024/Drafts", 40)
		small("Projects/2025", 40)
		small("Documents/Taxes", 30)
		small("Notes with spaces/and more spaces", 40)
		small("Photos & Videos/Trip \"Alps\" 2024/Day 1", 40)
		small("Photos & Videos/Trip \"Alps\" 2024/Day 2", 40)
		c.upload(ids["Café ünïcode/日本語 フォルダ"], "Ünïcödé näme – ✓.txt", textBytes(r, "unicode"), "suffix")
		c.upload(ids["Documents/Taxes"], "The \"best\" file; it's 100% [ok].txt", textBytes(r, "quote"), "suffix")
		c.upload(ids["Documents/Taxes"], "name  with   spaces.txt", textBytes(r, "spaces"), "suffix")
		// Larger files.
		c.upload(ids["Photos & Videos/Trip \"Alps\" 2024/Day 1"], "big-5MB.bin", content(r, 5<<20, "big5"), "suffix")
		c.upload(ids["Projects/2024/Reports"], "big-20MB.bin", content(r, 20<<20, "big20"), "suffix")
		// Two names, one content: deleting one leaves the bytes in Drift.
		dup := textBytes(r, "duplicate content")
		c.upload(ids["Copies"], "dup-a.txt", dup, "suffix")
		c.upload(ids["Copies"], "dup-b.txt", dup, "suffix")
		// A file with two versions.
		c.upload(ids["Documents/Taxes"], "versioned.txt", []byte("version one\n"), "suffix")
		c.upload(ids["Documents/Taxes"], "versioned.txt", []byte("version two, the current one\n"), "replace")
		// A file changed later (kept by name).
		c.upload(ids["Documents/Taxes"], "will change.txt", []byte("the content at backup time\n"), "suffix")
		// A file in the trash at backup time.
		c.upload(ids["Documents/Old stuff"], "old notes.txt", []byte("old notes, deleted before the backup\n"), "suffix")
		// A page.
		c.js("POST", "/api/collections/items/records", map[string]any{"workspace": c.ws, "parent": ids["Documents/Taxes"], "name": "A page", "type": "page",
			"doc": map[string]any{"type": "doc", "content": []any{map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": "hello page"}}}}}}, nil)
		c.js("DELETE", "/api/items/"+c.find("Documents/Old stuff/old notes.txt").ID, nil, nil)
		fmt.Println("populated", n, "small files")
	case "bulk":
		// Speed data: 2,000 files of 100 KB in 20 folders, and one big file (size in MB from BIG_MB, default 1024) made of one
		// random 4 MB block repeated, so that restic stores it in a few MB while Drift holds all of it.
		ids := c.folders(func() []string {
			var d []string
			for i := 0; i < 20; i++ {
				d = append(d, fmt.Sprintf("Bulk/d%02d", i))
			}
			return append(d, "Huge")
		}()...)
		for i := 0; i < 20; i++ {
			dir := fmt.Sprintf("Bulk/d%02d", i)
			for k := 0; k < 100; k += 25 {
				var buf bytes.Buffer
				w := multipart.NewWriter(&buf)
				_ = w.WriteField("workspace", c.ws)
				_ = w.WriteField("parent", ids[dir])
				_ = w.WriteField("conflict", "suffix")
				for j := k; j < k+25; j++ {
					fw, _ := w.CreateFormFile("file", fmt.Sprintf("photo %04d.jpg.bin", i*100+j))
					_, _ = fw.Write(content(r, 100<<10, fmt.Sprint("bulk ", i*100+j)))
				}
				die(w.Close())
				if st, raw := c.do("POST", "/api/uploads/batch", &buf, w.FormDataContentType(), nil); st != 200 {
					die(fmt.Errorf("bulk upload: %d %s", st, raw))
				}
			}
		}
		fmt.Println("bulk done")
	case "huge":
		ids := c.folders("Huge")
		mb := 1024
		if v := os.Getenv("BIG_MB"); v != "" {
			fmt.Sscan(v, &mb)
		}
		c.tus(ids["Huge"], "one.bin", mb, r)
		fmt.Println("huge done")
	case "wipebulk":
		for _, p := range []string{"Bulk", "Huge"} {
			it := c.find(p)
			c.js("DELETE", "/api/items/"+it.ID, nil, nil)
			if st, raw := c.do("DELETE", "/api/trash/"+it.ID, nil, "", nil); st >= 300 {
				die(fmt.Errorf("purge %s: %d %s", p, st, raw))
			}
		}
		fmt.Println("wiped")
	case "mutate":
		// Delete some files and a whole folder (and empty their trash, so Drift does not hold the bytes through the trash); change one file.
		kill := func(p string) {
			it := c.find(p)
			st, raw := c.do("DELETE", "/api/items/"+it.ID, nil, "", nil)
			if st >= 300 {
				die(fmt.Errorf("delete %s: %d %s", p, st, raw))
			}
			if st, raw := c.do("DELETE", "/api/trash/"+it.ID, nil, "", nil); st >= 300 {
				die(fmt.Errorf("purge %s: %d %s", p, st, raw))
			}
		}
		for _, p := range strings.Split(os.Getenv("EXTRA_KILL"), "|") { // to repeat the run on a Drift that was restored into before
			if p != "" {
				kill(p)
			}
		}
		kill("Projects/2024")
		kill("Copies/dup-a.txt")
		kill("Documents/Taxes/The \"best\" file; it's 100% [ok].txt")
		kill("Café ünïcode/日本語 フォルダ/Ünïcödé näme – ✓.txt")
		kill("Photos & Videos/Trip \"Alps\" 2024/Day 1/big-5MB.bin")
		kill("Notes with spaces/and more spaces/file 171.txt")
		ids := c.folders("Documents/Taxes")
		c.upload(ids["Documents/Taxes"], "will change.txt", []byte("changed after the backup\n"), "replace")
		fmt.Println("mutated")
	case "dump":
		live, counters := c.dump(false)
		tr, _ := c.dump(true)
		out, _ := json.MarshalIndent(map[string]any{"counters": counters, "live": live, "trash": tr}, "", " ")
		die(os.WriteFile(os.Args[3], out, 0o644))
		fmt.Println("dumped", len(live), "live,", len(tr), "trashed")
	}
}
