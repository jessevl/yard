// @file map_test.go
// @description Golden tests of Build, IfLost and the summary sentence over the fixtures: one disk, the Proxmox layout, a failing job, a stale job, a skipped part and a disk that is missing.
// Run with -update to rewrite the files in testdata.
package storagemap

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite the golden files")

var now = time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC)

const (
	GB = uint64(1e9)
	TB = uint64(1e12)
)

func u(v uint64) *uint64 { return &v }
func at(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &t
}

var night = at("2026-11-08T03:00:00Z")

func sysDisk(used uint64) Disk {
	return Disk{Serial: "vda", Name: "system", Role: "system", Use: []string{"apps"}, Mount: "/", Size: 64 * GB, Used: used, HasUsage: true, Attached: true, Mounted: true}
}

func dataDisk(used uint64) Disk {
	return Disk{Serial: "sda", Name: "data", Role: "data", Use: []string{"files"}, Mount: "/mnt/data", Size: 8 * TB, Used: used, HasUsage: true, Attached: true, Mounted: true}
}

func usbDisk() Disk {
	return Disk{Serial: "usb1", Name: "usb1", Role: "backup", Use: []string{"backup"}, Mount: "/mnt/usb1", Size: 4 * TB, Used: 1200 * GB, HasUsage: true, Attached: true, Mounted: true}
}

func daily(last *time.Time, failed bool) []Job {
	return []Job{{ID: "j1", Name: "Daily", Failed: failed, LastSuccess: last}}
}

func cov(kind, ref string, ignored bool, jobs ...string) Cover {
	return Cover{Kind: kind, Ref: ref, JobIDs: append([]string{}, jobs...), Covered: len(jobs) > 0, Ignored: ignored}
}

func oneDisk(last *time.Time, failed bool) Inputs {
	return Inputs{
		Disks: []Disk{sysDisk(20 * GB)},
		Apps: []App{
			{Slug: "drift", Name: "Drift", Places: []Place{{Path: "/srv/yard/apps/drift/data", Bytes: u(210e6)}, {Path: "/srv/yard/apps/drift/config", Bytes: u(1e6)}}},
			{Slug: "harbour", Name: "Harbour", Places: []Place{{Path: "/srv/yard/apps/harbour/mail", Bytes: u(2 * GB)}}},
		},
		Coverage: []Cover{cov("app", "drift", false, "j1"), cov("app", "harbour", false, "j1")},
		Jobs:     daily(last, failed),
	}
}

func proxmox(last *time.Time, failed bool) Inputs {
	return Inputs{
		Disks: []Disk{sysDisk(18 * GB), dataDisk(3 * TB), usbDisk()},
		Folders: []Folder{
			{ID: "f1", Name: "Family files", Abs: "/mnt/data/Family", Bytes: u(900 * GB)},
			{ID: "f2", Name: "Media", Abs: "/mnt/data/Media", Bytes: u(24e11), Apps: []string{"Lighthouse"}},
		},
		Shares: []Share{{Name: "Family", FolderID: "f1"}},
		Apps: []App{
			{Slug: "drift", Name: "Drift", Places: []Place{{Path: "/srv/yard/apps/drift/data", Bytes: u(210e6)}, {Path: "/mnt/data/apps/drift/storage", Bytes: u(910 * GB)}}},
			{Slug: "harbour", Name: "Harbour", Places: []Place{{Path: "/srv/yard/apps/harbour", Bytes: u(2 * GB)}}},
			{Slug: "lighthouse", Name: "Lighthouse", Places: []Place{{Path: "/srv/yard/apps/lighthouse", Bytes: u(3 * GB)}, {Path: "/mnt/data/Media/books", Bytes: u(40 * GB)}}},
		},
		Coverage: []Cover{
			cov("app", "drift", false, "j1"), cov("app", "harbour", false, "j1"), cov("app", "lighthouse", false),
			cov("folder", "/mnt/data/Family", false, "j1"), cov("folder", "/mnt/data/Media", true),
		},
		Jobs: daily(last, failed),
	}
}

// backedUp puts Lighthouse into the Daily job too, so the one problem a fixture has is the one it is about.
func backedUp(in Inputs) Inputs {
	in.Coverage[2] = cov("app", "lighthouse", false, "j1")
	return in
}

func missing() Inputs {
	in := backedUp(proxmox(night, false))
	in.Disks[2].Attached, in.Disks[2].Mounted, in.Disks[2].HasUsage = false, false, false
	in.Disks[1].Attached, in.Disks[1].Mounted, in.Disks[1].HasUsage = false, false, false
	return in
}

