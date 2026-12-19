// @file main_test.go
// @description Tests that only `go run` builds count as development, the health probe, and the --http default.
package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/cmd"
)

func TestIsGoRun(t *testing.T) {
	tmp := filepath.FromSlash("/tmp")
	cases := []struct {
		exe  string
		want bool
	}{
		{"/tmp/go-build1234567/b001/exe/yard", true},
		{"/tmp/yard", false},
		{"/tmp/yard-smoke/yard", false},
		{"/app/yard", false},
		{"/tmp/../app/go-build1/yard", false},
	}
	for _, c := range cases {
		if got := isGoRun(filepath.FromSlash(c.exe), tmp); got != c.want {
			t.Errorf("isGoRun(%q) = %v, want %v", c.exe, got, c.want)
		}
	}
}

func TestHealthURL(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:7080": "http://127.0.0.1:7080/api/health",
		":7080":          "http://127.0.0.1:7080/api/health",
		"0.0.0.0:9000":   "http://127.0.0.1:9000/api/health",
		"[::]:9000":      "http://127.0.0.1:9000/api/health",
		"[::1]:9000":     "http://[::1]:9000/api/health",
		"nonsense":       "http://127.0.0.1:7080/api/health",
	}
	for addr, want := range cases {
		if got := healthURL(addr); got != want {
			t.Errorf("healthURL(%q) = %q, want %q", addr, got, want)
		}
	}
}

func TestHealthcheck(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer ok.Close()
	if err := healthcheck(ok.URL); err != nil {
		t.Fatalf("healthy server: %v", err)
	}
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failing.Close()
	if err := healthcheck(failing.URL); err == nil {
		t.Fatal("a 503 must fail the health check")
	}
}

func TestServeDefaultsToYardHTTPAddr(t *testing.T) {
	serve := cmd.NewServeCommand(nil, false)
	f := serve.PersistentFlags().Lookup("http")
	if err := setFlagDefault(f, "127.0.0.1:7080"); err != nil {
		t.Fatal(err)
	}
	if f.Value.String() != "127.0.0.1:7080" || f.DefValue != "127.0.0.1:7080" {
		t.Fatalf("default not applied: %q / %q", f.Value, f.DefValue)
	}
	// An explicit flag still wins.
	if err := serve.ParseFlags([]string{"--http", "0.0.0.0:9999"}); err != nil {
		t.Fatal(err)
	}
	if f.Value.String() != "0.0.0.0:9999" {
		t.Fatalf("explicit --http ignored: %q", f.Value)
	}
	if err := setFlagDefault(nil, "x"); err == nil {
		t.Fatal("a missing flag must be reported")
	}
}
