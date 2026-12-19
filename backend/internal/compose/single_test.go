// @file single_test.go
// @description Tests that the single-container form becomes a compose file that analysis accepts, with secrets kept out of it.
package compose

import (
	"context"
	"strings"
	"testing"
)

func TestSingleContainerCompose(t *testing.T) {
	c := Container{
		Name: "Uptime Kuma", Image: "louislam/uptime-kuma:1.23.16",
		Ports:   []PortMap{{Host: 3001, Container: 3001}, {Host: 5353, Container: 5353, Proto: "udp"}},
		Folders: []FolderMap{{Path: "./data", Target: "/app/data"}, {Path: "/mnt/data/media", Target: "/media", ReadOnly: true}},
		Env:     []FormEnv{{Name: "TZ", Value: "Europe/Amsterdam"}, {Name: "ADMIN_TOKEN", Secret: true, Generate: true}},
		Restart: "always", MemLimit: "512M", CPUs: 1.5, GPU: true, Devices: []string{"/dev/dri"},
	}
	text, env, err := c.Compose()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"uptime-kuma:", "image: louislam/uptime-kuma:1.23.16", "- 3001:3001", "- 5353:5353/udp", "- ./data:/app/data", "- /mnt/data/media:/media:ro",
		"TZ: Europe/Amsterdam", "ADMIN_TOKEN: ${ADMIN_TOKEN}", "mem_limit: 512m", "cpus: 1.5", "- /dev/dri:/dev/dri", "driver: nvidia", "restart: always", "yard.name: Uptime Kuma"} {
		if !strings.Contains(text, want) {
			t.Errorf("compose file lacks %q:\n%s", want, text)
		}
	}
	if len(env) != 1 || env[0].Name != "ADMIN_TOKEN" {
		t.Errorf("env = %+v, want only the secret", env)
	}
	a := Analyze(context.Background(), text, Options{Slug: "uptime-kuma", Env: []EnvVar{{Name: "ADMIN_TOKEN", Value: "abc"}}})
	if !a.Valid {
		t.Fatalf("analysis rejects the generated file: %+v\n%s", a.Errors, text)
	}
	if a.WebPort == nil || a.WebPort.Container != 3001 {
		t.Errorf("web port = %+v", a.WebPort)
	}
}

func TestSingleContainerRefusesBadInput(t *testing.T) {
	good := Container{Name: "app", Image: "nginx:1"}
	bad := map[string]Container{
		"no name":      {Image: "nginx"},
		"bad image":    {Name: "a", Image: "nginx; rm -rf /"},
		"bad restart":  {Name: "a", Image: "nginx", Restart: "sometimes"},
		"port range":   {Name: "a", Image: "nginx", Ports: []PortMap{{Host: 0, Container: 80}}},
		"relative dir": {Name: "a", Image: "nginx", Folders: []FolderMap{{Path: "data", Target: "/d"}}},
		"colon in dir": {Name: "a", Image: "nginx", Folders: []FolderMap{{Path: "/a:b", Target: "/d"}}},
		"bad env":      {Name: "a", Image: "nginx", Env: []FormEnv{{Name: "A B", Value: "x"}}},
		"bad device":   {Name: "a", Image: "nginx", Devices: []string{"/etc/passwd"}},
		"bad memory":   {Name: "a", Image: "nginx", MemLimit: "lots"},
	}
	if _, _, err := good.Compose(); err != nil {
		t.Fatalf("good form: %v", err)
	}
	for name, c := range bad {
		if _, _, err := c.Compose(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{"Uptime Kuma": "uptime-kuma", "  Home_Assistant!! ": "home-assistant", "Ünïcode": "n-code"} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}
