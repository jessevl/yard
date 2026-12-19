// @file fakerestic.go
// @description An in-memory restic for the example box (`YARD_HOST=fake`) and for tests: repositories with snapshots, backup, snapshots, ls, forget, check, stats and restore answered in restic's JSON, so the Backups screens can be built and the whole backup flow exercised without a real repository.
// Used by: internal/server (fake wiring), tests in this package.
//
// It is added to hostexec.Fake with Chain, so the same allowlist guard applies. It answers what restic would answer
// for the commands Yard sends and nothing more; unknown subcommands are left unanswered, which fails loudly.
package backups

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"yard/internal/hostexec"
)

type fakeSnap struct {
	ID    string
	Time  time.Time
	Paths []string
	Tags  []string
	Added int64
}

type fakeRepo struct {
	password string
	snaps    []fakeSnap
	// files are the stored files every snapshot of the repository holds, by absolute snapshot path (SeedFiles).
	files map[string][]byte
}

// FakeRestic is a set of in-memory repositories.
type FakeRestic struct {
	mu    sync.Mutex
	repos map[string]*fakeRepo
	n     int
	Now   func() time.Time
	// Fail, when set, may turn a command into a failure (return a non-nil answer).
	Fail func(c hostexec.Cmd, sub string) *hostexec.Answer
	// OnRestore is called with the restore's target and includes, to create files for tests.
	OnRestore func(target string, includes []string)
	// BytesPerPath is what each backed-up path "adds"; default 50 MB.
	BytesPerPath int64
}

// NewFakeRestic returns an empty set of repositories.
func NewFakeRestic() *FakeRestic {
	return &FakeRestic{repos: map[string]*fakeRepo{}, Now: time.Now, BytesPerPath: 50 << 20}
}

// Seed creates a repository with the password and snapshots, for the example box.
func (f *FakeRestic) Seed(location, password string, snaps ...fakeSnapSeed) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := &fakeRepo{password: password}
	for _, s := range snaps {
		f.n++
		r.snaps = append(r.snaps, fakeSnap{ID: f.idLocked(), Time: s.Time, Paths: s.Paths, Tags: s.Tags, Added: s.Added})
	}
	f.repos[location] = r
}

// fakeSnapSeed describes a snapshot to seed.
type fakeSnapSeed struct {
	Time  time.Time
	Paths []string
	Tags  []string
	Added int64
}

// SeedSnapshot builds a seed entry.
func SeedSnapshot(t time.Time, added int64, tags []string, paths ...string) fakeSnapSeed {
	return fakeSnapSeed{Time: t, Paths: paths, Tags: tags, Added: added}
}

func (f *FakeRestic) idLocked() string {
	sum := sha256.Sum256([]byte("fake-snapshot-" + strconv.Itoa(f.n)))
	return hex.EncodeToString(sum[:])
}

// SeedFiles gives every snapshot of the repository at location these files (absolute snapshot path to content), for
// `ls`, `dump` and `restore --include-file`: what a restore by name reads. A path under /index lists like a folder.
func (f *FakeRestic) SeedFiles(location string, files map[string][]byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r := f.repos[location]; r != nil {
		r.files = files
	}
}

// Drop deletes a repository, as someone removing the backups outside Yard would.
func (f *FakeRestic) Drop(location string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.repos, location)
}

// Repos returns the number of snapshots per repository location.
func (f *FakeRestic) Snapshots(location string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r := f.repos[location]; r != nil {
		return len(r.snaps)
	}
	return -1
}

// parse splits a restic argv into the repository, the subcommand, its arguments and the extended options.
func parseRestic(args []string) (repo, sub string, rest []string) {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-r":
			i++
			repo = args[i]
		case "--cache-dir", "-o", "--retry-lock":
			i++
		case "--json", "--no-lock":
		default:
			return repo, args[i], args[i+1:]
		}
	}
	return repo, "", nil
}

func flagValues(args []string, flag string) []string {
	var out []string
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			out = append(out, args[i+1])
		}
	}
	return out
}

func envOf(c hostexec.Cmd, name string) string {
	for _, e := range c.Env {
		if v, ok := strings.CutPrefix(e, name+"="); ok {
			return v
		}
	}
	return ""
}

func jsonLine(v any) string {
	b, _ := json.Marshal(v)
	return string(b) + "\n"
}

