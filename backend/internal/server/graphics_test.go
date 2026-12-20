// @file graphics_test.go
// @description The whole way of the example box's graphics card through the endpoints: no driver while Compass runs on the processor, the setup, "restart needed", the box's restart, and Compass on the card without anybody asking for it.
package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"yard/internal/compass"
	"yard/internal/config"
	"yard/internal/testutil"
)

// asAdmin returns calls as an admin: the answer's code, with its body read into into when it is a success.
func asAdmin(t *testing.T, s *testutil.Server) func(method, path string, body, into any) int {
	t.Helper()
	token := adminToken(t, s)
	return func(method, path string, body, into any) int {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", token)
		res := s.Do(req)
		if into != nil && res.Code < 300 {
			if err := json.Unmarshal(res.Body.Bytes(), into); err != nil {
				t.Fatalf("%s %s: %v %s", method, path, err, res.Body)
			}
		}
		return res.Code
	}
}

type cardStatus struct {
	State    string `json:"state"`
	CanSetUp bool   `json:"canSetUp"`
}

func TestAGraphicsCardSetupMovesCompassToTheCardAfterTheRestart(t *testing.T) {
	pull := compass.FakePullTime
	compass.FakePullTime = 200 * time.Millisecond
	t.Cleanup(func() { compass.FakePullTime = pull })
	s := newTestServer(t, config.Config{}, testFrontend)
	call := asAdmin(t, s)
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("waited for %s", what)
			}
		}
	}
	card := func() (st cardStatus) { call("GET", "/api/yard/host/graphics", nil, &st); return st }
	device := func() string {
		var st struct {
			Device string `json:"device"`
		}
		call("GET", "/api/yard/compass", nil, &st)
		return st.Device
	}
	if st := card(); st.State != "driverMissing" || !st.CanSetUp {
		t.Fatalf("a fresh box: %+v", st)
	}
	if code := call("PUT", "/api/yard/compass", map[string]bool{"on": true}, nil); code != http.StatusAccepted {
		t.Fatalf("compass on: %d", code)
	}
	until("Compass on the processor", func() bool { return device() == "cpu" })
	if code := call("POST", "/api/yard/host/graphics/setup", nil, nil); code != http.StatusAccepted {
		t.Fatalf("setup: %d", code)
	}
	until("the setup", func() bool { return card().State == "restart" })
	if d := device(); d != "cpu" {
		t.Fatalf("Compass on %q before the restart", d)
	}
	var id struct {
		Hostname string `json:"hostname"`
	}
	call("GET", "/api/yard/host/system", nil, &id)
	if code := call("POST", "/api/yard/host/power/restart", map[string]string{"confirm": id.Hostname}, nil); code != http.StatusAccepted {
		t.Fatalf("restart of %q: %d", id.Hostname, code)
	}
	until("the card after the restart", func() bool { return card().State == "ready" })
	until("Compass on the card", func() bool { return device() == "cuda" })
}
