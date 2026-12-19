// @file guard_test.go
// @description An update or rollback of an app whose data disk is not mounted answers 409 naming the disk, and runs nothing.
package updates

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"yard/internal/auth"
)

func TestUpdateAnswers409WhileADiskIsMissing(t *testing.T) {
	h := newFlowHarness(t)
	admin := apiUser(t, h.app, "jelle", auth.RoleAdmin)
	text := "services:\n  server:\n    image: x:1\n    volumes:\n      - ./data:/data\n      - type: bind\n        source: /mnt/data1/apps/immich/library\n        target: /library\n        bind:\n          create_host_path: false\n"
	if err := os.WriteFile(h.compose(), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	var asked []string
	h.up.o.DiskGuard = func(paths []string) []string {
		asked = paths
		for _, p := range paths {
			if strings.HasPrefix(p, "/mnt/data1/") {
				return []string{"data1"}
			}
		}
		return nil
	}
	want := "Disk data1 is not ready. Connect it, then try again."

	if _, err := h.up.StartUpdateWith(who(), "immich", LimitUpdate); err == nil || err.Error() != want {
		t.Fatalf("StartUpdate: %v (asked %v)", err, asked)
	}
	res := h.call("POST", "/api/yard/apps/immich/update", admin, "")
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), want) {
		t.Fatalf("update = %d %s", res.Code, res.Body)
	}
	if len(h.commands()) != 0 || len(h.versions()) != 0 {
		t.Errorf("something ran: %v", h.commands())
	}
}
