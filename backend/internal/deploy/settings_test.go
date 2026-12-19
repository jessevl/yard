// @file settings_test.go
// @description The settings endpoint reads a compose file into fields, applies a change without writing anything, masks secrets, and answers 422 in words for a bad value.
package deploy

import (
	"net/http"
	"strings"
	"testing"
)

const settingsCompose = "services:\n  web:\n    image: example/web:1\n    restart: always\n    environment:\n      API_TOKEN: hunter2\n      TZ: UTC\n"

func TestSettingsEndpoint(t *testing.T) {
	h := newHarness(t)
	out := h.as(t, "POST", "/api/yard/apps/settings", map[string]any{"compose": settingsCompose}, http.StatusOK)
	if got := out["compose"]; got != settingsCompose {
		t.Errorf("reading changed the text: %v", got)
	}
	if strings.Contains(string(mustJSON(out["services"])), "hunter2") {
		t.Errorf("a secret came back in the fields: %v", out["services"])
	}

	out = h.as(t, "POST", "/api/yard/apps/settings", map[string]any{
		"compose": settingsCompose,
		"changes": []map[string]any{{"service": "web", "restart": "unless-stopped", "memLimit": "256m", "env": []map[string]any{{"name": "API_TOKEN", "value": "new-secret"}, {"name": "TZ", "value": "UTC"}}}},
	}, http.StatusOK)
	text, _ := out["compose"].(string)
	if !strings.Contains(text, "restart: unless-stopped") || !strings.Contains(text, "mem_limit: 256m") || !strings.Contains(text, "API_TOKEN: ${API_TOKEN}") || strings.Contains(text, "new-secret") {
		t.Errorf("compose after the change:\n%s", text)
	}
	vars, _ := out["variables"].([]any)
	if len(vars) != 1 {
		t.Errorf("variables = %v, want the replaced secret", out["variables"])
	}
	if entries, err := h.srv.App.FindAllRecords("apps"); err != nil || len(entries) != 0 {
		t.Errorf("the endpoint must not write anything: %d records, %v", len(entries), err)
	}

	bad := h.as(t, "POST", "/api/yard/apps/settings", map[string]any{"compose": settingsCompose, "changes": []map[string]any{{"service": "web", "restart": "sometimes"}}}, http.StatusUnprocessableEntity)
	if msg, _ := bad["message"].(string); !strings.Contains(msg, "restart policy") {
		t.Errorf("message = %q", msg)
	}
}
