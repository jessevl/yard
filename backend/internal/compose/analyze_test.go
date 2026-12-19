// @file analyze_test.go
// @description Golden-file tests of compose analysis on an Immich file, a Drift-like file (written for these tests: Drift's own compose file is not in this repository), a risky file and broken files, plus unit tests of secrets, .env handling and the yard.network label of a host-network app.
package compose

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the .golden.json files from the current output")

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func golden(t *testing.T, name string, got any) {
	t.Helper()
	b, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	path := filepath.Join("testdata", name+".golden.json")
	if *update {
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), b) {
		t.Errorf("%s differs from the golden file; run with -update and review the diff.\ngot:\n%s", name, b)
	}
}

func TestAnalyzeGolden(t *testing.T) {
	cases := []struct {
		name string
		file string
		opts Options
	}{
		{"immich", "immich.yml", Options{Slug: "photos", Env: []EnvVar{
			{"UPLOAD_LOCATION", "/mnt/data/immich/library"}, {"DB_DATA_LOCATION", "./postgres"},
			{"DB_PASSWORD", "postgres"}, {"DB_USERNAME", "postgres"}, {"DB_DATABASE_NAME", "immich"},
		}, UsedPorts: map[int]string{8123: "Home Assistant"}}},
		{"immich-bare", "immich.yml", Options{Slug: "photos"}},
		{"drift", "drift.yml", Options{Slug: "drift", Exists: func(p string) bool { return p == "/srv/yard/apps/drift/data" }}},
		{"risky", "risky.yml", Options{Slug: "risky", UsedPorts: map[int]string{8123: "Home Assistant"}}},
		{"broken-yaml", "broken-yaml.yml", Options{Slug: "x"}},
		{"broken-schema", "broken-schema.yml", Options{Slug: "x"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			golden(t, c.name, Analyze(context.Background(), read(t, c.file), c.opts))
		})
	}
}

func TestAnalyzeImmichFacts(t *testing.T) {
	a := Analyze(context.Background(), read(t, "immich.yml"), Options{Slug: "photos"})
	if !a.Valid {
		t.Fatalf("errors: %+v", a.Errors)
	}
	roles := map[string]string{}
	for _, s := range a.Services {
		roles[s.Name] = s.Role
	}
	want := map[string]string{"immich-server": RoleWeb, "immich-machine-learning": RoleWorker, "redis": RoleDatabase, "database": RoleDatabase}
	for k, v := range want {
		if roles[k] != v {
			t.Errorf("role of %s = %q, want %q", k, roles[k], v)
		}
	}
	if a.WebPort == nil || a.WebPort.Service != "immich-server" || a.WebPort.Container != 2283 || a.WebPort.Published != 2283 {
		t.Errorf("web port = %+v", a.WebPort)
	}
	var pw *Variable
	for i := range a.Variables {
		if a.Variables[i].Name == "DB_PASSWORD" {
			pw = &a.Variables[i]
		}
	}
	if pw == nil || pw.Status != "missing" || !pw.Secret || !pw.Generate {
		t.Errorf("DB_PASSWORD = %+v, want a missing secret to generate", pw)
	}
}

func TestAnalyzeDriftLabelsAndPlaceholderDefault(t *testing.T) {
	a := Analyze(context.Background(), read(t, "drift.yml"), Options{Slug: "drift"})
	if a.Labels.Name != "Drift" || a.Labels.WebPort != 8090 || a.WebPort == nil || a.WebPort.Source != "label" {
		t.Errorf("labels = %+v web = %+v", a.Labels, a.WebPort)
	}
	for _, v := range a.Variables {
		if v.Name == "DRIFT_ENCRYPTION_KEY" && (!v.Generate || v.Default != "") {
			t.Errorf("a placeholder default for a secret should offer generation without echoing it: %+v", v)
		}
	}
}

// hostApp is a host-network app shaped like a user app on the host network; %s is the value of its yard.network label.
const hostApp = `services:
  home:
    image: example/home:1.0.0
    network_mode: host
    labels:
      yard.web-port: "3018"
      yard.network: %s
`