// Handle answers restic commands. Use it with hostexec.Fake.Chain.
func (f *FakeRestic) Handle(c hostexec.Cmd) (hostexec.Answer, bool) {
	if c.Name != "restic" {
		return hostexec.Answer{}, false
	}
	loc, sub, rest := parseRestic(c.Args)
	if f.Fail != nil {
		if a := f.Fail(c, sub); a != nil {
			return *a, true
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	repo := f.repos[loc]
	pw := envOf(c, "RESTIC_PASSWORD")
	if sub == "init" {
		if repo != nil {
			// Words as real restic 0.19.1 prints them: Azure's backend creates the container whatever is in it, so the
			// refusal comes later, from the repository itself.
			if strings.HasPrefix(loc, "azure:") {
				return hostexec.Answer{ExitCode: 1, Stderr: "Fatal: Fatal: create key in repository at " + loc + " failed: repository master key and config already initialized"}, true
			}
			return hostexec.Answer{ExitCode: 1, Stderr: "Fatal: create repository at " + loc + " failed: config file already exists"}, true
		}
		f.repos[loc] = &fakeRepo{password: pw}
		return hostexec.Answer{Stdout: jsonLine(map[string]any{"message_type": "initialized", "id": "abc123", "repository": loc})}, true
	}
	if repo == nil {
		return hostexec.Answer{ExitCode: 10, Stderr: "Fatal: unable to open config file: Stat: stat " + loc + "/config: no such file or directory\nIs there a repository at the following location?\n" + loc}, true
	}
	if repo.password != pw {
		return hostexec.Answer{ExitCode: 12, Stderr: "Fatal: wrong password or no key found"}, true
	}
	now := f.Now()
	switch sub {
	case "cat":
		return hostexec.Answer{Stdout: `{"version":2,"id":"abc123","chunker_polynomial":"3f1c"}` + "\n"}, true
	case "backup":
		paths := rest
		if i := slices.Index(rest, "--"); i >= 0 {
			paths = rest[i+1:]
		}
		f.n++
		id := f.idLocked()
		added := f.BytesPerPath * int64(len(paths))
		repo.snaps = append(repo.snaps, fakeSnap{ID: id, Time: now, Paths: paths, Tags: flagValues(rest, "--tag"), Added: added})
		out := jsonLine(map[string]any{"message_type": "status", "percent_done": 0.5, "total_bytes": added * 2, "bytes_done": added, "total_files": 100, "files_done": 50})
		out += jsonLine(map[string]any{"message_type": "summary", "files_new": 10, "files_changed": 2, "files_unmodified": 88, "data_added": added,
			"total_files_processed": 100, "total_bytes_processed": added * 2, "total_duration": 4.2, "snapshot_id": id})
		return hostexec.Answer{Stdout: out}, true
	case "snapshots":
		var raw []map[string]any
		want := flagValues(rest, "--tag")
		for _, s := range repo.snaps {
			if !slices.ContainsFunc(want, func(t string) bool { return !slices.Contains(s.Tags, t) }) {
				raw = append(raw, map[string]any{"time": s.Time, "paths": s.Paths, "hostname": "yard", "tags": s.Tags, "id": s.ID, "short_id": s.ID[:8],
					"summary": map[string]any{"data_added": s.Added, "total_bytes_processed": s.Added * 2}})
			}
		}
		b, _ := json.Marshal(raw)
		if raw == nil {
			b = []byte("[]")
		}
		return hostexec.Answer{Stdout: string(b)}, true
	case "dump":
		if a := fakeDumpPath(repo, rest); a != nil {
			return *a, true
		}
		if len(rest) < 2 {
			return hostexec.Answer{ExitCode: 1, Stderr: "Fatal: dump needs a snapshot and a file"}, true
		}
		b, ok := repo.files[rest[len(rest)-1]]
		if !ok {
			return hostexec.Answer{ExitCode: 1, Stderr: "Fatal: path \"" + rest[len(rest)-1] + "\" not found in snapshot"}, true
		}
		return hostexec.Answer{Stdout: string(b)}, true
	case "ls":
		dir := rest[len(rest)-1]
		if nodes, ok := seededChildren(repo.files, dir); ok {
			var out strings.Builder
			out.WriteString(jsonLine(map[string]any{"message_type": "snapshot", "struct_type": "snapshot", "id": rest[0]}))
			for _, n := range nodes {
				out.WriteString(jsonLine(map[string]any{"message_type": "node", "struct_type": "node", "name": n.name, "type": n.typ,
					"path": strings.TrimSuffix(dir, "/") + "/" + n.name, "size": n.size, "mtime": now}))
			}
			return hostexec.Answer{Stdout: out.String()}, true
		}
		var out strings.Builder
		out.WriteString(jsonLine(map[string]any{"message_type": "snapshot", "struct_type": "snapshot", "id": rest[0]}))
		for _, n := range fakeTree(dir) {
			out.WriteString(jsonLine(map[string]any{"message_type": "node", "struct_type": "node", "name": n.name, "type": n.typ,
				"path": strings.TrimSuffix(dir, "/") + "/" + n.name, "size": n.size, "mtime": now}))
		}
		return hostexec.Answer{Stdout: out.String()}, true
	case "forget":
		return f.forget(repo, rest), true
	case "check":
		return hostexec.Answer{Stdout: jsonLine(map[string]any{"message_type": "summary", "num_errors": 0})}, true
	case "stats":
		var total int64
		for _, s := range repo.snaps {
			total += s.Added
		}
		return hostexec.Answer{Stdout: jsonLine(map[string]any{"total_size": total, "snapshots_count": len(repo.snaps)})}, true
	case "restore":
		target := flagValues(rest, "--target")
		includes := flagValues(rest, "--include")
		if lists := flagValues(rest, "--include-file"); len(lists) > 0 && len(target) > 0 {
			return fakeRestoreList(repo, target[0], lists[0]), true
		}
		if f.OnRestore != nil && len(target) > 0 {
			f.OnRestore(target[0], includes)
		} else if len(target) > 0 && target[0] != "/" {
			for _, inc := range includes {
				p := filepath.Join(target[0], filepath.FromSlash(inc))
				if filepath.Ext(inc) == "" {
					p = filepath.Join(p, "sample.txt")
				}
				_ = os.MkdirAll(filepath.Dir(p), 0o755)
				_ = os.WriteFile(p, []byte("restored from "+inc), 0o644)
			}
		}
		return hostexec.Answer{Stdout: jsonLine(map[string]any{"message_type": "summary", "total_files": 3, "files_restored": 3, "files_skipped": 0, "bytes_restored": 4096})}, true
	}
	return hostexec.Answer{}, false
}

// forget keeps the newest N snapshots of each tag set, N being the sum of the keep counts.
func (f *FakeRestic) forget(repo *fakeRepo, args []string) hostexec.Answer {
	n := 0
	for _, fl := range []string{"--keep-daily", "--keep-weekly", "--keep-monthly", "--keep-last"} {
		for _, v := range flagValues(args, fl) {
			k, _ := strconv.Atoi(v)
			n += k
		}
	}
	want := strings.Split(strings.Join(flagValues(args, "--tag"), ","), ",")
	groups := map[string][]fakeSnap{}
	var order []string
	for _, s := range repo.snaps {
		if slices.ContainsFunc(want, func(t string) bool { return t != "" && !slices.Contains(s.Tags, t) }) {
			continue
		}
		k := strings.Join(s.Tags, ",")
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], s)
	}
	removed := map[string]bool{}
	var out []map[string]any
	for _, k := range order {
		g := groups[k]
		slices.SortFunc(g, func(a, b fakeSnap) int { return b.Time.Compare(a.Time) })
		keep, drop := g, []fakeSnap(nil)
		if len(g) > n {
			keep, drop = g[:n], g[n:]
		}
		for _, d := range drop {
			removed[d.ID] = true
		}
		out = append(out, map[string]any{"tags": g[0].Tags, "host": "yard", "paths": g[0].Paths, "keep": keep, "remove": drop})
	}
	kept := repo.snaps[:0:0]
	for _, s := range repo.snaps {
		if !removed[s.ID] {
			kept = append(kept, s)
		}
	}
	repo.snaps = kept
	b, _ := json.Marshal(out)
	if out == nil {
		b = []byte("[]")
	}
	return hostexec.Answer{Stdout: fmt.Sprintf("%s\n", b)}
}

