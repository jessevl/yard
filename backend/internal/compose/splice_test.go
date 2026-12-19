// @file splice_test.go
// @description Settings changes leave the person's formatting alone: a fixture with four-space indents, blank lines between services, comments, quoted strings and a long-form port changes one service and every other byte stays; one test per kind of change, a CRLF variant, a file without a final newline, and the cases that fall back to writing the whole file (flow style, aliases across services, document markers) and say so.
package compose

import (
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const oddFile = `# my server's stack

x-common: &common
    restart: "no"

services:

    # the web app
    web:
        image: "ghcr.io/example/web:1.2.3"
        restart: unless-stopped   # keep it up
        ports:
            - "8080:80"
            - target: 443
              published: 8443
        environment:
            TZ: 'Europe/Amsterdam'
            MODE: prod
        labels:
            - yard.name=Photos
            - traefik.enable=true

    # the database
    db:
        image: postgres:16
        volumes:
            - data:/var/lib/postgresql/data


        environment:
            - POSTGRES_DB=app
    cache:
        image: redis:7   # tiny
        command: ["redis-server", "--appendonly", "yes"]
    # trailing note about volumes

volumes:
    data: {}
`

// fullEncode is what the whole-file encoder produces for the same changes: the tree every splice must parse to.
func fullEncode(t *testing.T, text string, changes []Change) any {
	t.Helper()
	root, services, err := parseServices(text)
	if err != nil {
		t.Fatal(err)
	}
	res := &SettingsResult{}
	for _, ch := range changes {
		if err := applyChange(root, mapGet(services, ch.Service), ch, res); err != nil {
			t.Fatal(err)
		}
	}
	out, err := encodeNode(root, 2)
	if err != nil {
		t.Fatal(err)
	}
	return parsed(t, out)
}

func parsed(t *testing.T, text string) any {
	t.Helper()
	var v any
	if err := yaml.Unmarshal([]byte(text), &v); err != nil {
		t.Fatalf("result does not parse: %v\n%s", err, text)
	}
	return v
}

// outside returns the text without the lines of one service's block (from `name:` to the next line indented at most four spaces).
func outside(text, name string) string {
	var out []string
	in := false
	for _, l := range strings.SplitAfter(text, "\n") {
		trim := strings.TrimSpace(l)
		if !in && indentOf(l) == 4 && strings.HasPrefix(trim, name+":") {
			in = true
			out = append(out, l)
			continue
		}
		if in {
			if trim == "" || indentOf(l) > 4 {
				continue
			}
			in = false
		}
		out = append(out, l)
	}
	return strings.Join(out, "")
}

func str(s string) *string { return &s }

func TestSpliceChangeKinds(t *testing.T) {
	ports := []PortSetting{{Host: "9090", Container: "80"}}
	folders := []FolderSetting{{Source: "/mnt/x", Target: "/x", ReadOnly: true}}
	devices := []string{"/dev/dri:/dev/dri"}
	labels := []LabelSetting{{Key: "yard.name", Value: "Pictures"}}
	env := []EnvChange{{Name: "TZ", Keep: true}, {Name: "MODE", Value: "dev"}, {Name: "NEW", Value: "1"}}
	cases := map[string]Change{
		"restart": {Service: "web", Restart: str("always")},
		"remove":  {Service: "web", Restart: str("")},
		"mem":     {Service: "web", MemLimit: str("512m")},
		"cpus":    {Service: "web", CPUs: str("1.5")},
		"ports":   {Service: "web", Ports: &ports},
		"folders": {Service: "web", Folders: &folders},
		"devices": {Service: "web", Devices: &devices},
		"labels":  {Service: "web", Labels: &labels},
		"env":     {Service: "web", Env: &env},
	}
	for name, ch := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := ApplySettings(oddFile, []Change{ch})
			if err != nil {
				t.Fatal(err)
			}
			if res.Reformatted {
				t.Fatalf("the file was reformatted:\n%s", res.Compose)
			}
			if got, want := outside(res.Compose, "web"), outside(oddFile, "web"); got != want {
				t.Errorf("bytes outside web changed:\n--- got\n%s\n--- want\n%s", got, want)
			}
			if !reflect.DeepEqual(parsed(t, res.Compose), fullEncode(t, oddFile, []Change{ch})) {
				t.Errorf("the spliced file means something else:\n%s", res.Compose)
			}
			if !strings.Contains(res.Compose, "\n        image: \"ghcr.io/example/web:1.2.3\"") {
				t.Errorf("the block lost the file's indent or quoting:\n%s", res.Compose)
			}
		})
	}
}

