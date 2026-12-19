// @file guard_test.go
// @description The missing-disk check at every deploy entry point: create and edit answer 409 naming the disk and change nothing; retry and reconfigure refuse with the same error.
package deploy

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"yard/internal/diskguard"
	"yard/internal/jobs"
)

// missingUnder reports data1 missing for any path under /mnt/data.
func missingUnder(paths []string) []string {
	for _, p := range paths {
		if strings.HasPrefix(p, "/mnt/data/") {
			return []string{"data1"}
		}
	}
	return nil
}

const want409 = "Disk data1 is not ready. Connect it, then try again."

func TestCreateAnswers409WhenADiskIsMissing(t *testing.T) {
	h := newHarness(t)
	h.svc.opts.DiskGuard = missingUnder
	res := h.do("POST", "/api/yard/apps", h.admin, driftRequest())
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), want409) {
		t.Fatalf("create = %d %s", res.Code, res.Body)
	}
	if _, exists := h.svc.State("drift"); exists {
		t.Error("an app record was made")
	}
	if h.hostExists("/srv/yard/apps/drift/data") || len(h.argv()) != 0 {
		t.Error("something was created or run")
	}
}

func TestEditRetryAndReconfigureRefuseWhileADiskIsMissing(t *testing.T) {
	h := newHarness(t)
	out := h.as(t, "POST", "/api/yard/apps", driftRequest(), http.StatusAccepted)
	h.await(t, out)
	before := len(h.argv())
	h.svc.opts.DiskGuard = missingUnder

	res := h.do("PUT", "/api/yard/apps/drift/compose", h.admin, map[string]any{"compose": driftCompose, "env": driftRequest()["env"], "folders": []string{}})
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), want409) {
		t.Fatalf("edit = %d %s", res.Code, res.Body)
	}
	if err := h.svc.Reconfigure(context.Background(), &jobs.Job{}, "jelle", "drift", Change{}); !isMissing(err) || err.Error() != want409 {
		t.Errorf("reconfigure: %v", err)
	}
	h.svc.setState("drift", StateFailed)
	if _, _, err := h.svc.Retry(context.Background(), "jelle", "127.0.0.1", "drift"); !isMissing(err) {
		t.Errorf("retry: %v", err)
	}
	if got, _ := h.svc.State("drift"); got != StateFailed {
		t.Errorf("retry changed the state to %s", got)
	}
	if len(h.argv()) != before {
		t.Error("docker was run")
	}
}

func isMissing(err error) bool {
	_, ok := diskguard.As(err)
	return ok
}