func TestGolden(t *testing.T) {
	cases := []struct {
		name string
		in   Inputs
	}{
		{"one-disk", oneDisk(night, false)},
		{"proxmox", proxmox(night, false)},
		{"failing", backedUp(proxmox(at("2026-11-07T03:00:00Z"), true))},
		{"stale", backedUp(proxmox(at("2026-11-05T03:00:00Z"), false))},
		{"skipped", func() Inputs {
			in := oneDisk(night, false)
			in.Coverage[1].Ignored = true
			in.Coverage[1].JobIDs, in.Coverage[1].Covered = nil, false
			return in
		}()},
		{"missing", missing()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := Build(c.in, now)
			j, err := json.MarshalIndent(m, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			var txt strings.Builder
			for _, d := range m.Disks {
				fmt.Fprintf(&txt, "%s: %s\n", d.Name, d.IfLost)
			}
			fmt.Fprintf(&txt, "summary (%s): %s\n", m.Summary.Worst, m.Summary.Sentence)
			golden(t, c.name+".golden.json", string(j)+"\n")
			golden(t, c.name+".golden.txt", txt.String())
		})
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	p := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(p, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs (run with -update to accept):\n%s", name, got)
	}
}

func TestWhen(t *testing.T) {
	for _, c := range []struct{ last, want string }{
		{"2026-11-08T03:00:00Z", "last night's backup"},
		{"2026-11-08T09:30:00Z", "today's backup"},
		{"2026-11-07T03:00:00Z", "yesterday's backup"},
		{"2026-11-05T14:00:00Z", "the backup from 3 days ago"},
	} {
		if got := backupWhen(*at(c.last), now); got != c.want {
			t.Errorf("%s: %q, want %q", c.last, got, c.want)
		}
	}
}

func TestExampleSentence(t *testing.T) {
	parts := []Part{
		{Kind: KindApp, who: "Drift's files", plural: true, Backup: Backup{State: StateCovered, Last: night}},
		{Kind: KindShare, who: "the Family share", Backup: Backup{State: StateCovered, Last: night}},
		{Kind: KindApp, who: "Lighthouse's files", plural: true, Backup: Backup{State: StateUncovered}},
		{Kind: KindFolder, who: "Media", Backup: Backup{State: StateSkipped}},
	}
	want := "Drift's files and the Family share come back from last night's backup. Lighthouse's files are lost. Media is lost by your choice."
	if got := IfLost(parts, now); got != want {
		t.Errorf("got %q", got)
	}
	if got := IfLost(nil, now); got != "Nothing Yard manages is on this disk." {
		t.Errorf("empty: %q", got)
	}
}

func TestIfLostGroupsPartsByTheirOwnBackupTime(t *testing.T) {
	parts := []Part{
		{Kind: KindApp, who: "Drift's files", plural: true, Backup: Backup{State: StateCovered, Last: night}},
		{Kind: KindShare, who: "the Family share", Backup: Backup{State: StateStale, Last: at("2026-11-05T03:00:00Z")}},
		{Kind: KindFolder, who: "Mail", Backup: Backup{State: StateFailing, Last: at("2026-11-08T02:00:00Z")}},
		{Kind: KindFolder, who: "Archive", Backup: Backup{State: StateFailing}},
		{Kind: KindFolder, who: "Media", Backup: Backup{State: StateSkipped}},
	}
	want := "Drift's files and Mail come back from last night's backup. The Family share comes back from the backup from 3 days ago. Archive is lost. Media is lost by your choice."
	if got := IfLost(parts, now); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestOtherClampedAndMeasuredUnknown(t *testing.T) {
	in := oneDisk(night, false)
	in.Disks[0].Used = 1 * GB // less than the parts: clamp, no negative "other"
	m := Build(in, now)
	for _, p := range m.Disks[0].Parts {
		if p.Kind == KindOther {
			t.Errorf("other part with nothing left: %+v", p)
		}
	}
	in = oneDisk(night, false)
	in.Apps[0].Places[1].Bytes = nil
	for _, p := range Build(in, now).Disks[0].Parts {
		if p.Ref == "drift" && p.Bytes != nil {
			t.Errorf("an unmeasured path makes the app's size unknown: %v", *p.Bytes)
		}
	}
}

// An unmeasured size says why: a folder carries its own state, an app shows the most active state of its paths.
func TestUnmeasuredStateAndError(t *testing.T) {
	in := oneDisk(night, false)
	in.Apps[0].Places[0] = Place{Path: in.Apps[0].Places[0].Path, State: "failed", Error: "permission denied"}
	in.Apps[0].Places[1] = Place{Path: in.Apps[0].Places[1].Path, State: "pending"}
	in.Folders = []Folder{{ID: "f1", Name: "Media", Abs: "/srv/media", State: "measuring"}}
	var sawApp, sawFolder bool
	for _, p := range Build(in, now).Disks[0].Parts {
		switch {
		case p.Ref == "drift":
			sawApp = true
			if p.Bytes != nil || p.State != "pending" || p.Error != "" {
				t.Errorf("app: %+v", p)
			}
		case p.Ref == in.Folders[0].ID:
			sawFolder = true
			if p.Bytes != nil || p.State != "measuring" {
				t.Errorf("folder: %+v", p)
			}
		}
	}
	if !sawApp || !sawFolder {
		t.Fatal("parts missing")
	}
	in.Apps[0].Places[1].State = "failed"
	for _, p := range Build(in, now).Disks[0].Parts {
		if p.Ref == "drift" && (p.State != "failed" || p.Error != "permission denied") {
			t.Errorf("failed app: %+v", p)
		}
	}
	// A measured part carries no state at all.
	for _, p := range Build(oneDisk(night, false), now).Disks[0].Parts {
		if p.State != "" || p.Error != "" {
			t.Errorf("measured part with a state: %+v", p)
		}
	}
}

func TestBuildSplitsAppPartsByRole(t *testing.T) {
	in := Inputs{
		Disks: []Disk{sysDisk(20 * GB), dataDisk(1 * TB)},
		Apps: []App{
			// data and files on the same disk: two parts
			{Slug: "lighthouse", Name: "Lighthouse", Places: []Place{
				{Path: "/mnt/data/apps/lh/config", Bytes: u(1 * GB)},
				{Path: "/mnt/data/apps/lh/db", Bytes: u(2 * GB)},
				{Path: "/mnt/data/apps/lh/books", Files: true, Bytes: u(40 * GB)},
				{Path: "/srv/yard/apps/lh", Bytes: u(3 * GB)},
			}},
			// files only on the data disk
			{Slug: "drift", Name: "Drift", Places: []Place{{Path: "/mnt/data/drift", Files: true, Bytes: u(10 * GB)}}},
			// no label: stays data
			{Slug: "plain", Name: "Plain", Places: []Place{{Path: "/mnt/data/plain", Bytes: u(5 * GB)}}},
		},
	}
	m := Build(in, now)
	got := map[string][]string{}
	for _, d := range m.Disks {
		for _, p := range d.Parts {
			if p.Kind == KindApp {
				got[d.Serial+"/"+p.Ref] = append(got[d.Serial+"/"+p.Ref], fmt.Sprintf("%s:%d", p.Role, *p.Bytes/GB))
			} else if p.Role != "" {
				t.Errorf("%s part has role %q", p.Kind, p.Role)
			}
		}
	}
	want := map[string][]string{
		"sda/lighthouse": {"files:40", "data:3"},
		"vda/lighthouse": {"data:3"},
		"sda/drift":      {"files:10"},
		"sda/plain":      {"data:5"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// mediaStack is a Yard folder two apps bind at /data: Reel owns the library, SABnzbd the downloads.
func mediaStack(reel, sab Place) Inputs {
	return Inputs{
		Disks:   []Disk{sysDisk(20 * GB), dataDisk(1 * TB)},
		Folders: []Folder{{ID: "f9", Name: "Media stack", Abs: "/mnt/data/media-stack", Bytes: u(600 * GB), Apps: []string{"Reel", "SABnzbd"}}},
		Apps: []App{
			{Slug: "reel", Name: "Reel", Places: []Place{{Path: "/srv/yard/apps/reel/data", Bytes: u(2 * GB)}, reel}},
			{Slug: "sabnzbd", Name: "SABnzbd", Places: []Place{sab}},
		},
	}
}

func partsOf(m Map, serial string) map[string]Part {
	out := map[string]Part{}
	for _, d := range m.Disks {
		if d.Serial != serial {
			continue
		}
		for _, p := range d.Parts {
			out[p.Kind+":"+p.Ref+":"+p.Role] = p
		}
	}
	return out
}

func TestOwnedInsideFolderTwoApps(t *testing.T) {
	m := Build(mediaStack(
		Place{Path: "/mnt/data/media-stack/media", Files: true, Owned: true, Bytes: u(500 * GB)},
		Place{Path: "/mnt/data/media-stack/usenet", Files: true, Owned: true, Bytes: u(80 * GB)}), now)
	ps := partsOf(m, "sda")
	reel, sab, folder := ps["app:reel:files"], ps["app:sabnzbd:files"], ps["folder:f9:"]
	if reel.Bytes == nil || *reel.Bytes != 500*GB || sab.Bytes == nil || *sab.Bytes != 80*GB {
		t.Fatalf("owned parts: %+v %+v", reel, sab)
	}
	if reel.InFolder == nil || reel.InFolder.ID != "f9" || reel.InFolder.Name != "Media stack" || sab.InFolder == nil || sab.InFolder.ID != "f9" {
		t.Errorf("inFolder: %+v %+v", reel.InFolder, sab.InFolder)
	}
	if folder.InFolder != nil || folder.Bytes == nil || *folder.Bytes != 600*GB {
		t.Errorf("the folder stays whole: %+v", folder)
	}
	// Reel's data on the system disk is unchanged.
	if p := partsOf(m, "vda")["app:reel:data"]; p.Bytes == nil || *p.Bytes != 2*GB || p.InFolder != nil {
		t.Errorf("app data: %+v", p)
	}
	// The remainder: used 1 TB minus the folder only (600 GB), not minus the owned parts as well.
	other := ps["other:sda:"]
	if other.Bytes == nil || *other.Bytes != 400*GB {
		t.Errorf("other = %v, want 400 GB", other.Bytes)
	}
	// Reading the map twice gives the same totals: no double counting in the sort or the sentences.
	var sum uint64
	for _, p := range partsOf(m, "sda") {
		if p.InFolder == nil {
			sum += size(p)
		}
	}
	if sum != 1*TB {
		t.Errorf("counted parts add up to %d, want the disk's used 1 TB", sum)
	}
}

func TestOwnedNotMeasuredYet(t *testing.T) {
	m := Build(mediaStack(
		Place{Path: "/mnt/data/media-stack/media", Files: true, Owned: true, State: "measuring"},
		Place{Path: "/mnt/data/media-stack/usenet", Files: true, Owned: true, State: "pending"}), now)
	ps := partsOf(m, "sda")
	if p := ps["app:reel:files"]; p.Bytes != nil || p.State != "measuring" || p.InFolder == nil {
		t.Errorf("reel: %+v", p)
	}
	if p := ps["app:sabnzbd:files"]; p.Bytes != nil || p.State != "pending" {
		t.Errorf("sab: %+v", p)
	}
	if o := ps["other:sda:"]; o.Bytes == nil || *o.Bytes != 400*GB {
		t.Errorf("an unmeasured owned part changes nothing in the remainder: %+v", o.Bytes)
	}
}

func TestOwnedOutsideAnyFolder(t *testing.T) {
	in := mediaStack(Place{Path: "/mnt/data/tree/media", Files: true, Owned: true, Bytes: u(500 * GB)}, Place{Path: "/mnt/data/media-stack/usenet", Files: true, Owned: true, Bytes: u(80 * GB)})
	m := Build(in, now)
	ps := partsOf(m, "sda")
	if p := ps["app:reel:files"]; p.InFolder != nil || p.Bytes == nil || *p.Bytes != 500*GB {
		t.Errorf("an owned path outside a folder is a plain app part: %+v", p)
	}
	// 1 TB used - folder 600 GB - Reel's 500 GB is more than is left: never negative, nothing shown.
	if _, ok := ps["other:sda:"]; ok {
		t.Errorf("other must be left out when nothing is left")
	}
}

func TestPlainPlaceInsideFolderStillDropped(t *testing.T) {
	m := Build(mediaStack(Place{Path: "/mnt/data/media-stack", Files: true, Bytes: u(580 * GB)}, Place{Path: "/mnt/data/media-stack", Files: true, Bytes: u(580 * GB)}), now)
	for _, d := range m.Disks {
		for _, p := range d.Parts {
			if p.Kind == KindApp && p.Role == RoleFiles {
				t.Errorf("an app without the label shows nothing for a Yard folder: %+v", p)
			}
		}
	}
}

func TestOwnedInsideFolderIsJudgedWithTheFolder(t *testing.T) {
	in := mediaStack(Place{Path: "/mnt/data/media-stack/media", Files: true, Owned: true, Bytes: u(500 * GB)}, Place{Path: "/mnt/data/media-stack/usenet", Files: true, Owned: true, Bytes: u(80 * GB)})
	in.Jobs = daily(night, false)
	in.Coverage = []Cover{cov("folder", "/mnt/data/media-stack", false, "j1")}
	m := Build(in, now)
	ps := partsOf(m, "sda")
	if st := ps["app:reel:files"].Backup.State; st != StateCovered {
		t.Errorf("reel's part inside a covered folder: %s", st)
	}
	// Only Reel's app data on the system disk (a different part) is left uncovered: the summary names it once.
	if strings.Count(m.Summary.Sentence, "Reel") != 1 {
		t.Errorf("summary: %+v", m.Summary)
	}
	for _, d := range m.Disks {
		if d.Serial == "sda" && strings.Contains(d.IfLost, "Reel") {
			t.Errorf("ifLost names the app part again: %q", d.IfLost)
		}
	}
}
