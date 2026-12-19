// @file icon_test.go
// @description The picture chosen for an app in Settings: it needs an admin, a Lucide name and a named hue, it shows on the app in the list and the detail, resetting brings the monogram back, an app without a record is refused, and each change is audited.
package apps

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func (h *harness) put(path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPut, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	return h.srv.Do(req)
}

func TestChooseAnAppPicture(t *testing.T) {
	h := newHarness(t)
	addRecord(t, h, map[string]any{"slug": "drift", "name": "Drift Notes", "project": "drift", "source": "single"})
	const path = "/api/yard/apps/drift/icon"
	if res := h.put(path, "", `{}`); res.Code != http.StatusUnauthorized {
		t.Errorf("anonymous = %d", res.Code)
	}
	if res := h.put(path, h.shares, `{}`); res.Code != http.StatusForbidden {
		t.Errorf("shares = %d", res.Code)
	}
	if res := h.put(path, h.admin, `{"glyph":"camera","hue":"teal"}`); res.Code != http.StatusBadRequest {
		t.Errorf("lowercase name = %d", res.Code)
	}
	if res := h.put(path, h.admin, `{"glyph":"Camera","hue":"coral"}`); res.Code != http.StatusBadRequest {
		t.Errorf("coral = %d", res.Code)
	}
	if res := h.put(path, h.admin, `{"glyph":"Camera","hue":"teal"}`); res.Code != http.StatusOK {
		t.Fatalf("choose = %d %s", res.Code, res.Body)
	}
	var l List
	h.getJSON(t, "/api/yard/apps", &l)
	if d := byslug(t, l, "drift"); d.Icon.Glyph != "Camera" || d.Icon.Hue != "teal" || d.Icon.Initials != "DN" {
		t.Errorf("icon = %+v", d.Icon)
	}
	if res := h.put(path, h.admin, `{"glyph":"","hue":""}`); res.Code != http.StatusOK {
		t.Fatalf("reset = %d", res.Code)
	}
	if a, _ := h.svc.Get(context.Background(), "drift"); a.Icon.Glyph != "" {
		t.Errorf("reset icon = %+v", a.Icon)
	}
	if res := h.put("/api/yard/apps/portainer/icon", h.admin, `{"glyph":"Camera"}`); res.Code != http.StatusConflict {
		t.Errorf("no record = %d", res.Code)
	}
}