type fakeNode struct {
	name, typ string
	size      int64
}

// fakeTree is what the example box's restore points hold in a folder, so the restore screens show believable files: a
// family folder by year with the pictures in it, and a few documents elsewhere. Only the shape matters, not the sizes.
func fakeTree(dir string) []fakeNode {
	dir = strings.TrimSuffix(dir, "/")
	base := dir[strings.LastIndex(dir, "/")+1:]
	switch {
	case strings.EqualFold(base, "family") || strings.EqualFold(base, "photos"):
		return []fakeNode{{"2022", "dir", 0}, {"2023", "dir", 0}, {"2024", "dir", 0}, {"2025", "dir", 0}, {"Wedding album.pdf", "file", 18 << 20}}
	case len(base) == 4 && strings.Trim(base, "0123456789") == "":
		return []fakeNode{{"Summer holiday", "dir", 0}, {"Birthday", "dir", 0}, {"IMG_0412.jpg", "file", 4_300_000}, {"IMG_0413.jpg", "file", 3_900_000}, {"IMG_0587.jpg", "file", 5_100_000}}
	case base == "Summer holiday" || base == "Birthday":
		return []fakeNode{{"IMG_1001.jpg", "file", 4_800_000}, {"IMG_1002.jpg", "file", 4_100_000}, {"IMG_1003.jpg", "file", 3_700_000}, {"IMG_1004.jpg", "file", 5_300_000}}
	}
	return []fakeNode{{"documents", "dir", 0}, {"readme.txt", "file", 2048}, {"photo.jpg", "file", 2048}}
}

