//go:build realrestic

// @file azure_real_test.go
// @description Azure Blob Storage destinations against a real restic 0.19.1 and the Azurite emulator (not part of `make check`): init that creates the container, backups, retention and prune, restore, the monthly check, the test of a saved destination, opening a repository with the recovery key, a SAS token with and without write rights, and the sentences for a wrong key, a missing container and a dead address, all through Yard's own destination code. Run with scripts/azurite-test.sh, which starts Azurite and sets the variables below.
//
// What the emulator needs that Azure does not, and nothing else is bent: restic must trust Azurite's test certificate
// (restic's own --cacert, added by a wrapper script), and Azurite refuses the empty x-ms-access-tier header that restic
// sends when no tier is chosen, so the wrapper also passes `-o azure.access-tier=Hot` (restic's documented option).
// Yard itself never sets a tier, and the test checks that the audited command lines of Yard's calls carry none.
package backups

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yard/internal/hostexec"
	"yard/internal/secrets"
)

type azuriteEnv struct{ restic, suffix, ca, account, key string }

func azurite(t *testing.T) azuriteEnv {
	e := azuriteEnv{os.Getenv("YARD_REAL_RESTIC"), os.Getenv("YARD_AZURITE_SUFFIX"), os.Getenv("YARD_AZURITE_CA"), os.Getenv("YARD_AZURITE_ACCOUNT"), os.Getenv("YARD_AZURITE_KEY")}
	if e.restic == "" || e.suffix == "" || e.ca == "" || e.account == "" || e.key == "" {
		t.Skip("YARD_REAL_RESTIC, YARD_AZURITE_SUFFIX, YARD_AZURITE_CA, YARD_AZURITE_ACCOUNT and YARD_AZURITE_KEY are not set (scripts/azurite-test.sh sets them)")
	}
	return e
}

// accountSAS signs an account SAS token for Blob (services b; resource types container and object) the way Azure's portal does.
func accountSAS(t *testing.T, e azuriteEnv, perms string) string {
	t.Helper()
	key, err := base64.StdEncoding.DecodeString(e.key)
	if err != nil {
		t.Fatal(err)
	}
	const sv = "2022-11-02"
	start := time.Now().UTC().Add(-5 * time.Minute).Format("2006-01-02T15:04:05Z")
	exp := time.Now().UTC().Add(24 * time.Hour).Format("2006-01-02T15:04:05Z")
	toSign := strings.Join([]string{e.account, perms, "b", "sco", start, exp, "", "https", sv, ""}, "\n") + "\n"
	m := hmac.New(sha256.New, key)
	m.Write([]byte(toSign))
	q := url.Values{"sv": {sv}, "ss": {"b"}, "srt": {"sco"}, "sp": {perms}, "st": {start}, "se": {exp}, "spr": {"https"}, "sig": {base64.StdEncoding.EncodeToString(m.Sum(nil))}}
	return q.Encode()
}

