// @file ignore_test.go
// @description Ignoring an unmanaged app: the endpoints need an admin, only unmanaged apps can be ignored, the list marks them, ignoring twice is fine, bringing one back removes the mark, and each change is audited.
package apps

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func (h *harness) send(method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

func TestIgnoreEndpointsNeedAnAdmin(t *testing.T) {
	h := newHarness(t)
	for _, method := range []string{http.MethodPost, http.MethodDelete} {
		if res := h.send(method, "/api/yard/apps/portainer/ignore", ""); res.Code != http.StatusUnauthorized {
			t.Errorf("%s anonymous = %d", method, res.Code)
		}
		if res := h.send(method, "/api/yard/apps/portainer/ignore", h.shares); res.Code != http.StatusForbidden {
			t.Errorf("%s shares user = %d", method, res.Code)
		}
	}
}

func TestIgnoreAndBringBack(t *testing.T) {
	h := newHarness(t)
	if res := h.send(http.MethodPost, "/api/yard/apps/immich/ignore", h.admin); res.Code != http.StatusConflict {
		t.Errorf("ignoring a managed app = %d, want 409", res.Code)
	}
	if res := h.send(http.MethodPost, "/api/yard/apps/nope/ignore", h.admin); res.Code != http.StatusNotFound {
		t.Errorf("ignoring an unknown app = %d, want 404", res.Code)
	}
	for i := 0; i < 2; i++ {
		if res := h.send(http.MethodPost, "/api/yard/apps/portainer/ignore", h.admin); res.Code != http.StatusOK {
			t.Fatalf("ignore #%d = %d %s", i, res.Code, res.Body)
		}
	}
	var l List
	h.getJSON(t, "/api/yard/apps", &l)
	po := byslug(t, l, "portainer")
	wt := byslug(t, l, "watchtower")
	if !po.Ignored || wt.Ignored {
		t.Errorf("ignored: portainer=%v watchtower=%v", po.Ignored, wt.Ignored)
	}
	if l.Counts.Unmanaged != 2 {
		t.Errorf("unmanaged count = %d, want the ignored one kept in it", l.Counts.Unmanaged)
	}
	if n, err := h.srv.App.CountRecords("audit"); err != nil || n < 2 {
		t.Errorf("audit records = %d, %v", n, err)
	}

	if res := h.send(http.MethodDelete, "/api/yard/apps/portainer/ignore", h.admin); res.Code != http.StatusOK {
		t.Fatalf("bring back = %d %s", res.Code, res.Body)
	}
	if res := h.send(http.MethodDelete, "/api/yard/apps/portainer/ignore", h.admin); res.Code != http.StatusNotFound {
		t.Errorf("bring back twice = %d, want 404", res.Code)
	}
	h.getJSON(t, "/api/yard/apps", &l)
	if byslug(t, l, "portainer").Ignored {
		t.Error("portainer is still marked ignored")
	}
}