func TestSpliceKeepsOtherServicesAndComments(t *testing.T) {
	res, err := ApplySettings(oddFile, []Change{{Service: "db", Restart: str("always")}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Reformatted {
		t.Fatal("reformatted")
	}
	if outside(res.Compose, "db") != outside(oddFile, "db") {
		t.Errorf("bytes outside db changed:\n%s", res.Compose)
	}
	for _, keep := range []string{"# the database\n    db:", "\n\n    # the web app\n    web:", "    # trailing note about volumes\n\nvolumes:", "TZ: 'Europe/Amsterdam'", "restart: unless-stopped   # keep it up", "command: [\"redis-server\"", "image: redis:7   # tiny", "restart: always"} {
		if !strings.Contains(res.Compose, keep) {
			t.Errorf("lost %q:\n%s", keep, res.Compose)
		}
	}
}

func TestSpliceNoOpChangeIsByteIdentical(t *testing.T) {
	res, err := ApplySettings(oddFile, []Change{{Service: "web", Restart: str("unless-stopped")}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Compose != oddFile || res.Reformatted {
		t.Errorf("a change that changes nothing rewrote the file:\n%s", res.Compose)
	}
}

func TestSpliceTwoServicesIncludingTheLast(t *testing.T) {
	changes := []Change{{Service: "web", MemLimit: str("1g")}, {Service: "cache", Restart: str("always")}}
	res, err := ApplySettings(oddFile, changes)
	if err != nil {
		t.Fatal(err)
	}
	if res.Reformatted {
		t.Fatalf("reformatted:\n%s", res.Compose)
	}
	if !strings.Contains(res.Compose, "    # trailing note about volumes\n\nvolumes:\n    data: {}\n") || !strings.Contains(res.Compose, "# the database\n    db:") {
		t.Errorf("neighbours changed:\n%s", res.Compose)
	}
	if !reflect.DeepEqual(parsed(t, res.Compose), fullEncode(t, oddFile, changes)) {
		t.Errorf("different meaning:\n%s", res.Compose)
	}
}

func TestSpliceKeepsCRLF(t *testing.T) {
	crlf := strings.ReplaceAll(oddFile, "\n", "\r\n")
	res, err := ApplySettings(crlf, []Change{{Service: "web", Restart: str("always")}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Reformatted {
		t.Fatal("reformatted")
	}
	if strings.Contains(strings.ReplaceAll(res.Compose, "\r\n", ""), "\n") {
		t.Errorf("a bare LF crept in:\n%q", res.Compose)
	}
	if outside(res.Compose, "web") != outside(crlf, "web") {
		t.Errorf("bytes outside web changed")
	}
	if !strings.Contains(res.Compose, "restart: always # keep it up\r\n") {
		t.Errorf("change missing:\n%q", res.Compose)
	}
}

func TestSpliceFileWithoutFinalNewline(t *testing.T) {
	text := "services:\n    web:\n        image: nginx\n        restart: \"no\""
	res, err := ApplySettings(text, []Change{{Service: "web", Restart: str("always")}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Reformatted || res.Compose != "services:\n    web:\n        image: nginx\n        restart: always" {
		t.Errorf("got %q reformatted=%v", res.Compose, res.Reformatted)
	}
}

func TestSpliceFallsBackAndSaysSo(t *testing.T) {
	labelChange := Change{Service: "web", Labels: &[]LabelSetting{{Key: "yard.name", Value: "B"}}}
	restart := Change{Service: "web", Restart: str("always")}
	cases := map[string]struct {
		text   string
		change Change
	}{
		"flow style service":    {"services:\n    web: {image: nginx, restart: \"no\"}\n    db:\n        image: pg\n", restart},
		"flow style services":   {"services: {web: {image: nginx}}\n", restart},
		"alias across services": {"x-base: &base\n    image: nginx\nservices:\n    web: *base\n    db:\n        <<: *base\n", restart},
		"shared labels":         {"x-l: &l\n    yard.name: A\nservices:\n    web:\n        image: a\n        labels: *l\n    db:\n        image: b\n        labels: *l\n", labelChange},
		"document marker":       {"---\nservices:\n    web:\n        image: nginx\n", restart},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := ApplySettings(c.text, []Change{c.change})
			if err != nil {
				t.Fatal(err)
			}
			if !res.Reformatted {
				t.Errorf("a fallback must say so:\n%s", res.Compose)
			}
			if !reflect.DeepEqual(parsed(t, res.Compose), fullEncode(t, c.text, []Change{c.change})) {
				t.Errorf("fallback differs from the whole-file encoding:\n%s", res.Compose)
			}
		})
	}
}

func TestSpliceNoChangesIsUntouched(t *testing.T) {
	res, err := ApplySettings(oddFile, nil)
	if err != nil || res.Compose != oddFile || res.Reformatted {
		t.Errorf("err=%v", err)
	}
}
