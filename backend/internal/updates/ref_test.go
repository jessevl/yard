// @file ref_test.go
// @description Table tests for image reference parsing, WWW-Authenticate challenges, platform picking and tag versions.
package updates

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestParseRef(t *testing.T) {
	d := "sha256:ab12cd34ab12cd34ab12cd34ab12cd34ab12cd34ab12cd34ab12cd34ab12cd34"
	cases := []struct {
		in   string
		want Ref
		str  string
	}{
		{"nginx", Ref{Registry: "docker.io", Repo: "library/nginx"}, "nginx"},
		{"nginx:1.27", Ref{Registry: "docker.io", Repo: "library/nginx", Tag: "1.27"}, "nginx:1.27"},
		{"docker.io/library/nginx:1", Ref{Registry: "docker.io", Repo: "library/nginx", Tag: "1"}, "nginx:1"},
		{"index.docker.io/jelle/app", Ref{Registry: "docker.io", Repo: "jelle/app"}, "jelle/app"},
		{"ghcr.io/immich-app/immich-server:v1.131.3", Ref{Registry: "ghcr.io", Repo: "immich-app/immich-server", Tag: "v1.131.3"}, "ghcr.io/immich-app/immich-server:v1.131.3"},
		{"quay.io/prometheus/prometheus@" + d, Ref{Registry: "quay.io", Repo: "prometheus/prometheus", Digest: d}, "quay.io/prometheus/prometheus@" + d},
		{"nas.lan:5000/team/app:2", Ref{Registry: "nas.lan:5000", Repo: "team/app", Tag: "2"}, "nas.lan:5000/team/app:2"},
		{"localhost/app:dev", Ref{Registry: "localhost", Repo: "app", Tag: "dev"}, "localhost/app:dev"},
		{"redis:7@" + d, Ref{Registry: "docker.io", Repo: "library/redis", Tag: "7", Digest: d}, "redis:7@" + d},
	}
	for _, c := range cases {
		got, err := ParseRef(c.in)
		if err != nil {
			t.Errorf("ParseRef(%q): %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseRef(%q) = %+v, want %+v", c.in, got, c.want)
		}
		if got.String() != c.str {
			t.Errorf("String(%q) = %q, want %q", c.in, got.String(), c.str)
		}
	}
	for _, bad := range []string{"", d, "Nginx", "a b", "nginx:", "nginx@sha256:zz", "ghcr.io/Org/app"} {
		if _, err := ParseRef(bad); err == nil {
			t.Errorf("ParseRef(%q) should fail", bad)
		}
	}
}

func TestAPIHost(t *testing.T) {
	r, _ := ParseRef("nginx")
	if r.APIHost() != "registry-1.docker.io" {
		t.Errorf("APIHost = %q", r.APIHost())
	}
	r, _ = ParseRef("ghcr.io/a/b")
	if r.APIHost() != "ghcr.io" {
		t.Errorf("APIHost = %q", r.APIHost())
	}
}

func TestParseChallenge(t *testing.T) {
	cases := []struct {
		in     string
		scheme string
		params map[string]string
	}{
		{`Bearer realm="https://auth.docker.io/token",service="registry.docker.io"`, "Bearer",
			map[string]string{"realm": "https://auth.docker.io/token", "service": "registry.docker.io"}},
		{`Bearer realm="https://ghcr.io/token",service="ghcr.io",scope="repository:a/b:pull"`, "Bearer",
			map[string]string{"realm": "https://ghcr.io/token", "service": "ghcr.io", "scope": "repository:a/b:pull"}},
		{`Bearer realm="https://quay.io/v2/auth", service="quay.io", error=invalid_token`, "Bearer",
			map[string]string{"realm": "https://quay.io/v2/auth", "service": "quay.io", "error": "invalid_token"}},
		{`Basic realm="Registry \"Home\""`, "Basic", map[string]string{"realm": `Registry "Home"`}},
	}
	for _, c := range cases {
		got, err := ParseChallenge(c.in)
		if err != nil {
			t.Errorf("ParseChallenge(%q): %v", c.in, err)
			continue
		}
		if got.Scheme != c.scheme || !reflect.DeepEqual(got.Params, c.params) {
			t.Errorf("ParseChallenge(%q) = %+v", c.in, got)
		}
	}
	if _, err := ParseChallenge(""); err == nil {
		t.Error("an empty challenge should fail")
	}
}

func TestPickPlatform(t *testing.T) {
	body, err := os.ReadFile("testdata/index-nginx.json")
	if err != nil {
		t.Fatal(err)
	}
	d := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	cases := []struct {
		p    Platform
		want string
	}{
		{Platform{OS: "linux", Arch: "amd64"}, d("1")},
		{Platform{OS: "linux", Arch: "arm64"}, d("3")},
		{Platform{OS: "linux", Arch: "arm", Variant: "v7"}, d("2")},
	}
	for _, c := range cases {
		got, err := PickPlatform(body, c.p)
		if err != nil || got != c.want {
			t.Errorf("PickPlatform(%+v) = %q, %v", c.p, got, err)
		}
	}
	if _, err := PickPlatform(body, Platform{OS: "linux", Arch: "riscv64"}); err == nil {
		t.Error("an unsupported platform should fail")
	}
	if _, err := PickPlatform(body, Platform{OS: "linux", Arch: "arm", Variant: "v6"}); err == nil {
		t.Error("an unavailable variant should fail")
	}
}

func TestNewerTags(t *testing.T) {
	tags := []string{"latest", "1.27.1", "1.27.2", "1.27.10", "1.28.0", "1.28.1", "2.0.0", "2.0.0-rc1", "1.26.9", "1.27.3-alpine", "v1.27.4", "stable"}
	cases := []struct {
		cur  string
		want Newer
	}{
		{"1.27.1", Newer{Patch: "1.27.10", Minor: "1.28.1", Major: "2.0.0"}},
		{"1.27.10", Newer{Minor: "1.28.1", Major: "2.0.0"}},
		{"1.27.3-alpine", Newer{}},
		{"v1.27.0", Newer{Patch: "v1.27.4"}},
		{"latest", Newer{}},
		{"1.27", Newer{}},
	}
	for _, c := range cases {
		if got := NewerTags(c.cur, tags); got != c.want {
			t.Errorf("NewerTags(%q) = %+v, want %+v", c.cur, got, c.want)
		}
	}
	if got := NewerTags("16", []string{"15", "16", "17", "17-alpine", "18"}); got.Major != "18" {
		t.Errorf("single-part tag: %+v", got)
	}
}

func TestParseVersion(t *testing.T) {
	for _, tag := range []string{"latest", "stable", "1.2.3beta", "20240101abc", ""} {
		if _, ok := ParseVersion(tag); ok {
			t.Errorf("%q is not a version", tag)
		}
	}
	v, ok := ParseVersion("v2.18.4-alpine")
	if !ok || v.Prefix != "v" || v.Suffix != "-alpine" || !reflect.DeepEqual(v.Parts, []int{2, 18, 4}) {
		t.Errorf("ParseVersion = %+v, %v", v, ok)
	}
}
