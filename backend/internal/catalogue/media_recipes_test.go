// @file media_recipes_test.go
// @description The SABnzbd recipe against a replay of the recorded app: what it does is exactly the calls that were recorded, and Configure run twice changes nothing the second time.
package catalogue

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"yard/internal/testutil"
)

var testKeys = map[string]string{"sabnzbd": "00000000000000000000000sab00001"}

func substFor() map[string]string {
	return map[string]string{"SAB_API_KEY": testKeys["sabnzbd"], "PASSWORD": "Yard-Test-Pass1", "NEW_PASSWORD": "Yard-Test-Pass2", "SESSION": "session"}
}

func ctx() context.Context { return context.Background() }

func TestSABnzbd(t *testing.T) {
	rp := newRP(t, "sabnzbd", substFor(), "02-", "02b-", "03-")
	te := newTestEnv(t, map[string]string{"sabnzbd": rp.URL}, testKeys)
	// The recordings are of the categories tv and movies; the gotcha is the same for any name.
	r := sabnzbd{env: te.MediaEnv, cats: []string{"tv", "movies"}}
	if err := r.Prepare(ctx(), inst("sabnzbd")); err != nil {
		t.Fatal(err)
	}
	ini := te.file(t, "/srv/yard/apps/sabnzbd/config/sabnzbd.ini")
	for _, want := range []string{"[misc]", "api_key = " + testKeys["sabnzbd"], "download_dir = /data/usenet/incomplete", "complete_dir = /data/usenet/complete", "host_whitelist = sabnzbd, localhost, 127.0.0.1, sabnzbd.local,", "username = yard"} {
		if !strings.Contains(ini, want) {
			t.Errorf("sabnzbd.ini lacks %q:\n%s", want, ini)
		}
	}
	if err := r.Ready(ctx(), inst("sabnzbd")); err != nil {
		t.Fatal(err)
	}
	if err := r.Configure(ctx(), inst("sabnzbd")); err != nil {
		t.Fatal(err)
	}
	// The gotcha: each category is set twice (the first set loses the dir).
	tv := 0
	for _, c := range rp.CallsTo("GET", "/api?mode=set_config") {
		if strings.Contains(c.Path, "keyword=tv&") {
			tv++
		}
	}
	if tv != 2 {
		t.Errorf("tv was set %d times, want 2", tv)
	}
	rp.Reset()
	if err := r.Configure(ctx(), inst("sabnzbd")); err != nil {
		t.Fatal(err)
	}
	if n := len(rp.CallsTo("GET", "/api?mode=set_config")); n != 0 {
		t.Errorf("second Configure set %d categories", n)
	}
	rp.NoUnexpected(t)

	// Reset and rotate go through the file with the app stopped.
	if err := r.ResetPassword(ctx(), inst("sabnzbd"), "", "Yard-Test-Pass2"); err != nil {
		t.Fatal(err)
	}
	if err := r.RotateKey(ctx(), inst("sabnzbd"), "newkeynewkeynewkeynewkey00000001"); err != nil {
		t.Fatal(err)
	}
	ini = te.file(t, "/srv/yard/apps/sabnzbd/config/sabnzbd.ini")
	if !strings.Contains(ini, "password = Yard-Test-Pass2") || !strings.Contains(ini, "api_key = newkeynewkeynewkeynewkey00000001") || strings.Count(ini, "api_key") != 1 {
		t.Errorf("ini after reset and rotate:\n%s", ini)
	}
	if strings.Join(te.events, ",") != "stop sabnzbd,start sabnzbd,stop sabnzbd,start sabnzbd" {
		t.Errorf("events = %v", te.events)
	}
}

// newRP loads the recordings under testdata/media.
func newRP(t *testing.T, app string, subst map[string]string, skip ...string) *testutil.Replay {
	t.Helper()
	return testutil.NewReplay(t, filepath.Join("testdata", "media"), app, subst, skip...)
}
