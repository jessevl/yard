// @file backups_test.go
// @description Tests for restic argv and secrets, destinations, jobs, runs (dump and stop modes, failures, retention), the scheduler's catch-up, coverage, the update hook, restores and downloads.
package backups

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"yard/internal/docker"
	"yard/internal/hostexec"
)

func hasArg(args []string, want ...string) bool {
	for i := range args {
		if i+len(want) <= len(args) && slices.Equal(args[i:i+len(want)], want) {
			return true
		}
	}
	return false
}

func TestResticArgvAndSecretsStayOutOfTheCommandLine(t *testing.T) {
	h := newHarness(t)
	repo := Repo{Location: "s3:https://s3.example.com/bkt/yard", Password: "pw-1234", Env: []string{"AWS_SECRET_ACCESS_KEY=topsecret"}}
	h.fr.Seed(repo.Location, "pw-1234")
	r := Restic{Run: h.local, CacheDir: "/c"}
	if _, err := r.Backup(context.Background(), repo, "job:x", BackupSpec{Paths: []string{"/host/a"}, Tags: []string{"yard", "app:x"}, Excludes: []string{"/host/skip"}}); err != nil {
		t.Fatal(err)
	}
	c := h.local.Calls()[0]
	want := []string{"-r", repo.Location, "--cache-dir", "/c", "--json", "--retry-lock", "10m", "backup", "--host", "yard", "--tag", "yard", "--tag", "app:x", "--exclude", "/host/skip", "--", "/host/a"}
	if !slices.Equal(c.Args, want) {
		t.Fatalf("argv\n got %q\nwant %q", c.Args, want)
	}
	if strings.Contains(c.Line(), "pw-1234") || strings.Contains(c.Line(), "topsecret") {
		t.Errorf("secret in the command line: %s", c.Line())
	}
	if !slices.Contains(c.Env, "RESTIC_PASSWORD=pw-1234") || !slices.Contains(c.Env, "AWS_SECRET_ACCESS_KEY=topsecret") {
		t.Errorf("secrets must travel in the environment: %v", c.Env)
	}
	if _, err := r.Forget(context.Background(), repo, "x", "job:j", Retention{}); err == nil {
		t.Error("forget with an empty retention must be refused")
	}
	if _, err := r.Forget(context.Background(), repo, "x", "job:j", Retention{Daily: 7, Weekly: 4, Monthly: 12}); err != nil {
		t.Fatal(err)
	}
	last := h.local.Calls()[len(h.local.Calls())-1].Args
	if !hasArg(last, "forget", "--tag", "job:j", "--group-by", "tags", "--prune", "--keep-daily", "7", "--keep-weekly", "4", "--keep-monthly", "12") {
		t.Errorf("forget argv %q", last)
	}
}

func TestResticErrorsAreClassifiedIntoPlainWords(t *testing.T) {
	h := newHarness(t)
	r := Restic{Run: h.local}
	cases := []struct {
		repo     Repo
		answer   hostexec.Answer
		target   error
		contains string
	}{
		{Repo{Location: "/host/none", Password: "x"}, hostexec.Answer{}, ErrRepoMissing, "backups at this destination are gone"},
	}
	for _, c := range cases {
		err := r.Probe(context.Background(), c.repo, "t")
		if !errors.Is(err, c.target) || !strings.Contains(Plain(err), c.contains) {
			t.Errorf("%v / %q", err, Plain(err))
		}
	}
	h.fr.Seed("/host/bk", "right")
	if err := r.Probe(context.Background(), Repo{Location: "/host/bk", Password: "wrong"}, "t"); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("wrong password: %v", err)
	}
	h.fr.Fail = func(c hostexec.Cmd, sub string) *hostexec.Answer {
		return &hostexec.Answer{ExitCode: 1, Stderr: "Fatal: unable to open repository: dial tcp 10.0.0.1:443: connect: connection refused"}
	}
	if err := r.Probe(context.Background(), Repo{Location: "s3:https://x/b", Password: "x"}, "t"); !errors.Is(err, ErrUnreachable) || !strings.Contains(Plain(err), "could not reach") {
		t.Errorf("unreachable: %v", err)
	}
	h.fr.Fail = func(c hostexec.Cmd, sub string) *hostexec.Answer {
		return &hostexec.Answer{ExitCode: 1, Stderr: "Fatal: The Access Key Id you provided does not exist. InvalidAccessKeyId"}
	}
	if err := r.Probe(context.Background(), Repo{Location: "s3:https://x/b", Password: "x"}, "t"); !errors.Is(err, ErrAccess) {
		t.Errorf("access: %v", err)
	}
}

func TestCreateDestinationInitialisesAndSealsSecrets(t *testing.T) {
	h := newHarness(t)
	d, err := h.svc.CreateDestination(context.Background(), "user:a", DestinationInput{
		Name: "Hetzner Object Storage", Kind: KindS3,
		Config:      DestConfig{Endpoint: "https://fsn1.your-objectstorage.com/", Bucket: "orchard-backup", Region: "fsn1", Prefix: "/yard/"},
		Credentials: Credentials{AccessKey: "AKIA123", SecretKey: "s3cr3t-value"}})
	if err != nil {
		t.Fatal(err)
	}
	if !d.HasCredentials || d.Config.Endpoint != "https://fsn1.your-objectstorage.com" || d.Config.Prefix != "yard" {
		t.Errorf("view %+v", d)
	}
	loc := "s3:https://fsn1.your-objectstorage.com/orchard-backup/yard"
	if h.fr.Snapshots(loc) != 0 {
		t.Fatal("the repository was not initialised")
	}
	if n := len(h.resticCalls("init")); n != 1 || len(h.resticCalls("cat")) != 1 {
		t.Errorf("expected one probe and one init, got cat=%d init=%d", len(h.resticCalls("cat")), n)
	}
	var env []string
	for _, c := range h.local.Calls() {
		env = c.Env
	}
	if !slices.Contains(env, "AWS_ACCESS_KEY_ID=AKIA123") || !slices.Contains(env, "AWS_DEFAULT_REGION=fsn1") {
		t.Errorf("env %v", env)
	}
	rec, _ := h.app.FindRecordById(ColDestinations, d.ID)
	for _, f := range []string{"secrets", "repoPassword", "config"} {
		if strings.Contains(rec.GetString(f), "s3cr3t-value") || strings.Contains(rec.GetString(f), h.svc.DerivedPassword()) {
			t.Errorf("%s holds a plain secret: %s", f, rec.GetString(f))
		}
	}
	if !strings.HasPrefix(rec.GetString("secrets"), "v1:") || !strings.HasPrefix(rec.GetString("repoPassword"), "v1:") {
		t.Error("secrets must be sealed")
	}
	// The default settings job picks up the first destination.
	h.svc.attachSystemJob(d.ID)
	jobs, _ := h.svc.ListJobs()
	if !jobs[0].System || len(jobs[0].Destinations) != 1 {
		t.Errorf("system job %+v", jobs[0])
	}
}