func codesOf(a Analysis) map[string][]string {
	out := map[string][]string{}
	for _, w := range a.Warnings {
		out[w.Code] = append(out[w.Code], w.Message)
	}
	return out
}

func TestNetworkLabel(t *testing.T) {
	a := Analyze(context.Background(), strings.Replace(hostApp, "%s", "host", 1), Options{Slug: "home"})
	if !a.Valid || a.Labels.Network != NetworkHost || len(a.Services) != 1 || !a.Services[0].HostNetwork {
		t.Fatalf("valid %v labels %+v services %+v", a.Valid, a.Labels, a.Services)
	}
	if a.WebPort == nil || a.WebPort.Container != 3018 || a.WebPort.Published != 0 || a.WebPort.Source != "label" {
		t.Errorf("web port %+v: a host-network app publishes nothing", a.WebPort)
	}
	codes := codesOf(a)
	if len(codes["host-network"]) != 1 || len(codes["network-label"]) != 0 || len(codes["port-in-use"]) != 0 || len(codes["port-reserved"]) != 0 {
		t.Errorf("warnings %v", codes)
	}

	// Another value, or the label without the host network, is a warning on the label's line.
	a = Analyze(context.Background(), strings.Replace(hostApp, "%s", "bridge", 1), Options{Slug: "home"})
	if got := codesOf(a)["network-label"]; len(got) != 1 || !strings.Contains(got[0], "only value Yard knows is host") {
		t.Errorf("value bridge: %v", got)
	}
	text := strings.Replace(strings.Replace(hostApp, "%s", "host", 1), "    network_mode: host\n", "", 1)
	a = Analyze(context.Background(), text, Options{Slug: "home"})
	got := codesOf(a)["network-label"]
	if len(got) != 1 || !strings.Contains(got[0], "does not run on the host network") || a.Warnings[0].Line != 6 {
		t.Errorf("label without the host network: %v %+v", got, a.Warnings)
	}
}

func TestHostNetworkWebPortClashes(t *testing.T) {
	text := strings.Replace(hostApp, "%s", "host", 1)
	a := Analyze(context.Background(), text, Options{Slug: "home", UsedPorts: map[int]string{3018: "grafana"}})
	if got := codesOf(a)["port-in-use"]; len(got) != 1 || got[0] != "home listens on port 3018 on this machine (host network), which grafana already uses." {
		t.Errorf("port-in-use %v", got)
	}
	a = Analyze(context.Background(), strings.Replace(text, `"3018"`, `"7080"`, 1), Options{Slug: "home"})
	if got := codesOf(a)["port-reserved"]; len(got) != 1 || !strings.Contains(got[0], "Yard itself") {
		t.Errorf("port-reserved %v", got)
	}
}

func TestErrorsCarryLines(t *testing.T) {
	a := Analyze(context.Background(), read(t, "broken-yaml.yml"), Options{})
	if a.Valid || len(a.Errors) != 1 || a.Errors[0].Line < 3 || a.Errors[0].Line > 4 {
		t.Errorf("yaml error = %+v", a.Errors)
	}
	a = Analyze(context.Background(), read(t, "broken-schema.yml"), Options{})
	if a.Valid || len(a.Errors) != 1 || a.Errors[0].Line != 4 {
		t.Errorf("schema error = %+v", a.Errors)
	}
}

func TestEmptyAndServicelessFiles(t *testing.T) {
	for _, text := range []string{"", "   \n", "volumes:\n  a: {}\n"} {
		a := Analyze(context.Background(), text, Options{})
		if a.Valid || len(a.Errors) != 1 {
			t.Errorf("Analyze(%q) = %+v", text, a)
		}
	}
}

