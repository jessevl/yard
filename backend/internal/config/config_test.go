// @file config_test.go
// @description Tests the defaults and the parsing of YARD_* variables, including unset versus empty.
package config

import (
	"path/filepath"
	"testing"
)

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := m[k]; return v, ok }
}

func TestLoadDefaults(t *testing.T) {
	cfg := Load(env(nil))
	if cfg.Dev || cfg.AllowAdminUI {
		t.Fatalf("dev and admin UI must default to off: %+v", cfg)
	}
	if cfg.Host != HostReal || cfg.HostRoot != "/host" {
		t.Fatalf("unexpected host defaults: %+v", cfg)
	}
	if cfg.HTTPAddr != "127.0.0.1:7080" || cfg.HTTPSAddr != ":7443" {
		t.Fatalf("unexpected listener defaults: %+v", cfg)
	}
	if cfg.DataRoot != "" || cfg.PBDataDir() != "" {
		t.Fatalf("without YARD_DATA, PocketBase keeps its default data dir: %+v", cfg)
	}
}

func TestLoadValues(t *testing.T) {
	cfg := Load(env(map[string]string{
		"YARD_DEV":            "true",
		"YARD_ALLOW_ADMIN_UI": "1",
		"YARD_HOST":           " Fake ",
		"YARD_HOST_ROOT":      "/mnt/host/",
		"YARD_DATA":           "/srv/yard/",
		"YARD_HTTP_ADDR":      "127.0.0.1:9000",
		"YARD_HTTPS_ADDR":     "0.0.0.0:9443",
	}))
	if !cfg.Dev || !cfg.AllowAdminUI || cfg.Host != HostFake || cfg.HostRoot != "/mnt/host" {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.HTTPAddr != "127.0.0.1:9000" || cfg.HTTPSAddr != "0.0.0.0:9443" {
		t.Fatalf("unexpected listeners: %+v", cfg)
	}
	if cfg.DataRoot != filepath.Clean("/srv/yard") || cfg.PBDataDir() != filepath.Join("/srv/yard", "pb_data") {
		t.Fatalf("unexpected data dirs: %q %q", cfg.DataRoot, cfg.PBDataDir())
	}
}

func TestEmptyHTTPSAddrDisablesIt(t *testing.T) {
	if cfg := Load(env(map[string]string{"YARD_HTTPS_ADDR": ""})); cfg.HTTPSAddr != "" {
		t.Fatalf("an empty YARD_HTTPS_ADDR must turn the listener off: %+v", cfg)
	}
	// An empty YARD_HTTP_ADDR is not "off": PocketBase needs a listener, so it keeps the default.
	if cfg := Load(env(map[string]string{"YARD_HTTP_ADDR": " "})); cfg.HTTPAddr != DefaultHTTPAddr {
		t.Fatalf("an empty YARD_HTTP_ADDR must keep the default: %+v", cfg)
	}
}

func TestUnknownHostModeIsReal(t *testing.T) {
	if cfg := Load(env(map[string]string{"YARD_HOST": "simulated"})); cfg.Host != HostReal {
		t.Fatalf("an unknown mode must not switch to fake: %+v", cfg)
	}
}

func TestLoopDisksFlag(t *testing.T) {
	if Load(func(string) (string, bool) { return "", false }).LoopDisks {
		t.Error("loop disks on by default")
	}
	on := Load(func(k string) (string, bool) { return "1", k == "YARD_LOOP_DISKS" })
	if !on.LoopDisks {
		t.Error("YARD_LOOP_DISKS=1 not read")
	}
}

func TestDevImagesFlag(t *testing.T) {
	if Load(func(string) (string, bool) { return "", false }).DevImages {
		t.Error("DevImages is on by default")
	}
	if !Load(func(k string) (string, bool) { return "1", k == "YARD_DEV_IMAGES" }).DevImages {
		t.Error("YARD_DEV_IMAGES=1 not read")
	}
}

func TestSuiteRegistryNeedsDevImagesAndALocalRegistry(t *testing.T) {
	load := func(env map[string]string) Config {
		return Load(func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	}
	if c := load(map[string]string{"YARD_SUITE_REGISTRY": "localhost:5000/jessevl"}); c.SuiteRegistry != "" || c.SuiteRegistryIssue == "" {
		t.Errorf("honoured without YARD_DEV_IMAGES: %+v", c)
	}
	if c := load(map[string]string{"YARD_DEV_IMAGES": "1", "YARD_SUITE_REGISTRY": "localhost:5000/jessevl/"}); c.SuiteRegistry != "localhost:5000/jessevl" || c.SuiteRegistryIssue != "" {
		t.Errorf("not read: %+v", c)
	}
	if c := load(map[string]string{"YARD_DEV_IMAGES": "1", "YARD_SUITE_REGISTRY": "ghcr.io/other"}); c.SuiteRegistry != "" || c.SuiteRegistryIssue == "" {
		t.Errorf("remote registry accepted: %+v", c)
	}
	if c := load(map[string]string{"YARD_DEV_IMAGES": "1"}); c.SuiteRegistry != "" || c.SuiteRegistryIssue != "" {
		t.Errorf("unset should be quiet: %+v", c)
	}
}

func TestParseSuiteRegistry(t *testing.T) {
	good := []string{"localhost:5000/jessevl", "localhost/x", "127.0.0.1:5000/jessevl", "127.0.0.1:5000", "[::1]:5000/a/b", "localhost"}
	for _, v := range good {
		if got, err := ParseSuiteRegistry(v); err != nil || got != v {
			t.Errorf("%q: %q %v", v, got, err)
		}
	}
	bad := []string{"", "ghcr.io/jessevl", "registry.example.com:5000/x", "localhost.evil.com:5000/x", "192.168.1.5:5000/x", "10.0.0.1/x",
		"http://localhost:5000/x", "localhost:abc/x", "localhost:99999/x", "localhost:5000/Upper", "localhost:5000/x:tag", "localhost:5000/x@sha256:ab", "localhost:5000/a b", "localhost:5000//x", "[::1/x"}
	for _, v := range bad {
		if got, err := ParseSuiteRegistry(v); err == nil {
			t.Errorf("%q accepted as %q", v, got)
		}
	}
}

func TestCompassImageNeedsDevImages(t *testing.T) {
	if cfg := Load(env(map[string]string{"YARD_COMPASS_IMAGE": "compass:dev"})); cfg.CompassImage != "" || cfg.CompassImageIssue == "" {
		t.Errorf("without YARD_DEV_IMAGES: %q %q", cfg.CompassImage, cfg.CompassImageIssue)
	}
	if cfg := Load(env(map[string]string{"YARD_COMPASS_IMAGE": "compass:dev", "YARD_DEV_IMAGES": "1"})); cfg.CompassImage != "compass:dev" || cfg.CompassImageIssue != "" {
		t.Errorf("with YARD_DEV_IMAGES: %q %q", cfg.CompassImage, cfg.CompassImageIssue)
	}
	if cfg := Load(env(map[string]string{"YARD_COMPASS_IMAGE": "compass:dev --privileged", "YARD_DEV_IMAGES": "1"})); cfg.CompassImage != "" {
		t.Errorf("a bad reference was taken: %q", cfg.CompassImage)
	}
	// The registry rule of YARD_SUITE_REGISTRY: nothing from a remote registry or Docker Hub.
	if cfg := Load(env(map[string]string{"YARD_COMPASS_IMAGE": "someone/compass:dev", "YARD_DEV_IMAGES": "1"})); cfg.CompassImage != "" || cfg.CompassImageIssue == "" {
		t.Errorf("a Docker Hub image was taken: %q", cfg.CompassImage)
	}
}

func TestParseCompassImage(t *testing.T) {
	for _, ok := range []string{"compass:dev", "compass", "localhost:5000/compass:dev", "127.0.0.1:5000/jessevl/compass:0.1.0", "localhost/compass"} {
		if got, err := ParseCompassImage(ok); err != nil || got != ok {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"jessevl/compass:dev", "ghcr.io/jessevl/compass:0.1.0", "registry.example.com:5000/compass", "compass:dev --privileged", "localhost:5000/", "Compass:dev", "10.0.0.2:5000/compass"} {
		if _, err := ParseCompassImage(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// The example box may borrow a real Compass on this machine, never one elsewhere, and only on the fake host.
func TestFakeCompass(t *testing.T) {
	cfg := Load(env(map[string]string{"YARD_HOST": "fake", "YARD_FAKE_COMPASS_URL": "http://127.0.0.1:18044/", "YARD_FAKE_COMPASS_TOKEN": "t", "YARD_FAKE_GRAPHICS": "Ready"}))
	if cfg.FakeCompassURL != "http://127.0.0.1:18044" || cfg.FakeCompassToken != "t" || cfg.FakeGraphics != "ready" {
		t.Fatalf("%+v", cfg)
	}
	for _, v := range map[string]map[string]string{
		"real host": {"YARD_FAKE_COMPASS_URL": "http://127.0.0.1:18044", "YARD_FAKE_GRAPHICS": "ready"},
		"elsewhere": {"YARD_HOST": "fake", "YARD_FAKE_COMPASS_URL": "http://192.168.1.5:8040"},
		"https":     {"YARD_HOST": "fake", "YARD_FAKE_COMPASS_URL": "https://localhost:8040"},
	} {
		if cfg := Load(env(v)); cfg.FakeCompassURL != "" || (v["YARD_HOST"] == "" && cfg.FakeGraphics != "") {
			t.Fatalf("%v: %+v", v, cfg)
		}
	}
}
