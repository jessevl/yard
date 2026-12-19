// @file permissions_test.go
// @description Tests of who owns share files: the share account is created once with exact arguments, a folder that is still root's is handed over at the top level only, a folder someone else owns is left alone and flagged, and "make it writable" gives the whole tree to the account as an audited job. Samba serves every share as that account.
package shares

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"yard/internal/hostfs"
)

const mediaPath = "/mnt/data/Media"

var shareOwnerIDs = hostfs.Owner{UID: 990, GID: 990}

func TestShareAccountIsCreatedOnceAndServesEveryShare(t *testing.T) {
	h := newHarness(t, true)
	if _, err := h.svc.Create(context.Background(), "u", h.media()); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.Reconcile(context.Background(), "system"); err != nil {
		t.Fatal(err)
	}
	var useradds [][]string
	for _, a := range h.argv() {
		if a[0] == "useradd" {
			useradds = append(useradds, a)
		}
	}
	want := []string{"useradd", "--system", "--no-create-home", "--user-group", "--shell", "/usr/sbin/nologin", "yardshare"}
	if len(useradds) != 1 || !slices.Equal(useradds[0], want) {
		t.Errorf("useradd calls %v, want exactly %v", useradds, want)
	}
	conf := h.read(t, ConfPath)
	for _, line := range []string{"force user = yardshare", "force group = yardshare", "valid users = jelle sam", "write list = jelle"} {
		if !strings.Contains(conf, line) {
			t.Errorf("yard.conf lacks %q", line)
		}
	}
}

func TestRootsFolderIsHandedOverButSomeoneElsesIsNot(t *testing.T) {
	h := newHarness(t, true)
	ctx := context.Background()
	// Media is root's (a folder Yard made); the Time Machine folder belongs to a person (uid 1000).
	h.files.owners["/mnt/backup/TimeMachine"] = hostfs.Owner{UID: 1000, GID: 1000}
	if _, err := h.svc.Create(ctx, "u", h.media()); err != nil {
		t.Fatal(err)
	}
	tm := Input{Name: "Time Machine", Folder: fTM, Browseable: true, Access: []AccessInput{{User: h.ids["jelle"], Level: LevelWrite}}}
	v, err := h.svc.Create(ctx, "u", tm)
	if err != nil {
		t.Fatal(err)
	}
	if got := h.files.owned; len(got) != 1 || got[0] != mediaPath {
		t.Errorf("Own called for %v, want only %s", got, mediaPath)
	}
	if h.files.owners[mediaPath] != shareOwnerIDs {
		t.Errorf("Media owner %+v", h.files.owners[mediaPath])
	}
	if h.files.owners["/mnt/backup/TimeMachine"].UID != 1000 || len(h.files.trees) != 0 {
		t.Error("a folder owned by someone else was changed")
	}
	if v.Permissions != PermNeedsFix {
		t.Errorf("permissions of the foreign folder = %q, want %q", v.Permissions, PermNeedsFix)
	}
	media, _ := h.svc.List(ctx)
	for _, s := range media {
		if s.Name == "Media" && s.Permissions != PermOK {
			t.Errorf("Media permissions = %q", s.Permissions)
		}
	}
}

func TestMakeWritableGivesTheWholeTreeAsAnAuditedJob(t *testing.T) {
	h := newHarness(t, true)
	ctx := context.Background()
	h.files.owners["/mnt/backup/TimeMachine"] = hostfs.Owner{UID: 1000, GID: 1000}
	tm := Input{Name: "Time Machine", Folder: fTM, Browseable: true, Access: []AccessInput{{User: h.ids["jelle"], Level: LevelWrite}}}
	v, err := h.svc.Create(ctx, "u", tm)
	if err != nil {
		t.Fatal(err)
	}

	if rec := h.do(http.MethodPost, "/api/yard/shares/"+v.ID+"/make-writable", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a token: %d", rec.Code)
	}
	if rec := h.do(http.MethodPost, "/api/yard/shares/"+v.ID+"/make-writable", h.member, nil); rec.Code != http.StatusForbidden {
		t.Errorf("as a shares-only member: %d", rec.Code)
	}
	if len(h.files.trees) != 0 {
		t.Fatal("the tree was changed without an admin")
	}
	rec := h.do(http.MethodPost, "/api/yard/shares/"+v.ID+"/make-writable", h.admin, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("make-writable: %d %s", rec.Code, rec.Body)
	}
	job := strings.Split(strings.SplitN(rec.Body.String(), `"jobId":"`, 2)[1], `"`)[0]
	select {
	case <-h.jobs.Done(job):
	case <-time.After(10 * time.Second):
		t.Fatal("the job did not finish")
	}
	if len(h.files.trees) != 1 || h.files.trees[0] != "/mnt/backup/TimeMachine" || h.files.owners["/mnt/backup/TimeMachine"] != shareOwnerIDs {
		t.Errorf("trees %v owners %+v", h.files.trees, h.files.owners)
	}
	got, err := h.svc.Get(ctx, v.ID)
	if err != nil || got.Permissions != PermOK {
		t.Errorf("after the job: %q %v", got.Permissions, err)
	}
	audits, err := h.srv.App.FindRecordsByFilter("audit", "action = 'share.make-writable'", "", 0, 0)
	if err != nil || len(audits) != 1 || audits[0].GetString("target") != "Time Machine" {
		t.Errorf("audit %v %v", audits, err)
	}
}

func TestMakeWritableRefusesAMissingShare(t *testing.T) {
	h := newHarness(t, true)
	if rec := h.do(http.MethodPost, "/api/yard/shares/nope/make-writable", h.admin, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown share: %d", rec.Code)
	}
}