// seededChildren lists the direct children of dir among seeded files; ok is false when nothing is seeded below dir.
func seededChildren(files map[string][]byte, dir string) ([]fakeNode, bool) {
	prefix := strings.TrimSuffix(dir, "/") + "/"
	seen := map[string]bool{}
	var out []fakeNode
	for p, b := range files {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok || rest == "" {
			continue
		}
		name, _, deeper := strings.Cut(rest, "/")
		if seen[name] {
			continue
		}
		seen[name] = true
		if deeper {
			out = append(out, fakeNode{name, "dir", 0})
		} else {
			out = append(out, fakeNode{name, "file", int64(len(b))})
		}
	}
	slices.SortFunc(out, func(a, b fakeNode) int { return strings.Compare(a.name, b.name) })
	return out, len(out) > 0
}

// fakeRestoreList writes the seeded files named in the include file below target, each at its full snapshot path.
func fakeRestoreList(repo *fakeRepo, target, list string) hostexec.Answer {
	raw, err := os.ReadFile(list)
	if err != nil {
		return hostexec.Answer{ExitCode: 1, Stderr: "Fatal: " + err.Error()}
	}
	var n, size int64
	for _, line := range strings.Split(string(raw), "\n") {
		b, ok := repo.files[line]
		if line == "" || !ok {
			continue
		}
		p := filepath.Join(target, filepath.FromSlash(line))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if os.WriteFile(p, b, 0o644) == nil {
			n++
			size += int64(len(b))
		}
	}
	return hostexec.Answer{Stdout: jsonLine(map[string]any{"message_type": "summary", "total_files": n, "files_restored": n, "files_skipped": 0, "bytes_restored": size})}
}

// fakeDumpPath answers `dump [--archive zip] <snap>:<dir> /<name>` (Restic.DumpPath): a seeded file as it is, any
// other file as "restored from <path>", and a folder as a zip of its seeded files, or of one sample file, under its
// own name. Nil for the plain form, which the caller answers.
func fakeDumpPath(repo *fakeRepo, rest []string) *hostexec.Answer {
	archive := len(rest) >= 2 && rest[0] == "--archive"
	if archive {
		rest = rest[2:]
	}
	if len(rest) != 2 || !strings.Contains(rest[0], ":") {
		return nil
	}
	_, dir, _ := strings.Cut(rest[0], ":")
	full := path.Join(dir, rest[1])
	if !archive {
		if b, ok := repo.files[full]; ok {
			return &hostexec.Answer{Stdout: string(b)}
		}
		return &hostexec.Answer{Stdout: "restored from " + full}
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	n := 0
	for p, b := range repo.files {
		if rel, ok := strings.CutPrefix(p, full+"/"); ok {
			w, _ := zw.Create(path.Join(path.Base(full), rel))
			_, _ = w.Write(b)
			n++
		}
	}
	if n == 0 {
		w, _ := zw.Create(path.Base(full) + "/sample.txt")
		_, _ = w.Write([]byte("restored from " + full))
	}
	_ = zw.Close()
	return &hostexec.Answer{Stdout: buf.String()}
}
