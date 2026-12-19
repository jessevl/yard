// @file restoreapp_test.go
// @description Tests of Yard's keyed call to a suite app for "Back into <app>": the push key header, the streamed body, the app's own status, only the app's own port on 127.0.0.1, only /api/suite/ targets, and no key or address in an error.
package suite

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func TestDoCallsTheAppWithThePushKeyAndStreamsTheBody(t *testing.T) {
	var gotAuth, gotBody, gotPath, gotType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotAuth, gotBody, gotPath, gotType = r.Header.Get("Authorization"), string(b), r.URL.RequestURI(), r.Header.Get("Content-Type")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"no"}`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	h := newHarness(t, map[string]int{"drift": port})
	withYard(h, "https://orchard.local")
	h.installApp(t, "drift")
	h.svc.Flush()
	if name, ok := h.svc.Managed("drift"); !ok || name != "Drift" {
		t.Fatalf("Managed: %q %v", name, ok)
	}
	if _, ok := h.svc.Managed("nothing"); ok {
		t.Error("an unknown app is managed")
	}
	secret, err := h.dep.Secret("drift", "DRIFT_SUITE_SECRET")
	if err != nil {
		t.Fatal(err)
	}
	key := pushKey(secret)
	status, raw, err := h.svc.Do(context.Background(), "drift", http.MethodPut, "/api/suite/restore/blob?workspace=w&blob=blobs%2Faa", strings.NewReader("bytes"), -1, 100)
	if err != nil || status != 422 || string(raw) != `{"message":"no"}` {
		t.Fatalf("answer %d %q %v", status, raw, err)
	}
	if gotAuth != "Suite "+key || gotBody != "bytes" || gotPath != "/api/suite/restore/blob?workspace=w&blob=blobs%2Faa" || gotType != "application/octet-stream" {
		t.Errorf("request: %q %q %q %q", gotAuth, gotBody, gotPath, gotType)
	}
	// An empty body and the answer's limit.
	if _, raw, _ := h.svc.Do(context.Background(), "drift", http.MethodPut, "/api/suite/restore/blob?workspace=w", strings.NewReader(""), 0, 4); len(raw) != 4 {
		t.Errorf("limit: %q", raw)
	}
	// Only suite routes of a bundled app.
	for _, target := range []string{"/api/yard/x", "/api/suite/x y", "http://evil/api/suite/x", "/api/suite/x\r\nX: y", "api/suite/x"} {
		if _, _, err := h.svc.Do(context.Background(), "drift", http.MethodGet, target, nil, 0, 10); err == nil {
			t.Errorf("%q was called", target)
		}
	}
	if _, _, err := h.svc.Do(context.Background(), "nothing", http.MethodGet, "/api/suite/info", nil, 0, 10); err == nil {
		t.Error("an unknown app was called")
	}
	// A dead app is one plain sentence without the address or the key.
	srv.Close()
	_, _, err = h.svc.Do(context.Background(), "drift", http.MethodGet, "/api/suite/info", nil, 0, 10)
	if err == nil || err.Error() != "Drift did not answer" || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("error: %v", err)
	}
}

func TestBundledLabelReadsTheShippedFile(t *testing.T) {
	if got := bundledLabel(App{ID: "drift"}, "yard.backup.index"); got != "/app/pb_data/storage/index" {
		t.Errorf("index %q", got)
	}
	if got := bundledLabel(App{ID: "drift"}, "yard.backup.restore"); got != "/api/suite/restore" {
		t.Errorf("restore %q", got)
	}
	if got := bundledLabel(App{ID: "harbour"}, "yard.backup.restore"); got != "" {
		t.Errorf("harbour has none: %q", got)
	}
	if got := bundledLabel(App{ID: "nothing"}, "yard.backup.index"); got != "" {
		t.Errorf("unknown app: %q", got)
	}
}
