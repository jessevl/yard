// @file https_test.go
// @description Tests the :7443 listener (same handler, own certificate, stopped with the app) and the stdout lines install.sh reads.
package server

import (
	"bytes"
	"crypto/tls"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"ganigeorgiev.com/pocketbase/pocketbase/core"

	"yard/internal/config"
	"yard/internal/testutil"
	"yard/internal/tlsserve"
)

// captureStdout sends the start-up lines to a buffer for the rest of the test.
func captureStdout(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := stdout
	stdout = &buf
	t.Cleanup(func() { stdout = prev })
	return &buf
}

func TestHTTPSServesHandlerAndStopsWithApp(t *testing.T) {
	out := captureStdout(t)
	app := testutil.NewApp(t)
	tlsDir := filepath.Join(t.TempDir(), "tls")
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "yard") })

	srv, err := startHTTPS(app, "127.0.0.1:0", tlsDir, handler)
	if err != nil {
		t.Fatal(err)
	}
	// The browser can't verify a self-signed certificate; people compare the fingerprint instead, and so does this.
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
	resp, err := client.Get("https://" + srv.Addr() + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "yard" {
		t.Fatalf("body %q", body)
	}

	m := regexp.MustCompile(`certSHA256=([0-9A-F:]{95})(\s|$)`).FindStringSubmatch(out.String())
	if m == nil {
		t.Fatalf("no certSHA256= line on stdout: %q", out)
	}
	if got := tlsserve.Fingerprint(resp.TLS.PeerCertificates[0].Raw); got != m[1] {
		t.Fatalf("printed fingerprint %s, served %s", m[1], got)
	}

	if err := app.OnTerminate().Trigger(&core.TerminateEvent{App: app}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Get("https://" + srv.Addr() + "/"); err == nil {
		t.Fatal("the HTTPS listener still answers after the app terminated")
	}
}

func TestSetupCodeGoesToStdout(t *testing.T) {
	out := captureStdout(t)
	newTestServer(t, config.Config{}, testFrontend)
	if !regexp.MustCompile(`(?m)level=WARN .*setupCode=[A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4}$`).MatchString(out.String()) {
		t.Fatalf("no setupCode= line on stdout: %q", out)
	}
	if strings.Contains(out.String(), "certSHA256=") {
		t.Fatal("an empty HTTPS address must not start the listener")
	}
}
