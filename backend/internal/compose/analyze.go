// @file analyze.go
// @description Reads a compose file with compose-go and reports "What Yard found": services and roles, ports and the likely web port, folders to create, variables and which are secrets, warnings, and errors with line numbers.
// Used by: internal/deploy (POST /api/yard/apps/analyze, create and edit).
//
// Analysis is pure: it never touches the host. The caller says which folders exist and which host ports other apps
// hold. Variables are interpolated from the values given plus placeholders for the missing ones, so a file with empty
// secrets still loads and the editor can show everything at once instead of failing on the first missing value.
package compose

import (
	"context"
	"io"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/compose-spec/compose-go/v2/loader"
	"github.com/compose-spec/compose-go/v2/template"
	"github.com/compose-spec/compose-go/v2/types"
	"github.com/sirupsen/logrus"
	"go.yaml.in/yaml/v3"
)

func init() {
	// compose-go logs through logrus ("The X variable is not set"). Yard reports those itself, and a library
	// writing to stderr would end up in Yard's container log with every keystroke in the editor.
	logrus.SetOutput(io.Discard)
}

// DefaultAppsDir is where Yard keeps one directory per app.
const DefaultAppsDir = "/srv/yard/apps"

// Labels Yard reads from compose services.
const (
	LabelName      = "yard.name"
	LabelIcon      = "yard.icon"
	LabelWebPort   = "yard.web-port"
	LabelDB        = "yard.db"
	LabelHealthURL = "yard.health-url"
	LabelFiles     = "yard.files"
	LabelOwned     = "yard.files.owned"
	// LabelNetwork says a service is meant to run on the host network: "host" is the only value.
	LabelNetwork = "yard.network"
)

// NetworkHost is the one value of LabelNetwork.
const NetworkHost = "host"

// Analyze reads text as a compose file. It always returns an Analysis: a file that cannot be read comes back with
// Valid false and its errors, never as a Go error.
func Analyze(ctx context.Context, text string, opts Options) Analysis {
	a := Analysis{Services: []Service{}, Ports: []Port{}, Folders: []Folder{}, Volumes: []string{}, Variables: []Variable{}, Warnings: []Finding{}, Errors: []Finding{}}
	if opts.AppsDir == "" {
		opts.AppsDir = DefaultAppsDir
	}
	if opts.Slug == "" {
		opts.Slug = "new-app"
	}
	dir := path.Join(opts.AppsDir, opts.Slug)

	d, err := parseDoc(text)
	if err != nil {
		a.Errors = append(a.Errors, Finding{Code: "invalid", Message: cleanYAMLError(err.Error()), Line: (&doc{}).errorLine(err.Error())})
		return a
	}
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(text), &raw); err != nil {
		a.Errors = append(a.Errors, Finding{Code: "invalid", Message: cleanYAMLError(err.Error()), Line: (&doc{}).errorLine(err.Error())})
		return a
	}
	if svcs, ok := raw["services"].(map[string]any); !ok || len(svcs) == 0 {
		msg := "The file has no services. Add a services: section with at least one service."
		if len(text) == 0 || strings.TrimSpace(text) == "" {
			msg = "The file is empty."
		}
		a.Errors = append(a.Errors, Finding{Code: "invalid", Message: msg, Line: 1})
		return a
	}

	given := map[string]string{}
	for _, v := range opts.Env {
		given[v.Name] = v.Value
	}
	a.Variables = variables(raw, given, d)

	env := types.Mapping{}
	for k, v := range given {
		env[k] = v
	}
	for _, v := range a.Variables {
		if _, ok := env[v.Name]; !ok && v.Status == "missing" {
			env[v.Name] = placeholderFor(v.Name)
		}
	}
	proj, err := loader.LoadWithContext(ctx, types.ConfigDetails{
		WorkingDir:  dir,
		ConfigFiles: []types.ConfigFile{{Filename: path.Join(dir, "compose.yml"), Content: []byte(text)}},
		Environment: env,
	}, func(o *loader.Options) {
		o.SetProjectName(opts.Slug, true)
		// Paths are resolved below with the slash path package, so analysis gives the same answer on any OS.
		o.ResolvePaths = false
		// env_file and label_file may name files Yard has not written yet.
		o.SkipResolveEnvironment = true
		o.SkipResolveLabels = true
		o.SkipInclude = true
	})
	if err != nil {
		msg := cleanComposeError(err.Error())
		a.Errors = append(a.Errors, Finding{Code: "invalid", Message: msg, Line: d.errorLine(err.Error())})
		return a
	}

	fillServices(&a, proj, d, dir, opts)
	warn(&a, proj, d, opts)
	a.Valid = len(a.Errors) == 0
	return a
}

// placeholderFor is the stand-in value for a variable that has none, only so the file loads: a port gets 0 (random),
// anything else 1, which fits ports, counts and image tags alike.
func placeholderFor(name string) string {
	up := strings.ToUpper(name)
	switch {
	case strings.HasSuffix(up, "PORT"):
		return "0"
	case pathLike(up):
		// A folder variable must not turn into a named volume called "1".
		return unsetPrefix + name
	}
	return "1"
}

