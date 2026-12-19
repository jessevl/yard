// @file install_test.go
// @description Tests for the missing-rsync path: the plan says so once and cannot start, "Install rsync" runs apt-get as an audited job, and the next plan is clean.
package moves_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"yard/internal/hostexec"
	"yard/internal/jobs"
	"yard/internal/moves"
)

func TestMissingRsyncIsPlannedAndInstalled(t *testing.T) {
	r := newRig(t)
	r.mkfiles("/mnt/usb/Photos", map[string]string{"a.jpg": "aaa"})
	r.mkfiles("/mnt/usb/Music", map[string]string{"b.mp3": "bbb"})
	v := r.folder("Media", "DATA1", "Media")
	body := `{"kind":"copy-in","sources":["/mnt/usb/Photos","/mnt/usb/Music"],"destFolder":"` + v.ID + `"}`
	r.mu.Lock()
	r.rsyncGone = true
	r.mu.Unlock()

	m, rec := r.plan(body)
	if rec.Code != http.StatusOK || m.Plan == nil {
		t.Fatalf("plan: %d %s", rec.Code, rec.Body)
	}
	if !m.Plan.RsyncMissing || m.Plan.OK || len(m.Plan.Problems) != 1 || m.Plan.Problems[0] != moves.RsyncMissingMessage {
		t.Fatalf("plan = %+v", m.Plan)
	}
	if got := r.start(m.ID).Code; got != http.StatusConflict {
		t.Errorf("start with problems = %d", got)
	}
	rsyncRuns := 0
	for _, c := range r.exec.Calls() {
		if c.Name == "rsync" {
			rsyncRuns++
		}
	}
	if rsyncRuns != 1 {
		t.Errorf("rsync was tried %d times, want once", rsyncRuns)
	}

	rec = r.do(http.MethodPost, "/api/yard/moves/rsync/install", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("install: %d %s", rec.Code, rec.Body)
	}
	var out struct {
		JobID string `json:"jobId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	select {
	case <-r.jobs.Done(out.JobID):
	case <-time.After(5 * time.Second):
		t.Fatal("the install job did not finish")
	}
	job, err := r.app.FindRecordById(jobs.Collection, out.JobID)
	if err != nil || job.GetString("status") != string(jobs.Succeeded) || job.GetString("kind") != "move.rsync-install" {
		t.Fatalf("job = %v err %v", job, err)
	}
	var apt []string
	for _, c := range r.exec.Calls() {
		if c.Name == "apt-get" {
			apt = append(apt, strings.Join(c.Args, " "))
		}
	}
	if len(apt) != 2 || apt[0] != "update" || apt[1] != "install -y --no-install-recommends rsync" {
		t.Errorf("apt-get = %q", apt)
	}
	found := false
	for _, a := range r.audited() {
		found = found || a == "move.rsync-install"
	}
	if !found {
		t.Errorf("audit = %v", r.audited())
	}

	m, _ = r.plan(body)
	if m.Plan == nil || !m.Plan.OK || m.Plan.RsyncMissing {
		t.Fatalf("plan after the install = %+v", m.Plan)
	}
}

func TestRsyncMissingDetection(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{&hostexec.ExitError{Code: 127, Stderr: ""}, true},
		{&hostexec.ExitError{Code: 1, Stderr: "nsenter: failed to execute /usr/bin/rsync: No such file or directory"}, true},
		{&hostexec.ExitError{Code: 23, Stderr: "rsync: [sender] change_dir \"/mnt/x\" failed: No such file or directory (2)"}, false},
		{&hostexec.ExitError{Code: 23, Stderr: "rsync: permission denied (13)"}, false},
		{nil, false},
	}
	for i, c := range cases {
		if got := moves.RsyncMissing(c.err, hostexec.Result{}); got != c.want {
			t.Errorf("case %d: %v", i, got)
		}
	}
}
