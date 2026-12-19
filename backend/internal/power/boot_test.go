// @file boot_test.go
// @description Tests for the boot marker: parsing /proc, and Resume after a new boot, a failed resume and the same boot.
package power

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
)

func procFS(bootID, start string) fstest.MapFS {
	return fstest.MapFS{
		"sys/kernel/random/boot_id": {Data: []byte(bootID + "\n")},
		// The command name holds a space and a parenthesis on purpose.
		"1/stat": {Data: []byte("1 (sys (d) x) S 0 1 1 0 -1 4194560 1 2 3 4 5 6 7 8 20 0 1 0 " + start + " 1000 2 3\n")},
	}
}

func TestBootMarker(t *testing.T) {
	if got := bootMarker(procFS("abc-123", "98765")); got != "abc-123/98765" {
		t.Fatalf("marker %q", got)
	}
	if bootMarker(nil) != "" || bootMarker(fstest.MapFS{}) != "" {
		t.Fatal("marker for missing /proc")
	}
	cases := []struct {
		saved, now string
		want       bool
	}{
		{"a/1", "a/1", false}, {"a/1", "b/1", true}, {"a/1", "a/2", true}, {"", "a/1", false}, {"a/1", "", false},
	}
	for _, c := range cases {
		if newBoot(c.saved, c.now) != c.want {
			t.Errorf("newBoot(%q,%q) != %v", c.saved, c.now, c.want)
		}
	}
}

func TestNewBootResumesTheSavedList(t *testing.T) {
	h := newHarness(t, nil)
	h.svc.opts.Proc = procFS("boot-1", "100")
	if err := h.svc.RestartCleanly(context.Background(), "system", "test"); err != nil {
		t.Fatal(err)
	}
	if st, _ := h.svc.read(); st.Pending == nil || st.Pending.Boot != "boot-1/100" {
		t.Fatalf("pending %+v", st.Pending)
	}
	// Only PID 1's start time changed, as after a WSL distro restart that keeps the boot id.
	h.svc.opts.Proc = procFS("boot-1", "200")
	n := len(h.docker.log())
	h.svc.Resume(context.Background())
	if len(h.docker.log()) != n+6 {
		t.Fatalf("starts %v", h.docker.log()[n:])
	}
	if st, _ := h.svc.read(); st.Pending != nil {
		t.Fatal("pending not cleared")
	}
}

func TestFailedResumeClearsTheListAndSaysSo(t *testing.T) {
	h := newHarness(t, nil)
	h.svc.opts.Proc = procFS("boot-1", "100")
	if err := h.svc.RestartCleanly(context.Background(), "system", "test"); err != nil {
		t.Fatal(err)
	}
	h.svc.opts.Proc = procFS("boot-2", "100")
	h.docker.offline = true
	n := len(h.docker.log())
	h.svc.Resume(context.Background())
	if len(h.docker.log()) != n {
		t.Fatal("started containers with Docker down")
	}
	if st, _ := h.svc.read(); st.Pending != nil {
		t.Fatal("list still saved: Power would stay blocked")
	}
	recs, _ := h.srv.App.FindAllRecords("events")
	var found bool
	for _, r := range recs {
		found = found || (r.GetString("kind") == "host.apps_not_started" && strings.Contains(r.GetString("detail"), "Docker did not answer"))
	}
	if !found {
		t.Fatal("no activity entry")
	}
	// Power works again.
	h.docker.offline = false
	if err := h.svc.RestartCleanly(context.Background(), "system", "again"); err != nil {
		t.Fatalf("restart after a cleared list: %v", err)
	}
}

func TestSameBootStillRefusesASecondCycle(t *testing.T) {
	h := newHarness(t, nil)
	h.svc.opts.Proc = procFS("boot-1", "100")
	if err := h.svc.RestartCleanly(context.Background(), "system", "test"); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.RestartCleanly(context.Background(), "system", "second"); err != ErrInProgress {
		t.Fatalf("second cycle: %v", err)
	}
}