func otherRecoveryKey(t *testing.T) string {
	t.Helper()
	b, err := secrets.New(bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return b.RecoveryKey()
}

func TestRealAzurite(t *testing.T) {
	e := azurite(t)
	h := newHarness(t)
	ctx := context.Background()

	wrapper := filepath.Join(t.TempDir(), "restic")
	script := fmt.Sprintf("#!/bin/sh\nexec %q --cacert %q -o azure.access-tier=Hot \"$@\"\n", e.restic, e.ca)
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	var lines []string
	local := hostexec.NewLocal(hostexec.Options{Allow: hostexec.Allowlist{"restic": {Path: wrapper}}, Audit: func(r hostexec.AuditRecord) { lines = append(lines, r.Line) }})
	box := t.TempDir()
	h.svc.o.Local, h.svc.restic.Run, h.svc.o.HostRoot = local, local, box
	h.withHostFS()
	old := ConnectTimeout
	ConnectTimeout = 8 * time.Second
	defer func() { ConnectTimeout = old }()

	docs := filepath.Join(box, "mnt/data/docs")
	if err := os.MkdirAll(filepath.Join(docs, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(docs, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("readme.txt", "hello azure\n")
	write("sub/data.bin", strings.Repeat("0123456789abcdef", 8192))

	container := fmt.Sprintf("yard-real-%d", time.Now().Unix())
	in := func(name string, c Credentials, mods ...func(*DestinationInput)) DestinationInput {
		d := DestinationInput{Name: name, Kind: KindAzure, Credentials: c,
			Config: DestConfig{Account: e.account, Container: container, Folder: "home", EndpointSuffix: e.suffix, CustomEndpoint: e.suffix != "" && e.suffix != AzureDefaultSuffix}}
		for _, m := range mods {
			m(&d)
		}
		return d
	}

	// 1. A key: the container does not exist, so init creates it (restic's own behaviour), and the repository is ready.
	dest, err := h.svc.CreateDestination(ctx, "t", in("Azure key", Credentials{AccountKey: e.key}))
	if err != nil {
		t.Fatalf("create with a key: %v", err)
	}
	t.Logf("created %s at %s (container %s did not exist before)", dest.Name, dest.Address, container)

	// 2. A job backs a folder up twice with a retention of one restore point a day: two runs, the first is forgotten and pruned.
	job, err := h.svc.CreateJob(JobInput{Name: "Docs", Destinations: []string{dest.ID}, Schedule: Schedule{Kind: "daily", Time: "03:00"},
		Sources: Sources{Folders: []string{"/mnt/data/docs"}}, Retention: &Retention{Daily: 1}})
	if err != nil {
		t.Fatal(err)
	}
	run := func() string {
		j, err := h.svc.StartRun("t", job.ID, TriggerManual, nil)
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-h.jobs.Done(j.ID):
		case <-time.After(3 * time.Minute):
			t.Fatal("the run did not finish")
		}
		rec, _ := h.app.FindRecordById("jobs", j.ID)
		if rec.GetString("status") != "succeeded" {
			t.Fatalf("run: %s\n%s", rec.GetString("error"), readLog(t, h, j.ID))
		}
		return readLog(t, h, j.ID)
	}
	run()
	write("readme.txt", "hello azure, changed\n")
	write("new.txt", "second snapshot\n")
	log2 := run()
	pts, err := h.svc.RestorePoints(ctx, "t", dest.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	folderPts := 0
	for _, p := range pts {
		if strings.Contains(p.Source, "folder:") {
			folderPts++
		}
	}
	if folderPts != 1 {
		t.Errorf("retention (daily 1) must leave one restore point of the folder after two runs, got %d (%+v)\nlog:\n%s", folderPts, pts, log2)
	}
	t.Logf("restore points after two runs and forget/prune: %d (folder: %d)", len(pts), folderPts)

	// 3. Restore to another folder and compare every byte.
	var snap string
	for _, p := range pts {
		if strings.Contains(p.Source, "folder:") {
			snap = p.ID
		}
	}
	rj, err := h.svc.StartRestoreFiles("t", RestoreRequest{Destination: dest.ID, Snapshot: snap, Paths: []string{"/mnt/data/docs"}, Target: "/mnt/out"})
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.wait(rj); rec.GetString("status") != "succeeded" {
		t.Fatalf("restore: %s\n%s", rec.GetString("error"), readLog(t, h, rj.ID))
	}
	for _, f := range []string{"readme.txt", "new.txt", "sub/data.bin"} {
		want, _ := os.ReadFile(filepath.Join(docs, f))
		got, err := os.ReadFile(filepath.Join(box, "mnt/out/docs", f))
		if err != nil || string(got) != string(want) {
			t.Errorf("restored %s differs: %v (%d bytes, want %d)", f, err, len(got), len(want))
		}
	}

	// 4. The monthly check reads part of the data back, and the saved destination tests green.
	cj, err := h.svc.StartCheck("t", dest.ID, 100)
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.wait(cj); rec.GetString("status") != "succeeded" {
		t.Fatalf("check: %s\n%s", rec.GetString("error"), readLog(t, h, cj.ID))
	}
	if err := h.svc.TestDestination(ctx, "t", dest.ID); err != nil {
		t.Errorf("test of the saved destination: %v", err)
	}

	// 5. "A new box": only the recovery key and the connection details. Yard's own settings are backed up like any job.
	h.svc.attachSystemJob(dest.ID)
	sys, _ := h.app.FindFirstRecordByData(ColJobs, "system", true)
	sj, err := h.svc.StartRun("t", sys.Id, TriggerManual, nil)
	if err != nil {
		t.Fatal(err)
	}
	if rec := h.wait(sj); rec.GetString("status") != "succeeded" {
		t.Fatalf("settings backup: %s\n%s", rec.GetString("error"), readLog(t, h, sj.ID))
	}
	rec := RecoverInput{RecoveryKey: h.box.RecoveryKey(), Destination: in("recovery", Credentials{AccountKey: e.key})}
	if got, err := h.svc.RecoverList(ctx, rec); err != nil || len(got) != 1 || got[0].Source != "settings" {
		t.Errorf("recover with the key: %v %+v", err, got)
	}
	// ...and not with another box's key.
	badRec := rec
	badRec.RecoveryKey = otherRecoveryKey(t)
	if _, err := h.svc.RecoverList(ctx, badRec); !errors.Is(err, ErrWrongPassword) {
		t.Errorf("another recovery key must not open it: %v", err)
	}

	// 6. A SAS token: account-level with every right restic needs opens the same repository and may write.
	full := accountSAS(t, e, "racwdl")
	sasDest, err := h.svc.CreateDestination(ctx, "t", in("Azure SAS", Credentials{SasToken: full}))
	if err != nil {
		t.Fatalf("create with a SAS token that may do everything: %v", err)
	}
	viaKey, _ := h.svc.RestorePoints(ctx, "t", dest.ID, "")
	if got, err := h.svc.RestorePoints(ctx, "t", sasDest.ID, ""); err != nil || len(got) != len(viaKey) || len(got) == 0 {
		t.Errorf("restore points through the SAS: %v %d, through the key %d", err, len(got), len(viaKey))
	}
	// ...in a container of its own too (the SAS may create it).
	other := fmt.Sprintf("yard-sas-%d", time.Now().Unix())
	if _, err := h.svc.CreateDestination(ctx, "t", in("Azure SAS new container", Credentials{SasToken: full}, func(d *DestinationInput) { d.Config.Container = other })); err != nil {
		t.Errorf("SAS creating its container: %v", err)
	}
	// A read-and-list token opens the repository but cannot write: refused on save, with the SAS sentence.
	_, err = h.svc.CreateDestination(ctx, "t", in("Azure read only", Credentials{SasToken: accountSAS(t, e, "rl")}))
	if !errors.Is(err, ErrAzurePermission) {
		t.Errorf("read-only SAS: %v", err)
	} else {
		t.Logf("read-only SAS: %s", Plain(err))
	}
	// A token that cannot create the container, for a container that is not there.
	_, err = h.svc.CreateDestination(ctx, "t", in("Azure no container", Credentials{SasToken: accountSAS(t, e, "rl")}, func(d *DestinationInput) { d.Config.Container = "yard-nothere-" + fmt.Sprint(time.Now().Unix()) }))
	if !errors.Is(err, ErrAzureContainer) {
		t.Errorf("container missing and cannot be created: %v", err)
	} else {
		t.Logf("container: %s", Plain(err))
	}

	// 7. A wrong key and a dead address say so, in words, and nothing is saved.
	wrong := base64.StdEncoding.EncodeToString([]byte("another key, not the account's!!"))
	_, err = h.svc.CreateDestination(ctx, "t", in("Azure wrong key", Credentials{AccountKey: wrong}))
	if !errors.Is(err, ErrAccess) || errors.Is(err, ErrAzurePermission) || errors.Is(err, ErrAzureContainer) {
		t.Errorf("wrong key: %v", err)
	} else {
		t.Logf("wrong key: %s", Plain(err))
	}
	_, err = h.svc.CreateDestination(ctx, "t", in("Azure dead", Credentials{AccountKey: e.key}, func(d *DestinationInput) {
		d.Config.EndpointSuffix, d.Config.CustomEndpoint = "test.localhost:17549", true
	}))
	if !errors.Is(err, ErrUnreachable) {
		t.Errorf("dead address: %v", err)
	} else {
		t.Logf("dead address: %s", Plain(err))
	}
	if n, _ := h.app.CountRecords(ColDestinations, nil); n != 3 { // key, SAS, SAS new container
		t.Errorf("destinations stored: %d (only the three that worked)", n)
	}

	// Yard's own command lines: no secret, and no access tier.
	for _, l := range lines {
		if strings.Contains(l, e.key) || strings.Contains(l, full) || strings.Contains(l, "access-tier") || strings.Contains(l, h.svc.DerivedPassword()) {
			t.Errorf("secret or tier in a command line: %s", l)
		}
	}
	t.Logf("%d audited restic commands, none carries a key, token, password or tier", len(lines))
}