// unsetPrefix starts the stand-in for a missing folder variable. Folders under it are not listed: the variable is, as missing.
const unsetPrefix = "/yard-unset/"

func pathLike(up string) bool {
	for _, s := range []string{"LOCATION", "DIR", "PATH", "FOLDER", "ROOT", "DATA", "HOME", "VOLUME"} {
		if strings.HasSuffix(up, s) {
			return true
		}
	}
	return false
}

// variables lists every ${NAME} the file uses, with where it is used and what it still needs.
func variables(raw map[string]any, given map[string]string, d *doc) []Variable {
	all := template.ExtractVariables(raw, nil)
	byService := map[string][]string{}
	for _, name := range d.order("services") {
		svc, _ := raw["services"].(map[string]any)[name].(map[string]any)
		for v := range template.ExtractVariables(svc, nil) {
			byService[v] = append(byService[v], name)
		}
	}
	out := make([]Variable, 0, len(all))
	for name, v := range all {
		secret := IsSecretName(name)
		val, hasVal := given[name]
		hasVal = hasVal && val != ""
		out = append(out, Variable{Name: name, Services: byService[name], Required: v.Required, Secret: secret})
		cur := &out[len(out)-1]
		switch {
		case hasVal:
			cur.Status = "set"
			if secret {
				cur.Generate = IsPlaceholder(val)
			} else {
				cur.Value = val
			}
		case v.DefaultValue != "" || v.PresenceValue != "":
			cur.Status = "default"
			if secret {
				cur.Generate = IsPlaceholder(v.DefaultValue)
			} else {
				cur.Default = v.DefaultValue
			}
		default:
			cur.Status = "missing"
			cur.Generate = secret
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// fillServices fills services, ports, the web port, folders and named volumes.
func fillServices(a *Analysis, proj *types.Project, d *doc, dir string, opts Options) {
	names := d.order("services")
	// Anything the loader found that the order list missed (merge keys), appended by name.
	var extra []string
	for n := range proj.Services {
		if !slices.Contains(names, n) {
			extra = append(extra, n)
		}
	}
	sort.Strings(extra)
	names = append(names, extra...)

	folders := map[string]*Folder{}
	var folderOrder []string
	var label *WebPort
	for _, name := range names {
		s, ok := proj.Services[name]
		if !ok {
			continue
		}
		img, tag := splitImage(s.Image)
		svc := Service{
			Name: name, Image: s.Image, Tag: tag, Healthcheck: s.HealthCheck != nil && !s.HealthCheck.Disable && len(s.HealthCheck.Test) > 0 && s.HealthCheck.Test[0] != "NONE",
			Build: s.Build != nil, Privileged: s.Privileged, HostNetwork: s.NetworkMode == "host", Restart: s.Restart,
			Line: d.keyLine("services", name),
		}
		svc.Database = databaseKind(img, s.Labels[LabelDB])
		svc.Files = filesPaths(a, s, name, d)
		svc.Owned = ownedPaths(a, s, name, d, svc.Files)
		for _, p := range s.Ports {
			a.Ports = append(a.Ports, portOf(name, p, d))
		}
		for _, e := range s.Expose {
			if n, err := strconv.Atoi(strings.SplitN(e, "/", 2)[0]); err == nil && !slices.ContainsFunc(a.Ports, func(p Port) bool { return p.Service == name && p.Container == n }) {
				a.Ports = append(a.Ports, Port{Service: name, Container: n, Proto: "tcp", Line: d.line("services", name, "expose")})
			}
		}
		if wp, err := strconv.Atoi(s.Labels[LabelWebPort]); err == nil && label == nil {
			label = &WebPort{Service: name, Container: wp, Source: "label"}
		}
		for i, v := range s.Volumes {
			if v.Type != types.VolumeTypeBind {
				continue
			}
			if strings.HasPrefix(v.Source, unsetPrefix) {
				continue
			}
			line := d.line("services", name, "volumes", strconv.Itoa(i))
			addFolder(folders, &folderOrder, a, v, name, dir, line, opts)
		}
		a.Services = append(a.Services, svc)
	}
	for _, p := range folderOrder {
		a.Folders = append(a.Folders, *folders[p])
	}
	for v := range proj.Volumes {
		a.Volumes = append(a.Volumes, v)
	}
	sort.Strings(a.Volumes)

	a.WebPort = chooseWebPort(a, label)
	for i := range a.Services {
		s := &a.Services[i]
		switch {
		case s.Database != "":
			s.Role = RoleDatabase
		case a.WebPort != nil && a.WebPort.Service == s.Name, hasWebPort(a.Ports, s.Name):
			s.Role = RoleWeb
		default:
			s.Role = RoleWorker
		}
	}
	a.Labels = collectLabels(proj, names)
}

func portOf(service string, p types.ServicePortConfig, d *doc) Port {
	out := Port{Service: service, Container: int(p.Target), Proto: p.Protocol, HostIP: p.HostIP}
	if out.Proto == "" {
		out.Proto = "tcp"
	}
	if n, err := strconv.Atoi(p.Published); err == nil {
		out.Published = n
	}
	out.Line = d.line("services", service, "ports")
	return out
}

// nonWebPorts are well-known ports that are not a web interface: SSH, mail, DNS, SMB, databases, MQTT.
var nonWebPorts = map[int]bool{
	21: true, 22: true, 25: true, 53: true, 110: true, 139: true, 143: true, 445: true, 465: true, 587: true, 993: true, 995: true,
	1883: true, 3306: true, 5353: true, 5432: true, 6379: true, 8883: true, 11211: true, 27017: true,
}

func webCandidate(p Port) bool {
	return p.Proto == "tcp" && !nonWebPorts[p.Container] && !nonWebPorts[p.Published]
}

func hasWebPort(ports []Port, service string) bool {
	return slices.ContainsFunc(ports, func(p Port) bool { return p.Service == service && p.Published > 0 && webCandidate(p) })
}

// chooseWebPort prefers the yard.web-port label, then the first published port in file order that is not a known
// non-web port, then the first exposed one. Database services never supply it.
func chooseWebPort(a *Analysis, label *WebPort) *WebPort {
	isDB := func(service string) bool {
		return slices.ContainsFunc(a.Services, func(s Service) bool { return s.Name == service && s.Database != "" })
	}
	if label != nil {
		for _, p := range a.Ports {
			if p.Service == label.Service && p.Container == label.Container {
				label.Published = p.Published
			}
		}
		return label
	}
	for _, published := range []bool{true, false} {
		for _, p := range a.Ports {
			if isDB(p.Service) || !webCandidate(p) || (p.Published > 0) != published {
				continue
			}
			return &WebPort{Service: p.Service, Container: p.Container, Published: p.Published, Source: "guess"}
		}
	}
	return nil
}

func collectLabels(proj *types.Project, order []string) Labels {
	var l Labels
	for _, name := range order {
		s, ok := proj.Services[name]
		if !ok {
			continue
		}
		if v := s.Labels[LabelName]; v != "" && l.Name == "" {
			l.Name = v
		}
		if v := s.Labels[LabelIcon]; v != "" && l.Icon == "" {
			l.Icon = v
		}
		if v := s.Labels[LabelHealthURL]; v != "" && l.HealthURL == "" {
			l.HealthURL = v
		}
		if n, err := strconv.Atoi(s.Labels[LabelWebPort]); err == nil && l.WebPort == 0 {
			l.WebPort = n
		}
		if v := s.Labels[LabelNetwork]; v != "" && l.Network == "" {
			l.Network = v
		}
	}
	return l
}

// splitImage splits a reference into its repository and tag; a reference without a tag or digest is "latest".
func splitImage(ref string) (repo, tag string) {
	if ref == "" {
		return "", ""
	}
	if i := strings.Index(ref, "@"); i >= 0 {
		return ref[:i], "" // pinned by digest: nothing floats
	}
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		return ref[:i], ref[i+1:]
	}
	return ref, "latest"
}

// dbImages maps parts of image names to a database kind. The first match wins, so list specific names first.
var dbImages = []struct{ part, kind string }{
	{"pgvecto", "postgres"}, {"postgres", "postgres"}, {"mariadb", "mariadb"}, {"mysql", "mysql"}, {"mongo", "mongo"},
	{"valkey", "redis"}, {"keydb", "redis"}, {"redis", "redis"}, {"memcached", "memcached"}, {"couchdb", "couchdb"},
	{"influxdb", "influxdb"}, {"clickhouse", "clickhouse"},
}

// databaseKind is the kind of database a service is, "" when it is not one. The yard.db label wins over the image name.
func databaseKind(repo, label string) string {
	if label != "" {
		return label
	}
	base := strings.ToLower(path.Base(repo))
	for _, d := range dbImages {
		if strings.Contains(base, d.part) {
			return d.kind
		}
	}
	return ""
}

func cleanYAMLError(msg string) string {
	return strings.TrimSpace(strings.TrimPrefix(msg, "yaml: "))
}

var falseSchema = regexp.MustCompile(`(\S+) false schema`)

// cleanComposeError drops the "validating /srv/yard/apps/x/compose.yml:" prefix compose-go adds; the editor already
// knows which file it is.
func cleanComposeError(msg string) string {
	msg = falseSchema.ReplaceAllString(msg, "$1 is not a setting compose knows.")
	if i := strings.Index(msg, "compose.yml: "); strings.HasPrefix(msg, "validating ") && i >= 0 {
		msg = msg[i+len("compose.yml: "):]
	}
	return strings.TrimSpace(strings.TrimPrefix(msg, "yaml: "))
}