func TestCreateDestinationRefusesBadInputAndBadCredentials(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	bad := []DestinationInput{
		{Name: "", Kind: KindLocal, Config: DestConfig{Path: "/mnt/x"}},
		{Name: "a", Kind: KindLocal, Config: DestConfig{Path: "relative"}},
		{Name: "a", Kind: KindLocal, Config: DestConfig{Path: "/srv/yard/backups"}},
		{Name: "a", Kind: KindS3, Config: DestConfig{Endpoint: "ftp://x", Bucket: "bkt"}},
		{Name: "a", Kind: KindS3, Config: DestConfig{Endpoint: "https://x", Bucket: "bkt"}},
		{Name: "a", Kind: KindSFTP, Config: DestConfig{Host: "-oProxyCommand=x", User: "u", RemotePath: "/b"}, Credentials: Credentials{PrivateKey: "k"}},
		{Name: "a", Kind: "dropbox"},
	}
	for i, in := range bad {
		var inv *Invalid
		if _, err := h.svc.CreateDestination(ctx, "t", in); !errors.As(err, &inv) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	// A repository that exists with another password is not touched or re-created.
	h.fr.Seed("/host/mnt/old", "someone-elses")
	_, err := h.svc.CreateDestination(ctx, "t", DestinationInput{Name: "old", Kind: KindLocal, Config: DestConfig{Path: "/mnt/old"}})
	if !errors.Is(err, ErrWrongPassword) {
		t.Errorf("wrong password: %v", err)
	}
	if len(h.resticCalls("init")) != 0 {
		t.Error("must not init over an existing repository")
	}
	// With the original password it connects.
	if _, err := h.svc.CreateDestination(ctx, "t", DestinationInput{Name: "old", Kind: KindLocal, Config: DestConfig{Path: "/mnt/old"}, RepoPassword: "someone-elses"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.CreateDestination(ctx, "t", DestinationInput{Name: "old", Kind: KindLocal, Config: DestConfig{Path: "/mnt/other"}}); err == nil {
		t.Error("duplicate name accepted")
	}
}

func TestUSBDestinationWaitsForItsDisk(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	in := DestinationInput{Name: "Seagate", Kind: KindUSB, Config: DestConfig{DiskSerial: "SN1", DiskLabel: "Seagate Backup+"}}
	if _, err := h.svc.CreateDestination(ctx, "t", in); !errors.Is(err, ErrDestinationAbsent) {
		t.Fatalf("absent disk: %v", err)
	}
	h.disks.set(Disk{Serial: "SN1", Mount: "/mnt/usb1"})
	d, err := h.svc.CreateDestination(ctx, "t", in)
	if err != nil || !d.Available {
		t.Fatalf("%v %+v", err, d)
	}
	if h.fr.Snapshots("/host/mnt/usb1/yard-backup") != 0 {
		t.Error("repository should be at the disk's yard-backup folder")
	}
	h.disks.set()
	ds, _ := h.svc.ListDestinations(ctx)
	if ds[0].Available || !strings.Contains(ds[0].Reason, "not connected") {
		t.Errorf("unplugged: %+v", ds[0])
	}
}

func TestJobValidationAndSystemJob(t *testing.T) {
	h := newHarness(t)
	dest := h.localDest("local", "/mnt/b")
	bad := []JobInput{
		{Name: "x", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"}},
		{Name: "x", Sources: Sources{Settings: true}, Schedule: Schedule{Kind: "daily", Time: "02:00"}},
		{Name: "x", Sources: Sources{Settings: true}, Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "25:00"}},
		{Name: "x", Sources: Sources{Settings: true}, Destinations: []string{dest}, Schedule: Schedule{Kind: "custom", Cron: "nope"}},
		{Name: "x", Sources: Sources{Settings: true}, Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"}, Retention: &Retention{}},
		{Name: "x", Sources: Sources{Folders: []string{"relative"}}, Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"}},
		{Name: "x", Sources: Sources{Settings: true}, Destinations: []string{"nope"}, Schedule: Schedule{Kind: "daily", Time: "02:00"}},
	}
	for i, in := range bad {
		var inv *Invalid
		if _, err := h.svc.CreateJob(in); !errors.As(err, &inv) {
			t.Errorf("case %d: %v", i, err)
		}
	}
	j, err := h.svc.CreateJob(JobInput{Name: "Photos", Sources: Sources{Folders: []string{"/mnt/data/photos/"}}, Destinations: []string{dest},
		Schedule: Schedule{Kind: "weekly", Time: "04:30", Weekday: 0}})
	if err != nil || j.Retention != DefaultRetention || j.Sources.Folders[0] != "/mnt/data/photos" || !j.Enabled {
		t.Fatalf("%v %+v", err, j)
	}
	if err := h.svc.DeleteDestination(dest); err == nil {
		t.Error("a destination in use must not be deleted")
	}
	sys, _ := h.app.FindFirstRecordByData(ColJobs, "system", true)
	if err := h.svc.DeleteJob(sys.Id); err == nil {
		t.Error("the settings job cannot be deleted")
	}
	if err := h.svc.EnsureSystemJob(); err != nil {
		t.Fatal(err)
	}
	if all, _ := h.svc.ListJobs(); len(all) != 2 || !all[0].System {
		t.Errorf("jobs %+v", all)
	}
	if err := h.svc.DeleteJob(j.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRunDumpsTheDatabaseAndSnapshotsAppFoldersAndSettings(t *testing.T) {
	h := newHarness(t)
	h.addApp("immich")
	dest := h.localDest("local", "/mnt/b")
	j, err := h.svc.CreateJob(JobInput{Name: "Nightly", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Apps: []AppSource{{Slug: "immich"}}, Folders: []string{"/mnt/data/docs"}, Settings: true}})
	if err != nil {
		t.Fatal(err)
	}
	job, err := h.svc.StartRun("user:a", j.ID, TriggerManual, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.wait(job); rec.GetString("status") != "succeeded" {
		t.Fatalf("job %s: %s\n%s", rec.GetString("status"), rec.GetString("error"), readLog(t, h, job.ID))
	}

	// The database was dumped inside its own container, as a plain argv (no shell), and staging was cleaned up.
	if len(h.ex.calls) != 1 || h.ex.calls[0].Container != "immich-database" || h.ex.calls[0].Opts.Cmd[0] != "pg_dumpall" {
		t.Fatalf("exec calls %+v", h.ex.calls)
	}
	if _, err := os.Stat(h.svc.stagingDir("immich")); err == nil {
		t.Error("the dump staging directory was left behind")
	}
	// Three snapshots: settings, app, folder.
	calls := h.resticCalls("backup")
	if len(calls) != 3 {
		t.Fatalf("backup calls: %d", len(calls))
	}
	var app []string
	for _, c := range calls {
		if hasArg(c, "--tag", "app:immich") {
			app = c
		}
		if !hasArg(c, "--tag", "job:"+j.ID) || !hasArg(c, "--tag", "yard") {
			t.Errorf("tags missing: %q", c)
		}
	}
	paths := app[slices.Index(app, "--")+1:]
	wantPaths := []string{h.svc.stagingDir("immich"), filepath.Join(h.root, "apps", "immich"), "/host/mnt/data/photos"}
	for _, p := range wantPaths {
		if !slices.Contains(paths, filepath.ToSlash(p)) {
			t.Errorf("app snapshot lacks %s: %q", p, paths)
		}
	}
	if slices.Contains(paths, "/host/var/run/docker.sock") || slices.Contains(paths, "/host/var/lib/docker/volumes/pgdata/_data") {
		t.Errorf("sockets and live database files must stay out: %q", paths)
	}
	if !hasArg(app, "--exclude", "/host/var/lib/docker/volumes/pgdata/_data") {
		t.Errorf("the database volume should be excluded: %q", app)
	}
	// Retention applied once, for the job's tag.
	if f := h.resticCalls("forget"); len(f) != 1 || !hasArg(f[0], "--tag", "job:"+j.ID) || !hasArg(f[0], "--keep-daily", "7") {
		t.Errorf("forget %q", f)
	}
	// The run is recorded with sizes and the snapshot ids.
	runs, _ := h.svc.Runs(j.ID, 10)
	if len(runs) != 1 || runs[0].Status != "succeeded" || runs[0].ChangedBytes <= 0 || len(runs[0].Snapshots) != 3 || runs[0].RestorePoints != 1 {
		t.Errorf("runs %+v", runs)
	}
	jobsList, _ := h.svc.ListJobs()
	var st *JobState
	for _, jj := range jobsList {
		if jj.ID == j.ID {
			st = jj.Status
		}
	}
	if st.Status != "succeeded" || st.Destinations[0].LastSuccess == nil || st.NextRun == nil {
		t.Errorf("status %+v", st)
	}
	// Settings snapshot includes the database copy and the apps, and never the key.
	for _, c := range calls {
		if hasArg(c, "--tag", "settings") {
			p := c[slices.Index(c, "--")+1:]
			if !slices.Contains(p, filepath.ToSlash(h.svc.stagingDir("settings"))) || !slices.Contains(p, filepath.ToSlash(filepath.Join(h.root, "apps"))) {
				t.Errorf("settings paths %q", p)
			}
			for _, x := range p {
				if strings.Contains(x, "secret.key") {
					t.Errorf("the key must not be backed up: %q", p)
				}
			}
		}
	}
}

func readLog(t *testing.T, h *harness, id string) string {
	b, _ := os.ReadFile(h.jobs.LogPath(id))
	return string(b)
}

func TestStopModeAlwaysStartsTheAppAgain(t *testing.T) {
	h := newHarness(t)
	h.addApp("paperless")
	dest := h.localDest("local", "/mnt/b")
	j, _ := h.svc.CreateJob(JobInput{Name: "Docs", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Apps: []AppSource{{Slug: "paperless", Consistency: ConsistencyStop}}}})
	h.fr.Fail = func(c hostexec.Cmd, sub string) *hostexec.Answer {
		if sub == "backup" {
			return &hostexec.Answer{ExitCode: 1, Stderr: "Fatal: unable to open repository: connection refused"}
		}
		return nil
	}
	job, _ := h.svc.StartRun("user:a", j.ID, TriggerManual, nil)
	rec := h.wait(job)
	if rec.GetString("status") != "failed" {
		t.Fatalf("status %s", rec.GetString("status"))
	}
	calls := h.composeCalls()
	if len(calls) != 2 || !strings.HasSuffix(calls[0], " stop") || !strings.HasSuffix(calls[1], " start") || !strings.Contains(calls[0], "-p paperless --project-directory") {
		t.Fatalf("compose calls %q", calls)
	}
	if len(h.ex.calls) != 0 {
		t.Error("stop mode must not dump")
	}
	runs, _ := h.svc.Runs(j.ID, 5)
	if runs[0].Status != "failed" || !strings.Contains(runs[0].Error, "reach") {
		t.Errorf("plain-words error expected: %+v", runs[0])
	}
}

func TestOneDestinationFailingDoesNotStopTheOther(t *testing.T) {
	h := newHarness(t)
	good := h.localDest("good", "/mnt/good")
	bad := h.localDest("bad", "/mnt/bad")
	j, _ := h.svc.CreateJob(JobInput{Name: "Both", Destinations: []string{good, bad}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Folders: []string{"/mnt/data/docs"}}})
	h.fr.Fail = func(c hostexec.Cmd, sub string) *hostexec.Answer {
		_, _, _ = parseRestic(c.Args)
		loc, _, _ := parseRestic(c.Args)
		if loc == "/host/mnt/bad" && sub == "backup" {
			return &hostexec.Answer{ExitCode: 1, Stderr: "Fatal: no space left on device"}
		}
		return nil
	}
	job, _ := h.svc.StartRun("user:a", j.ID, TriggerManual, nil)
	if rec := h.wait(job); rec.GetString("status") != "succeeded" {
		t.Fatalf("one destination worked, so the job did: %s", rec.GetString("error"))
	}
	runs, _ := h.svc.Runs(j.ID, 5)
	byDest := map[string]RunView{}
	for _, r := range runs {
		byDest[r.Destination] = r
	}
	if byDest[good].Status != "succeeded" || byDest[bad].Status != "failed" || !strings.Contains(byDest[bad].Error, "full") {
		t.Errorf("runs %+v", byDest)
	}
}

func TestSchedulerCatchesUpWhenTheDiskComesBack(t *testing.T) {
	h := newHarness(t)
	h.disks.set(Disk{Serial: "SN1", Mount: "/mnt/usb1"})
	d, err := h.svc.CreateDestination(context.Background(), "t", DestinationInput{Name: "usb", Kind: KindUSB, Config: DestConfig{DiskSerial: "SN1"}})
	if err != nil {
		t.Fatal(err)
	}
	j, _ := h.svc.CreateJob(JobInput{Name: "Docs", Destinations: []string{d.ID}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Folders: []string{"/mnt/data/docs"}}})
	sc := NewScheduler(h.svc, SchedulerOptions{})
	ctx := context.Background()

	// The job was just created; nothing is due until its next 02:00 passes.
	sc.Tick(ctx)
	if len(h.resticCalls("backup")) != 0 {
		t.Fatal("ran before its time")
	}
	// The next 02:00 has passed, but the disk is gone: no run, no failure.
	h.advance(26 * time.Hour)
	h.disks.set()
	sc.Tick(ctx)
	if runs, _ := h.svc.Runs(j.ID, 5); len(runs) != 0 {
		t.Fatalf("a missing disk must not produce a run: %+v", runs)
	}
	jl, _ := h.svc.ListJobs()
	var waiting bool
	for _, jj := range jl {
		if jj.ID == j.ID {
			waiting = jj.Status.Destinations[0].Waiting
		}
	}
	if !waiting {
		t.Error("the job should say it waits for the disk")
	}
	// Two days later the disk is back: the missed run is caught up, once.
	h.advance(40 * time.Hour)
	h.disks.set(Disk{Serial: "SN1", Mount: "/mnt/usb1"})
	sc.Tick(ctx)
	h.idle()
	runs, _ := h.svc.Runs(j.ID, 5)
	if len(runs) != 1 || runs[0].Trigger != TriggerCatchUp || runs[0].Status != "succeeded" {
		t.Fatalf("runs %+v", runs)
	}
	sc.Tick(ctx)
	h.idle()
	if runs, _ := h.svc.Runs(j.ID, 5); len(runs) != 1 {
		t.Errorf("caught up twice: %d", len(runs))
	}
}

func TestSchedulerStartsMonthlyChecks(t *testing.T) {
	h := newHarness(t)
	dest := h.localDest("local", "/mnt/b")
	j, _ := h.svc.CreateJob(JobInput{Name: "Docs", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"}, Sources: Sources{Folders: []string{"/mnt/d"}}})
	job, _ := h.svc.StartRun("t", j.ID, TriggerManual, nil)
	h.wait(job)
	sc := NewScheduler(h.svc, SchedulerOptions{})
	sc.Tick(context.Background()) // never checked: due
	for {
		busy := false
		recs, _ := h.app.FindAllRecords("jobs")
		for _, r := range recs {
			if s := r.GetString("status"); s == "queued" || s == "running" {
				busy = true
			}
		}
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.idle()
	checks := h.resticCalls("check")
	if len(checks) != 1 || !hasArg(checks[0], "--read-data-subset=5%") {
		t.Fatalf("check calls %q", checks)
	}
	ds, _ := h.svc.ListDestinations(context.Background())
	if ds[0].LastCheck == nil || !ds[0].LastCheck.OK || ds[0].Usage == nil {
		t.Errorf("destination %+v", ds[0])
	}
	sc.Tick(context.Background())
	time.Sleep(50 * time.Millisecond)
	h.idle()
	if len(h.resticCalls("check")) != 1 {
		t.Error("checked again right away")
	}
}

func TestCoverageListsWhatNoJobIncludes(t *testing.T) {
	h := newHarness(t)
	h.addApp("immich")
	h.addApp("paperless")
	h.svc.o.Folders = folderList{{Name: "Photos", Path: "/mnt/data/photos"}, {Name: "Media", Path: "/mnt/data/media"}}
	dest := h.localDest("local", "/mnt/b")
	if _, err := h.svc.CreateJob(JobInput{Name: "J", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Apps: []AppSource{{Slug: "immich"}}, Folders: []string{"/mnt/data"}}}); err != nil {
		t.Fatal(err)
	}
	c, err := h.svc.Coverage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c.Uncovered != 1 {
		t.Fatalf("a folder below a backed-up folder is covered; only paperless is not: %+v", c)
	}
	if err := h.svc.SetIgnored("app", "paperless", true); err != nil {
		t.Fatal(err)
	}
	if c, _ := h.svc.Coverage(context.Background()); c.Uncovered != 0 {
		t.Errorf("ignored: %+v", c)
	}
	if err := h.svc.SetIgnored("app", "paperless", false); err != nil {
		t.Fatal(err)
	}
	if c, _ := h.svc.Coverage(context.Background()); c.Uncovered != 1 {
		t.Errorf("un-ignored: %+v", c)
	}
}

type folderList []FolderInfo

func (f folderList) Folders(context.Context) ([]FolderInfo, error) { return f, nil }

func TestPreUpdateBackupAndRollbackRestore(t *testing.T) {
	h := newHarness(t)
	h.addApp("immich")
	dest := h.localDest("local", "/mnt/b")
	var logs []string
	logf := func(f string, a ...any) { logs = append(logs, f) }

	rp, err := h.svc.Before(context.Background(), "immich", logf)
	if err != nil || !strings.HasPrefix(rp, dest+":") {
		t.Fatalf("restore point %q: %v", rp, err)
	}
	b := h.resticCalls("backup")
	if len(b) != 1 || !hasArg(b[0], "--tag", "pre-update", "--tag", "app:immich") {
		t.Fatalf("backup %q", b)
	}
	if f := h.resticCalls("forget"); len(f) != 1 || !hasArg(f[0], "--tag", "pre-update,app:immich") && hasArg(f[0], "--keep-last", "3") {
		t.Errorf("forget %q", f)
	}
	if len(h.ex.calls) != 1 {
		t.Errorf("the database should be dumped first: %d exec calls", len(h.ex.calls))
	}

	// Rollback: the app is stopped, files come back, the dump is loaded into the running database, then the app starts.
	h.fr.OnRestore = func(target string, includes []string) {
		_ = os.MkdirAll(h.svc.stagingDir("immich"), 0o700)
		_ = os.WriteFile(filepath.Join(h.svc.stagingDir("immich"), "database.postgres.dump"), []byte(pgDump), 0o600)
	}
	before := len(h.composeCalls())
	if err := h.svc.Restore(context.Background(), "immich", rp, func(string, ...any) {}); err != nil {
		t.Fatal(err)
	}
	cc := h.composeCalls()[before:]
	if len(cc) != 3 || !strings.HasSuffix(cc[0], " stop") || !strings.HasSuffix(cc[1], " start database") || !strings.HasSuffix(cc[2], " start") {
		t.Fatalf("compose calls %q", cc)
	}
	rs := h.resticCalls("restore")
	if len(rs) != 1 || !hasArg(rs[0], "--target", "/") {
		t.Fatalf("restore %q", rs)
	}
	if len(h.ex.stdin) != 1 || h.ex.stdin[0] != pgDump {
		t.Errorf("the dump was not loaded: %q", h.ex.stdin)
	}
	if h.ex.calls[len(h.ex.calls)-1].Opts.Cmd[0] != "psql" {
		t.Errorf("import command %+v", h.ex.calls[len(h.ex.calls)-1].Opts.Cmd)
	}
	if _, err := os.Stat(h.svc.stagingDir("immich")); err == nil {
		t.Error("restored dumps should be removed")
	}
}

func TestPreUpdateWithoutDestinationLetsTheUpdateGoOn(t *testing.T) {
	h := newHarness(t)
	h.addApp("immich")
	rp, err := h.svc.Before(context.Background(), "immich", func(string, ...any) {})
	if rp != "" || err != nil {
		t.Fatalf("%q %v", rp, err)
	}
	h.disks.set()
	if _, err := h.svc.CreateDestination(context.Background(), "t", DestinationInput{Name: "u", Kind: KindUSB, Config: DestConfig{DiskSerial: "S"}}); err == nil {
		t.Fatal("no disk")
	}
}

func TestPreUpdateFailureStopsTheUpdate(t *testing.T) {
	h := newHarness(t)
	h.addApp("immich")
	h.localDest("local", "/mnt/b")
	h.ex.exit = 1 // the dump fails
	if _, err := h.svc.Before(context.Background(), "immich", func(string, ...any) {}); err == nil {
		t.Fatal("a failed backup must stop the update")
	}
}

func TestRestorePointsBrowseAndRestoreFiles(t *testing.T) {
	h := newHarness(t)
	dest := h.localDest("local", "/mnt/b")
	j, _ := h.svc.CreateJob(JobInput{Name: "J", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"}, Sources: Sources{Folders: []string{"/mnt/data/docs"}}})
	job, _ := h.svc.StartRun("t", j.ID, TriggerManual, nil)
	h.wait(job)

	pts, err := h.svc.RestorePoints(context.Background(), "t", dest, "folder:/mnt/data/docs")
	if err != nil || len(pts) != 1 || pts[0].Source != "folder:/mnt/data/docs" || pts[0].Job != j.ID || pts[0].Paths[0] != "/mnt/data/docs" {
		t.Fatalf("%v %+v", err, pts)
	}
	top, err := h.svc.Browse(context.Background(), "t", dest, pts[0].ID, "")
	if err != nil || len(top) != 1 || top[0].Path != "/mnt/data/docs" {
		t.Fatalf("top %v %+v", err, top)
	}
	files, err := h.svc.Browse(context.Background(), "t", dest, pts[0].ID, "/mnt/data/docs")
	if err != nil || len(files) != 3 || files[0].Type != "dir" || !strings.HasPrefix(files[1].Path, "/mnt/data/docs/") {
		t.Fatalf("files %v %+v", err, files)
	}
	if ls := h.resticCalls("ls"); !hasArg(ls[len(ls)-1], pts[0].ID, "/host/mnt/data/docs") {
		t.Errorf("ls %q", ls)
	}
	if _, err := h.svc.Browse(context.Background(), "t", dest, pts[0].ID, "/mnt/../etc"); err == nil {
		t.Error("an unclean path must be refused")
	}

	// Putting files back in place needs the typed confirmation; another folder does not.
	var inv *Invalid
	if _, err := h.svc.StartRestoreFiles("t", RestoreRequest{Destination: dest, Snapshot: pts[0].ID, Paths: []string{"/mnt/data/docs/readme.txt"}}); !errors.As(err, &inv) {
		t.Fatalf("in-place restore without confirmation: %v", err)
	}
	if _, err := h.svc.StartRestoreFiles("t", RestoreRequest{Destination: dest, Snapshot: pts[0].ID, Paths: []string{"/mnt/*"}, Target: "/mnt/out"}); !errors.As(err, &inv) {
		t.Fatalf("patterns must be refused: %v", err)
	}
	rj, err := h.svc.StartRestoreFiles("t", RestoreRequest{Destination: dest, Snapshot: pts[0].ID, Paths: []string{"/mnt/data/docs/readme.txt"}, Confirm: "overwrite"})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(rj)
	rj, err = h.svc.StartRestoreFiles("t", RestoreRequest{Destination: dest, Snapshot: pts[0].ID, Paths: []string{"/mnt/data/docs"}, Target: "/mnt/out"})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(rj)
	rs := h.resticCalls("restore")
	if len(rs) != 2 || !hasArg(rs[0], "--target", "/", "--include", "/host/mnt/data/docs/readme.txt") || !hasArg(rs[1], pts[0].ID+":/host/mnt/data", "--target", "/host/mnt/out", "--include", "/docs") {
		t.Fatalf("restore argv %q", rs)
	}
	// Several items into one folder: one restic call each, each from its own parent folder, so each lands directly in the target.
	rj, err = h.svc.StartRestoreFiles("t", RestoreRequest{Destination: dest, Snapshot: pts[0].ID, Paths: []string{"/mnt/data/docs/readme.txt", "/mnt/data/docs"}, Target: "/mnt/out"})
	if err != nil {
		t.Fatal(err)
	}
	h.wait(rj)
	rs = h.resticCalls("restore")
	if len(rs) != 4 || !hasArg(rs[2], pts[0].ID+":/host/mnt/data/docs", "--target", "/host/mnt/out", "--include", "/readme.txt") || !hasArg(rs[3], pts[0].ID+":/host/mnt/data", "--target", "/host/mnt/out", "--include", "/docs") {
		t.Fatalf("restore argv %q", rs)
	}
}

func TestDownloadStreamsAFileAndAZippedFolder(t *testing.T) {
	h := newHarness(t)
	dest := h.localDest("local", "/mnt/b")
	j, _ := h.svc.CreateJob(JobInput{Name: "J", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"}, Sources: Sources{Folders: []string{"/mnt/data/docs"}}})
	job, _ := h.svc.StartRun("t", j.ID, TriggerManual, nil)
	h.wait(job)
	pts, _ := h.svc.RestorePoints(context.Background(), "t", dest, "")

	var buf bytes.Buffer
	var name, ct string
	w := func(n, c string) io.Writer { name, ct = n, c; return &buf }
	if err := h.svc.Download(context.Background(), "t", dest, pts[0].ID, "/mnt/data/docs/readme.txt", w); err != nil {
		t.Fatal(err)
	}
	if name != "readme.txt" || !strings.Contains(buf.String(), "restored from /host/mnt/data/docs/readme.txt") {
		t.Errorf("file download %q %q", name, buf.String())
	}
	buf.Reset()
	if err := h.svc.Download(context.Background(), "t", dest, pts[0].ID, "/mnt/data/docs/documents", w); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil || name != "documents.zip" || ct != "application/zip" {
		t.Fatalf("zip %v %q %q", err, name, ct)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if !slices.Contains(names, "documents/sample.txt") {
		t.Errorf("zip entries %q", names)
	}
	// Streamed by restic from the parent folder, so the archive names start at the folder and nothing is unpacked first.
	dumps := h.resticCalls("dump")
	if len(dumps) != 2 || !hasArg(dumps[1], "--archive", "zip", pts[0].ID+":/host/mnt/data/docs", "/documents") {
		t.Errorf("dump argv %q", dumps)
	}
	if len(h.resticCalls("restore")) != 0 {
		t.Error("a download unpacked into a scratch folder")
	}
	if err := h.svc.Download(context.Background(), "t", dest, pts[0].ID, "/mnt/data/docs/nothing", w); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing = %v", err)
	}
}

// A job's folder that is a record of the folders collection is stored by id and follows the folder to wherever its
// disk is mounted; the job reads it back as a path, and a folder that was deleted drops out.
func TestJobFoldersReferenceFolderRecordsAndFollowTheirDisk(t *testing.T) {
	h := newHarness(t)
	list := &movableFolders{{ID: "fld1", Name: "Photos", Path: "/mnt/data/photos", Available: true}}
	h.svc.o.Folders = list
	dest := h.localDest("local", "/mnt/b")
	j, err := h.svc.CreateJob(JobInput{Name: "Photos", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Folders: []string{"/mnt/data/photos/", "/srv/other"}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := j.Sources; len(got.FolderIDs) != 1 || got.FolderIDs[0] != "fld1" || len(got.Folders) != 2 {
		t.Fatalf("sources %+v", got)
	}
	rec, _ := h.svc.o.App.FindRecordById(ColJobs, j.ID)
	var stored Sources
	_ = rec.UnmarshalJSONField("sources", &stored)
	if len(stored.Folders) != 1 || stored.Folders[0] != "/srv/other" || len(stored.FolderIDs) != 1 {
		t.Fatalf("stored %+v", stored)
	}
	(*list)[0].Path = "/mnt/data2/photos"
	if v := h.svc.jobView(rec); !slices.Contains(v.Sources.Folders, "/mnt/data2/photos") || slices.Contains(v.Sources.Folders, "/mnt/data/photos") {
		t.Errorf("the folder did not follow its disk: %+v", v.Sources)
	}
	if _, err := h.svc.CreateJob(JobInput{Name: "Bad", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{FolderIDs: []string{"nope"}}}); err == nil {
		t.Error("an unknown folder id was accepted")
	}
	*list = nil
	if v := h.svc.jobView(rec); slices.Contains(v.Sources.Folders, "/mnt/data2/photos") {
		t.Errorf("a deleted folder is still listed: %+v", v.Sources)
	}
}

type movableFolders []FolderInfo

func (m *movableFolders) Folders(context.Context) ([]FolderInfo, error) { return *m, nil }

// A wrong S3 secret is a plain sentence, not a 500 with raw JSON. A real S3 server says "Access Denied" with a space.
func TestResticAccessDeniedAndJSONErrorsReadAsPlainWords(t *testing.T) {
	h := newHarness(t)
	r := Restic{Run: h.local}
	msg := `{"message_type":"exit_error","code":1,"message":"Fatal: unable to open config file: Stat: Access Denied.\ns3:http://127.0.0.1:9000/b/p"}`
	h.fr.Fail = func(c hostexec.Cmd, sub string) *hostexec.Answer { return &hostexec.Answer{ExitCode: 1, Stderr: msg} }
	err := r.Probe(context.Background(), Repo{Location: "s3:http://127.0.0.1:9000/b/p", Password: "x"}, "t")
	if !errors.Is(err, ErrAccess) {
		t.Fatalf("access denied: %v", err)
	}
	other := `{"message_type":"exit_error","code":1,"message":"Fatal: something odd\nhappened here"}`
	if got := resticMessage(other); got != "Fatal: something odd happened here" {
		t.Errorf("json message %q", got)
	}
	if got := resticMessage("first\nFatal: last line"); got != "Fatal: last line" {
		t.Errorf("text message %q", got)
	}
}

type hangingRunner struct{}

func (hangingRunner) Run(ctx context.Context, c hostexec.Cmd) (hostexec.Result, error) {
	<-ctx.Done()
	return hostexec.Result{}, ctx.Err()
}

func TestProbeGivesUpOnAnEndpointThatNeverAnswers(t *testing.T) {
	old := ConnectTimeout
	ConnectTimeout = 50 * time.Millisecond
	defer func() { ConnectTimeout = old }()
	r := Restic{Run: hangingRunner{}}
	err := r.Probe(context.Background(), Repo{Location: "s3:http://127.0.0.1:9/b", Password: "x"}, "t")
	if !errors.Is(err, ErrUnreachable) || !strings.Contains(Plain(err), "could not reach") {
		t.Errorf("probe of a silent endpoint: %v / %q", err, Plain(err))
	}
	if err := r.Init(context.Background(), Repo{Location: "s3:http://127.0.0.1:9/b", Password: "x"}, "t"); !errors.Is(err, ErrUnreachable) {
		t.Errorf("init of a silent endpoint: %v", err)
	}
}

// A database folder inside the app's own directory is excluded, so it is not copied live next to its dump.
func TestDumpedDatabaseFolderInsideTheAppDirectoryIsExcluded(t *testing.T) {
	h := newHarness(t)
	h.addApp("inside")
	inside := filepath.Join(h.root, "apps", "inside", "pgdata")
	d := h.eng.details["inside-database"]
	d.Mounts = []docker.Mount{{Type: "bind", Source: inside, Destination: "/var/lib/postgresql/data"}}
	h.eng.details["inside-database"] = d
	dest := h.localDest("local", "/mnt/b")
	j, err := h.svc.CreateJob(JobInput{Name: "Nightly", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Apps: []AppSource{{Slug: "inside"}}}})
	if err != nil {
		t.Fatal(err)
	}
	job, err := h.svc.StartRun("user:a", j.ID, TriggerManual, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.wait(job); rec.GetString("status") != "succeeded" {
		t.Fatalf("job %s: %s", rec.GetString("status"), rec.GetString("error"))
	}
	var app []string
	for _, c := range h.resticCalls("backup") {
		if hasArg(c, "--tag", "app:inside") {
			app = c
		}
	}
	if !hasArg(app, "--exclude", h.svc.hostPath(inside)) {
		t.Errorf("the database folder inside the app directory should be excluded: %q", app)
	}
}

// After an automatic rollback the containers run from pinned image IDs. The database must still be recognised, or a
// restore would skip the dump.
func TestDatabaseIsFoundAlsoWhenTheContainerRunsFromAnImageID(t *testing.T) {
	h := newHarness(t)
	h.addApp("pinned")
	d := h.eng.details["pinned-database"]
	d.Config.Image = "sha256:0cefaabd882e"
	h.eng.details["pinned-database"] = d
	h.eng.images = []docker.Image{{ID: "sha256:0cefaabd882e", RepoTags: []string{"postgres:16-alpine"}}}
	p, err := h.svc.planApp(context.Background(), "pinned", ConsistencyLive, ConsistencyLive)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.DBs) != 1 || p.DBs[0].Kind != DBPostgres {
		t.Errorf("databases %+v", p.DBs)
	}
}

// The scheduler's integrity check may hold the repository while a manual run opens it: the run waits instead of
// failing with "locked by another backup".
func TestResticWaitsForLocksAndProbesWithoutOne(t *testing.T) {
	h := newHarness(t)
	r := Restic{Run: h.local}
	_ = r.Probe(context.Background(), Repo{Location: "/host/x", Password: "x"}, "t")
	_, _ = r.Backup(context.Background(), Repo{Location: "/host/x", Password: "x"}, "t", BackupSpec{Paths: []string{"/host/a"}})
	var cat, backup []string
	for _, c := range h.local.Calls() {
		if c.Name != "restic" {
			continue
		}
		if slices.Contains(c.Args, "cat") {
			cat = c.Args
		}
		if slices.Contains(c.Args, "backup") {
			backup = c.Args
		}
	}
	if !slices.Contains(cat, "--no-lock") || slices.Contains(cat, "--retry-lock") {
		t.Errorf("probe argv %q", cat)
	}
	if !hasArg(backup, "--retry-lock", LockWait) {
		t.Errorf("backup argv %q", backup)
	}
}

func TestPlainWordsFollowTheKindOfStorage(t *testing.T) {
	h := newHarness(t)
	r := Restic{Run: h.local}
	// A restic failure carries the kind of its repository, judged from the location.
	for loc, c := range map[string]struct{ stderr, has, not string }{
		"sftp:u@h:/bk":       {"Fatal: ssh: handshake failed: Permission denied (publickey)", "refused Yard's login", "access key"},
		"s3:https://x/b":     {"Fatal: The Access Key Id you provided does not exist. InvalidAccessKeyId", "access key", "login"},
		"/host/mnt/usb/yard": {"Fatal: unable to open: permission denied (publickey", "not allowed to write", "access key"},
	} {
		stderr := c.stderr
		h.fr.Fail = func(hostexec.Cmd, string) *hostexec.Answer { return &hostexec.Answer{ExitCode: 1, Stderr: stderr} }
		err := r.Probe(context.Background(), Repo{Location: loc, Password: "x"}, "t")
		if !errors.Is(err, ErrAccess) || !strings.Contains(Plain(err), c.has) || strings.Contains(Plain(err), c.not) {
			t.Errorf("%s: %v / %q", loc, err, Plain(err))
		}
	}
	// A caller that knows the destination's kind overrides it.
	for kind, has := range map[string]string{KindSFTP: "server", KindUSB: "disk", KindLocal: "folder", KindS3: "storage"} {
		if got := PlainFor(kind, ErrUnreachable); !strings.Contains(got, has) {
			t.Errorf("%s unreachable: %q", kind, got)
		}
	}
	if got := PlainFor(KindUSB, ErrNoSpace); !strings.Contains(got, "backup disk is full") {
		t.Errorf("usb full: %q", got)
	}
}

// A scheduled run that fails is tried again after a growing pause (15 min, 30 min, …), not at every look, and the next
// scheduled moment starts it at once.
func TestSchedulerBacksOffAfterAFailedRun(t *testing.T) {
	h := newHarness(t)
	dest := h.localDest("local", "/mnt/b")
	j, _ := h.svc.CreateJob(JobInput{Name: "Docs", Destinations: []string{dest}, Schedule: Schedule{Kind: "daily", Time: "02:00"},
		Sources: Sources{Folders: []string{"/mnt/data/docs"}}})
	h.fr.Fail = func(_ hostexec.Cmd, sub string) *hostexec.Answer {
		if sub == "backup" {
			return &hostexec.Answer{ExitCode: 1, Stderr: "Fatal: unable to open repository"}
		}
		return nil
	}
	sc := NewScheduler(h.svc, SchedulerOptions{})
	ctx := context.Background()
	runs := func() int {
		h.idle()
		r, _ := h.svc.Runs(j.ID, 50)
		return len(r)
	}
	// Past the next 02:00, at a quiet hour so the next 02:00 stays far away.
	now := h.now()
	h.advance(time.Date(now.Year(), now.Month(), now.Day()+1, 3, 0, 0, 0, now.Location()).Sub(now))
	sc.Tick(ctx)
	if runs() != 1 {
		t.Fatalf("runs %d, want the scheduled one", runs())
	}
	for _, step := range []struct {
		wait time.Duration
		want int
	}{
		{time.Minute, 1},      // not again at the next look
		{13 * time.Minute, 1}, // 14 minutes after the failure: still waiting
		{2 * time.Minute, 2},  // 16 minutes: the first retry
		{20 * time.Minute, 2}, // 20 minutes after the second failure: waits for 30
		{11 * time.Minute, 3}, // 31 minutes: the second retry
		{50 * time.Minute, 3}, // the third pause is an hour
		{11 * time.Minute, 4},
	} {
		h.advance(step.wait)
		sc.Tick(ctx)
		if got := runs(); got != step.want {
			t.Fatalf("after %v more: %d runs, want %d", step.wait, got, step.want)
		}
	}
	// The next scheduled moment is a new run and starts at once, whatever the pause.
	h.fr.Fail = nil
	h.advance(24 * time.Hour)
	sc.Tick(ctx)
	if runs() != 5 {
		t.Fatalf("the next 02:00 did not start a run: %d", runs())
	}
	if r, _ := h.svc.Runs(j.ID, 1); r[0].Status != "succeeded" {
		t.Errorf("last run %s", r[0].Status)
	}
}

func TestRetryAfter(t *testing.T) {
	for n, want := range map[int]time.Duration{1: 15 * time.Minute, 2: 30 * time.Minute, 3: time.Hour, 5: 4 * time.Hour, 6: 6 * time.Hour, 10: 6 * time.Hour} {
		if got := retryAfter(n); got != want {
			t.Errorf("retryAfter(%d) = %v, want %v", n, got, want)
		}
	}
}
