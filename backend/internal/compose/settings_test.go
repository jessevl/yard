// @file settings_test.go
// @description The Settings tab's reading and editing of compose text: fields come out of both the short and the mapping forms, a change rewrites only its field and keeps comments and other services, secret values never come back, a replaced secret turns into a ${NAME} reference with the value handed back for .env, and bad values are refused in words.
package compose

import (
	"strings"
	"testing"
)

const settingsFile = `# the photo app
services:
  web:
    image: ghcr.io/example/web:1.2.3
    restart: unless-stopped   # keep it up
    ports:
      - "8080:80"
      - 127.0.0.1:9000:9000/udp
      - target: 443
        published: 8443
    volumes:
      - ./data:/data
      - media:/media:ro
    devices:
      - /dev/dri:/dev/dri
    labels:
      yard.name: Photos
      traefik.enable: "true"
    environment:
      TZ: Europe/Amsterdam
      DB_PASSWORD: hunter2
      API_TOKEN: ${API_TOKEN}
    deploy:
      resources:
        reservations:
          devices:
            - driver: nvidia
  db:
    image: postgres:16
    environment:
      - POSTGRES_PASSWORD=${PG_PASS}
      - POSTGRES_DB=app
volumes:
  media: {}
`

func find(t *testing.T, list []ServiceSettings, name string) ServiceSettings {
	t.Helper()
	for _, s := range list {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no service %s", name)
	return ServiceSettings{}
}

func TestReadSettings(t *testing.T) {
	list, err := ReadSettings(settingsFile)
	if err != nil {
		t.Fatal(err)
	}
	web := find(t, list, "web")
	if web.Restart != "unless-stopped" || web.Image != "ghcr.io/example/web:1.2.3" || !web.GPU || web.Locked != 1 {
		t.Errorf("web = %+v", web)
	}
	if len(web.Ports) != 2 || web.Ports[0] != (PortSetting{Host: "8080", Container: "80", Proto: "tcp"}) || web.Ports[1] != (PortSetting{IP: "127.0.0.1", Host: "9000", Container: "9000", Proto: "udp"}) {
		t.Errorf("ports = %+v", web.Ports)
	}
	if len(web.Folders) != 2 || web.Folders[0].Kind != "bind" || web.Folders[1] != (FolderSetting{Source: "media", Target: "/media", ReadOnly: true, Kind: "volume"}) {
		t.Errorf("folders = %+v", web.Folders)
	}
	if len(web.Devices) != 1 || web.Devices[0] != "/dev/dri:/dev/dri" {
		t.Errorf("devices = %v", web.Devices)
	}
	if len(web.Labels) != 1 || web.Labels[0].Key != "yard.name" {
		t.Errorf("only yard labels are listed: %+v", web.Labels)
	}
	byName := map[string]EnvSetting{}
	for _, e := range web.Env {
		byName[e.Name] = e
	}
	if e := byName["TZ"]; e.Secret || e.Masked || e.Value != "Europe/Amsterdam" {
		t.Errorf("TZ = %+v", e)
	}
	if e := byName["DB_PASSWORD"]; !e.Secret || !e.Masked || e.Value != "" {
		t.Errorf("a secret's text must not come back: %+v", e)
	}
	if e := byName["API_TOKEN"]; !e.Masked || e.Ref != "API_TOKEN" || e.Value != "" {
		t.Errorf("API_TOKEN = %+v", e)
	}
	if db := find(t, list, "db"); len(db.Env) != 2 || db.Env[0].Ref != "PG_PASS" || db.Env[1].Value != "app" {
		t.Errorf("db env (list form) = %+v", db.Env)
	}
}

func TestApplySettingsKeepsTheRestOfTheFile(t *testing.T) {
	restart, mem, cpus := "always", "512m", "1.5"
	ports := []PortSetting{{Host: "8081", Container: "80"}, {Container: "5000", Proto: "tcp"}}
	res, err := ApplySettings(settingsFile, []Change{{Service: "web", Restart: &restart, MemLimit: &mem, CPUs: &cpus, Ports: &ports}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# the photo app", "restart: always", "# keep it up", "mem_limit: 512m", "cpus: 1.5", "8081:80", "\"5000\"", "target: 443", "image: postgres:16", "POSTGRES_PASSWORD=${PG_PASS}", "traefik.enable"} {
		if !strings.Contains(res.Compose, want) && !strings.Contains(res.Compose, strings.ReplaceAll(want, "\"", "")) {
			t.Errorf("result lacks %q:\n%s", want, res.Compose)
		}
	}
	if strings.Contains(res.Compose, "8080:80") || strings.Contains(res.Compose, "127.0.0.1:9000") {
		t.Errorf("the old ports are still there:\n%s", res.Compose)
	}
	web := find(t, res.Services, "web")
	if web.Restart != "always" || web.MemLimit != "512m" || web.CPUs != "1.5" || len(web.Ports) != 2 || web.Locked != 1 {
		t.Errorf("web after = %+v", web)
	}
	if _, err := ReadSettings(res.Compose); err != nil {
		t.Errorf("the result is not readable: %v", err)
	}
}

func TestApplySettingsRemovesAndAddsFields(t *testing.T) {
	none := ""
	noDevices := []string{}
	labels := []LabelSetting{{Key: "yard.name", Value: "Pictures"}, {Key: "yard.web-port", Value: "80"}}
	folders := []FolderSetting{{Source: "/mnt/data/photos", Target: "/photos"}}
	res, err := ApplySettings(settingsFile, []Change{{Service: "web", Restart: &none, Devices: &noDevices, Labels: &labels, Folders: &folders}})
	if err != nil {
		t.Fatal(err)
	}
	web := find(t, res.Services, "web")
	if web.Restart != "" || len(web.Devices) != 0 || len(web.Labels) != 2 || web.Labels[0].Value != "Pictures" {
		t.Errorf("web = %+v", web)
	}
	if len(web.Folders) != 1 || web.Folders[0].Source != "/mnt/data/photos" {
		t.Errorf("folders = %+v", web.Folders)
	}
	if !strings.Contains(res.Compose, "traefik.enable") {
		t.Errorf("a label that is not yard's was lost:\n%s", res.Compose)
	}
	if strings.Contains(res.Compose, "devices:\n      - /dev/dri") {
		t.Errorf("devices were not removed:\n%s", res.Compose)
	}
	if !strings.Contains(res.Compose, "driver: nvidia") {
		t.Errorf("the GPU reservation was lost:\n%s", res.Compose)
	}
}

func TestApplySettingsEnvironment(t *testing.T) {
	env := []EnvChange{
		{Name: "TZ", Value: "UTC"},
		{Name: "DB_PASSWORD", Value: "a-new-password"},
		{Name: "API_TOKEN", Generate: true},
		{Name: "NEW_FLAG", Value: "1"},
	}
	res, err := ApplySettings(settingsFile, []Change{{Service: "web", Env: &env}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Compose, "a-new-password") || strings.Contains(res.Compose, "hunter2") {
		t.Errorf("a secret's text is in the file:\n%s", res.Compose)
	}
	for _, want := range []string{"TZ: UTC", "DB_PASSWORD: ${DB_PASSWORD}", "API_TOKEN: ${API_TOKEN}", "NEW_FLAG: \"1\""} {
		if !strings.Contains(res.Compose, want) {
			t.Errorf("result lacks %q:\n%s", want, res.Compose)
		}
	}
	got := map[string]VariableSet{}
	for _, v := range res.Variables {
		got[v.Name] = v
	}
	if v := got["DB_PASSWORD"]; v.Value != "a-new-password" || v.Generate {
		t.Errorf("DB_PASSWORD = %+v", v)
	}
	if v := got["API_TOKEN"]; !v.Generate || v.Value != "" {
		t.Errorf("API_TOKEN = %+v", v)
	}
	for _, s := range res.Services {
		for _, e := range s.Env {
			if e.Secret && e.Value != "" {
				t.Errorf("secret %s came back with a value", e.Name)
			}
		}
	}

	// Keep leaves a masked secret as it is; leaving an entry out removes it.
	keep := []EnvChange{{Name: "DB_PASSWORD", Keep: true}}
	res, err = ApplySettings(settingsFile, []Change{{Service: "web", Env: &keep}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Compose, "DB_PASSWORD: hunter2") || strings.Contains(res.Compose, "TZ:") || len(res.Variables) != 0 {
		t.Errorf("keep/remove:\n%s\n%+v", res.Compose, res.Variables)
	}
}

func TestApplySettingsSharesNoVariableByAccident(t *testing.T) {
	env := []EnvChange{{Name: "POSTGRES_PASSWORD", Value: "x"}, {Name: "POSTGRES_DB", Keep: true}}
	file := strings.Replace(settingsFile, "- POSTGRES_PASSWORD=${PG_PASS}", "- POSTGRES_PASSWORD=plain", 1) + "x-note: ${POSTGRES_PASSWORD}\n"
	res, err := ApplySettings(file, []Change{{Service: "db", Env: &env}})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Variables) != 1 || res.Variables[0].Name != "POSTGRES_PASSWORD_DB" {
		t.Errorf("variables = %+v, want a name that does not clash", res.Variables)
	}
	if !strings.Contains(res.Compose, "POSTGRES_PASSWORD=${POSTGRES_PASSWORD_DB}") {
		t.Errorf("list form not kept:\n%s", res.Compose)
	}
}

func TestApplySettingsRefusesBadValues(t *testing.T) {
	bad := func(name string, c Change) {
		t.Helper()
		if _, err := ApplySettings(settingsFile, []Change{c}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	s := func(v string) *string { return &v }
	bad("restart", Change{Service: "web", Restart: s("sometimes")})
	bad("memory", Change{Service: "web", MemLimit: s("lots")})
	bad("cpus", Change{Service: "web", CPUs: s("-1")})
	bad("port", Change{Service: "web", Ports: &[]PortSetting{{Host: "99999", Container: "80", Proto: "tcp"}}})
	bad("port proto", Change{Service: "web", Ports: &[]PortSetting{{Host: "80", Container: "80", Proto: "icmp"}}})
	bad("folder", Change{Service: "web", Folders: &[]FolderSetting{{Source: "a:b", Target: "/x"}}})
	bad("folder target", Change{Service: "web", Folders: &[]FolderSetting{{Source: "/a", Target: "x"}}})
	bad("device", Change{Service: "web", Devices: &[]string{"/etc/shadow"}})
	bad("label", Change{Service: "web", Labels: &[]LabelSetting{{Key: "traefik.enable", Value: "true"}}})
	bad("env name", Change{Service: "web", Env: &[]EnvChange{{Name: "not a name", Value: "1"}}})
	bad("secret without a value", Change{Service: "web", Env: &[]EnvChange{{Name: "NEW_SECRET"}}})
	bad("service", Change{Service: "nope", Restart: s("always")})
	if _, err := ApplySettings("services: [", nil); err == nil {
		t.Error("broken YAML was accepted")
	}
	if _, err := ApplySettings("name: x\n", nil); err == nil {
		t.Error("a file without services was accepted")
	}
}