func TestSecretNamesAndPlaceholders(t *testing.T) {
	for name, want := range map[string]bool{
		"DB_PASSWORD": true, "JWT_SECRET": true, "API_KEY": true, "AUTH_TOKEN": true, "SALT": true,
		"DB_PASSWORD_FILE": false, "SSH_KEY_PATH": false, "TZ": false, "DB_USERNAME": false, "UPLOAD_LOCATION": false,
	} {
		if got := IsSecretName(name); got != want {
			t.Errorf("IsSecretName(%q) = %v, want %v", name, got, want)
		}
	}
	for v, want := range map[string]bool{"": true, "changeme": true, "Postgres": true, "your_password_here": true, "<token>": true, "k3J9xQ": false} {
		if got := IsPlaceholder(v); got != want {
			t.Errorf("IsPlaceholder(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestGenerateSecret(t *testing.T) {
	a, err := GenerateSecret(32)
	b, _ := GenerateSecret(32)
	if err != nil || len(a) != 32 || a == b || strings.Trim(a, secretAlphabet) != "" {
		t.Errorf("secrets %q %q (%v)", a, b, err)
	}
}

func TestEnvRoundTrip(t *testing.T) {
	in := []EnvVar{{"A", "plain"}, {"B", "has space"}, {"C", "it's"}, {"D", ""}, {"E", "$HOME and \"quotes\""}}
	text := FormatEnv(in)
	out, err := ParseEnv(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != len(in) {
		t.Fatalf("parsed %+v from %q", out, text)
	}
	for i := range in {
		if out[i] != in[i] {
			t.Errorf("var %d = %+v, want %+v (text %q)", i, out[i], in[i], text)
		}
	}
}

func TestFilesLabel(t *testing.T) {
	base := func(label string) string {
		return "services:\n  app:\n    image: x:1\n    volumes:\n      - ./data:/app/pb_data\n      - blobs:/blobs\n    labels:\n      yard.files: \"" + label + "\"\nvolumes:\n  blobs:\n"
	}
	ok := Analyze(context.Background(), base("/app/pb_data/storage/, /blobs"), Options{})
	if !ok.Valid || len(ok.Services[0].Files) != 2 || ok.Services[0].Files[0] != "/app/pb_data/storage" || ok.Services[0].Files[1] != "/blobs" {
		t.Fatalf("valid label: %+v %+v", ok.Services[0].Files, ok.Errors)
	}
	for label, want := range map[string]string{
		"/elsewhere":         "/elsewhere is not inside any volume",
		"relative/x":         "relative/x, which is not an absolute path",
		"/blobs,/blobs/":     "/blobs twice",
		"/app/pb_data_other": "not inside any volume",
	} {
		a := Analyze(context.Background(), base(label), Options{})
		if a.Valid || len(a.Errors) != 1 || !strings.Contains(a.Errors[0].Message, strings.Fields(want)[0]) && !strings.Contains(a.Errors[0].Message, want) {
			t.Errorf("%q: valid=%v errors=%+v", label, a.Valid, a.Errors)
		}
	}
}

func TestFilesOwnedLabel(t *testing.T) {
	base := func(owned string) string {
		return "services:\n  app:\n    image: x:1\n    volumes:\n      - /mnt/d/media:/data\n    labels:\n      yard.files: /data\n      yard.files.owned: \"" + owned + "\"\n"
	}
	ok := Analyze(context.Background(), base("/data/media/, /data/tv"), Options{})
	if !ok.Valid || len(ok.Services[0].Owned) != 2 || ok.Services[0].Owned[0] != "/data/media" || ok.Services[0].Owned[1] != "/data/tv" {
		t.Fatalf("valid label: %+v %+v", ok.Services[0].Owned, ok.Errors)
	}
	for label, want := range map[string]string{
		"/elsewhere":              "not inside a yard.files path",
		"media":                   "not an absolute path",
		"/data/media,/data/media": "twice",
	} {
		a := Analyze(context.Background(), base(label), Options{})
		if a.Valid || len(a.Errors) != 1 || a.Errors[0].Code != "files-owned-label" || !strings.Contains(a.Errors[0].Message, want) {
			t.Errorf("%q: valid=%v errors=%+v", label, a.Valid, a.Errors)
		}
	}
	// Without yard.files nothing is inside one.
	a := Analyze(context.Background(), "services:\n  app:\n    image: x:1\n    volumes:\n      - /mnt/d:/data\n    labels:\n      yard.files.owned: /data/x\n", Options{})
	if a.Valid {
		t.Errorf("owned without files must be refused: %+v", a.Errors)
	}
}
