// @file settings.go
// @description The Settings tab's view of a compose file: each service's restart policy, memory and CPU limits, published ports, folders and volumes, devices, `yard.*` labels and environment, read into plain fields, and changes to those fields applied to the compose text. Pure functions over the text: nothing is written or deployed here; the editor puts the new text in its draft and saving goes through the usual compose save and redeploy.
// Used by: internal/deploy (POST /api/yard/apps/settings).
//
// Edits go through the YAML node tree, and only the blocks of the services that changed are written back into the person's text (splice.go): everything else, including line endings, stays byte for byte. Where a block cannot be spliced (flow style, anchors or aliases, document markers) the whole file is written again with two-space indents and no blank lines between blocks, comments and anchors kept, and `Reformatted` says so. Only the simple short forms are editable (`8080:80/tcp`, `./data:/data:ro`, `KEY: value`, `KEY=value`); an entry written in the long form is kept exactly as it is and counted in `Locked`. A secret-looking variable's value is never returned: it is masked, and replacing it writes `${NAME}` in the file and hands the value back as a variable for .env, where Yard seals it.
package compose

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// PortSetting is one published or exposed port in the short form: [ip:]host:container[/proto].
type PortSetting struct {
	// IP restricts the host address; empty binds every address.
	IP string `json:"ip,omitempty"`
	// Host is the published port, empty when the port is only exposed.
	Host      string `json:"host,omitempty"`
	Container string `json:"container"`
	Proto     string `json:"proto"`
}

// FolderSetting is one bind mount or named volume in the short form: source:target[:ro].
type FolderSetting struct {
	Source   string `json:"source"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly"`
	// Kind is "bind" for a path and "volume" for a named volume.
	Kind string `json:"kind"`
}

// LabelSetting is one `yard.*` label.
type LabelSetting struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// EnvSetting is one entry of a service's `environment`.
type EnvSetting struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// Secret: the name says it holds a secret. Its value is not returned (Masked) unless it is plain text that is not a secret.
	Secret bool `json:"secret"`
	Masked bool `json:"masked"`
	// Ref is the variable the entry points at (`${NAME}`), whose value is in .env.
	Ref string `json:"ref,omitempty"`
}

// ServiceSettings is what the Settings tab edits of one service.
type ServiceSettings struct {
	Name     string          `json:"name"`
	Image    string          `json:"image,omitempty"`
	Restart  string          `json:"restart"`
	MemLimit string          `json:"memLimit"`
	CPUs     string          `json:"cpus"`
	Ports    []PortSetting   `json:"ports"`
	Folders  []FolderSetting `json:"folders"`
	Devices  []string        `json:"devices"`
	Labels   []LabelSetting  `json:"labels"`
	Env      []EnvSetting    `json:"env"`
	// GPU is read only: the service reserves a GPU. Change it in the Compose tab.
	GPU bool `json:"gpu"`
	// Locked counts entries written in a form the tab does not edit (long-form ports and volumes); they are kept.
	Locked int `json:"locked"`
}

// EnvChange is one environment entry the person wants. An entry of the service that is not in the list is removed.
type EnvChange struct {
	Name string `json:"name"`
	// Keep leaves the file's entry untouched (the only way to keep a masked secret).
	Keep  bool   `json:"keep"`
	Value string `json:"value"`
	// Generate asks for a random value for a secret; the value is made when the app is saved.
	Generate bool `json:"generate"`
}

// Change replaces some fields of one service. A nil field is left alone; an empty string or list removes the setting.
type Change struct {
	Service  string           `json:"service"`
	Restart  *string          `json:"restart,omitempty"`
	MemLimit *string          `json:"memLimit,omitempty"`
	CPUs     *string          `json:"cpus,omitempty"`
	Ports    *[]PortSetting   `json:"ports,omitempty"`
	Folders  *[]FolderSetting `json:"folders,omitempty"`
	Devices  *[]string        `json:"devices,omitempty"`
	Labels   *[]LabelSetting  `json:"labels,omitempty"`
	Env      *[]EnvChange     `json:"env,omitempty"`
}

// VariableSet is a value for .env that a change produced: a replaced or generated secret.
type VariableSet struct {
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"`
	Generate bool   `json:"generate,omitempty"`
}

// SettingsResult is the compose text after the changes, its settings, and the variables to set.
type SettingsResult struct {
	Compose   string            `json:"compose"`
	Services  []ServiceSettings `json:"services"`
	Variables []VariableSet     `json:"variables"`
	// Reformatted: the whole file was written again in Yard's layout (two-space indents, no blank lines between blocks) because a changed service could not be edited in place; comments stay.
	Reformatted bool `json:"reformatted"`
}

var (
	restartPolicy = regexp.MustCompile(`^(no|always|unless-stopped|on-failure(:[0-9]{1,3})?)$`)
	memLimitValue = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?([bBkKmMgG][bB]?)?$`)
	cpusValue     = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	deviceValue   = regexp.MustCompile(`^/dev/[A-Za-z0-9_./-]+(:/dev/[A-Za-z0-9_./-]+)?(:[rwm]{1,3})?$`)
	portNumber    = regexp.MustCompile(`^[0-9]{1,5}$`)
	hostIPValue   = regexp.MustCompile(`^[0-9a-fA-F.:\[\]]{3,45}$`)
	refValue      = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)(?:[:?-][^}]*)?\}$`)
	folderSource  = regexp.MustCompile(`^[^:\n\r]+$`)
)

// ReadSettings lists every service's editable settings.
func ReadSettings(text string) ([]ServiceSettings, error) {
	_, services, err := parseServices(text)
	if err != nil {
		return nil, err
	}
	out := []ServiceSettings{}
	for i := 0; i+1 < len(services.Content); i += 2 {
		out = append(out, readService(services.Content[i].Value, services.Content[i+1]))
	}
	return out, nil
}

// ApplySettings applies the changes to the text and returns the new text with the settings read back from it.
func ApplySettings(text string, changes []Change) (*SettingsResult, error) {
	root, services, err := parseServices(text)
	if err != nil {
		return nil, err
	}
	res := &SettingsResult{Variables: []VariableSet{}}
	// Measure the changed services' blocks in the original text before the tree is touched.
	var spans map[string]*serviceSpan
	canSplice := len(changes) > 0 && spliceable(text, services)
	if canSplice {
		var names []string
		seen := map[string]bool{}
		for _, ch := range changes {
			if !seen[ch.Service] {
				seen[ch.Service] = true
				names = append(names, ch.Service)
			}
		}
		spans = spansOf(splitLines(text), root, services, names)
	}
	for _, ch := range changes {
		svc := mapGet(services, ch.Service)
		if svc == nil || svc.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("the file has no service %q", ch.Service)
		}
		if err := applyChange(root, svc, ch, res); err != nil {
			return nil, fmt.Errorf("service %s: %w", ch.Service, err)
		}
	}
	out := text
	if len(changes) > 0 {
		spliced, ok := "", false
		if canSplice {
			spliced, ok = splice(text, spans, root)
		}
		if ok {
			out = spliced
		} else {
			full, err := encodeNode(root, 2)
			if err != nil {
				return nil, fmt.Errorf("write the file: %w", err)
			}
			out = full
			res.Reformatted = true
		}
	}
	res.Compose = out
	if res.Services, err = ReadSettings(out); err != nil {
		return nil, err
	}
	return res, nil
}

// parseServices returns the document's root mapping and its `services` mapping.
func parseServices(text string) (root, services *yaml.Node, err error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return nil, nil, fmt.Errorf("the file is not valid YAML: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("the file has no services")
	}
	services = mapGet(doc.Content[0], "services")
	if services == nil || services.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("the file has no services")
	}
	return &doc, services, nil
}

// mapGet is the value of a key in a mapping node, or nil.
func mapGet(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return resolve(m.Content[i+1])
		}
	}
	return nil
}

// resolve follows an alias to the node it names.
func resolve(n *yaml.Node) *yaml.Node {
	for n != nil && n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	return n
}

func mapSet(m *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			// Keep the key's comments and replace the value's content.
			old := m.Content[i+1]
			value.HeadComment, value.LineComment, value.FootComment = old.HeadComment, old.LineComment, old.FootComment
			m.Content[i+1] = value
			return
		}
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

func mapDel(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

func scalar(v string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v} }

// scalarText is a scalar's text, with the quoting of the file ignored.
func scalarText(n *yaml.Node) string {
	n = resolve(n)
	if n == nil || n.Kind != yaml.ScalarNode {
		return ""
	}
	return n.Value
}

func readService(name string, n *yaml.Node) ServiceSettings {
	s := ServiceSettings{Name: name, Ports: []PortSetting{}, Folders: []FolderSetting{}, Devices: []string{}, Labels: []LabelSetting{}, Env: []EnvSetting{}}
	n = resolve(n)
	if n == nil || n.Kind != yaml.MappingNode {
		return s
	}
	s.Image = scalarText(mapGet(n, "image"))
	s.Restart = scalarText(mapGet(n, "restart"))
	s.MemLimit = scalarText(mapGet(n, "mem_limit"))
	s.CPUs = scalarText(mapGet(n, "cpus"))
	if seq := mapGet(n, "ports"); seq != nil && seq.Kind == yaml.SequenceNode {
		for _, e := range seq.Content {
			if p, ok := parsePort(scalarText(e)); ok && resolve(e).Kind == yaml.ScalarNode {
				s.Ports = append(s.Ports, p)
			} else {
				s.Locked++
			}
		}
	}
	if seq := mapGet(n, "volumes"); seq != nil && seq.Kind == yaml.SequenceNode {
		for _, e := range seq.Content {
			if f, ok := parseFolder(scalarText(e)); ok && resolve(e).Kind == yaml.ScalarNode {
				s.Folders = append(s.Folders, f)
			} else {
				s.Locked++
			}
		}
	}
	if seq := mapGet(n, "devices"); seq != nil && seq.Kind == yaml.SequenceNode {
		for _, e := range seq.Content {
			if v := scalarText(e); v != "" {
				s.Devices = append(s.Devices, v)
			}
		}
	}
	for _, kv := range pairs(mapGet(n, "labels")) {
		if strings.HasPrefix(kv.key, "yard.") {
			s.Labels = append(s.Labels, LabelSetting{Key: kv.key, Value: kv.value})
		}
	}
	for _, kv := range pairs(mapGet(n, "environment")) {
		e := EnvSetting{Name: kv.key, Value: kv.value, Secret: IsSecretName(kv.key)}
		if m := refValue.FindStringSubmatch(kv.value); m != nil {
			e.Ref = m[1]
		}
		if e.Secret {
			// A secret's text never leaves the server; a reference to a variable is only a name and says where it is.
			e.Masked = true
			if e.Ref == "" && kv.value == "" {
				e.Masked = false
			}
			e.Value = ""
		}
		s.Env = append(s.Env, e)
	}
	s.GPU = hasGPU(n)
	return s
}

// hasGPU reports whether the service reserves a device through `deploy.resources.reservations.devices`.
func hasGPU(n *yaml.Node) bool {
	for _, path := range [][]string{{"deploy", "resources", "reservations", "devices"}} {
		cur := n
		for _, seg := range path {
			if cur = mapGet(cur, seg); cur == nil {
				break
			}
		}
		if cur != nil && cur.Kind == yaml.SequenceNode && len(cur.Content) > 0 {
			return true
		}
	}
	return false
}

type pair struct{ key, value string }

// pairs reads a mapping or a list of KEY=value strings (labels and environment can be written either way).
func pairs(n *yaml.Node) []pair {
	if n == nil {
		return nil
	}
	var out []pair
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			out = append(out, pair{n.Content[i].Value, scalarText(n.Content[i+1])})
		}
	case yaml.SequenceNode:
		for _, e := range n.Content {
			k, v, _ := strings.Cut(scalarText(e), "=")
			if k != "" {
				out = append(out, pair{k, v})
			}
		}
	}
	return out
}

func parsePort(s string) (PortSetting, bool) {
	if s == "" {
		return PortSetting{}, false
	}
	p := PortSetting{Proto: "tcp"}
	body, proto, hasProto := strings.Cut(s, "/")
	if hasProto {
		if proto != "tcp" && proto != "udp" {
			return PortSetting{}, false
		}
		p.Proto = proto
	}
	parts := strings.Split(body, ":")
	switch len(parts) {
	case 1:
		p.Container = parts[0]
	case 2:
		p.Host, p.Container = parts[0], parts[1]
	case 3:
		p.IP, p.Host, p.Container = parts[0], parts[1], parts[2]
	default:
		return PortSetting{}, false
	}
	if !portNumber.MatchString(p.Container) || (p.Host != "" && !portNumber.MatchString(p.Host)) {
		return PortSetting{}, false
	}
	return p, true
}

func (p PortSetting) String() string {
	s := p.Container
	if p.Host != "" {
		s = p.Host + ":" + s
		if p.IP != "" {
			s = p.IP + ":" + s
		}
	}
	if p.Proto == "udp" {
		s += "/udp"
	}
	return s
}

func parseFolder(s string) (FolderSetting, bool) {
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 || parts[0] == "" || !strings.HasPrefix(parts[1], "/") {
		return FolderSetting{}, false
	}
	f := FolderSetting{Source: parts[0], Target: parts[1], Kind: "volume"}
	if strings.HasPrefix(parts[0], "/") || strings.HasPrefix(parts[0], ".") || strings.HasPrefix(parts[0], "~") || strings.HasPrefix(parts[0], "$") {
		f.Kind = "bind"
	}
	if len(parts) == 3 {
		switch parts[2] {
		case "ro":
			f.ReadOnly = true
		case "rw":
		default:
			return FolderSetting{}, false
		}
	}
	return f, true
}

func (f FolderSetting) String() string {
	s := f.Source + ":" + f.Target
	if f.ReadOnly {
		s += ":ro"
	}
	return s
}

func applyChange(root, svc *yaml.Node, ch Change, res *SettingsResult) error {
	if ch.Restart != nil {
		if *ch.Restart == "" {
			mapDel(svc, "restart")
		} else if !restartPolicy.MatchString(*ch.Restart) {
			return fmt.Errorf("%q is not a restart policy (no, always, unless-stopped or on-failure)", *ch.Restart)
		} else {
			mapSet(svc, "restart", scalar(*ch.Restart))
		}
	}
	if ch.MemLimit != nil {
		if *ch.MemLimit == "" {
			mapDel(svc, "mem_limit")
		} else if !memLimitValue.MatchString(*ch.MemLimit) {
			return fmt.Errorf("%q is not a memory size (for example 512m or 2g)", *ch.MemLimit)
		} else {
			mapSet(svc, "mem_limit", scalar(*ch.MemLimit))
		}
	}
	if ch.CPUs != nil {
		if v, err := strconv.ParseFloat(*ch.CPUs, 64); *ch.CPUs != "" && (err != nil || v <= 0 || !cpusValue.MatchString(*ch.CPUs)) {
			return fmt.Errorf("%q is not a number of CPUs (for example 1.5)", *ch.CPUs)
		}
		if *ch.CPUs == "" {
			mapDel(svc, "cpus")
		} else {
			// Compose reads cpus as a number; an untagged scalar is one.
			mapSet(svc, "cpus", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: *ch.CPUs})
		}
	}
	if ch.Ports != nil {
		items := make([]string, 0, len(*ch.Ports))
		for _, p := range *ch.Ports {
			if p.Proto == "" {
				p.Proto = "tcp"
			}
			if !portNumber.MatchString(p.Container) || (p.Host != "" && !portNumber.MatchString(p.Host)) || (p.Proto != "tcp" && p.Proto != "udp") || (p.IP != "" && !hostIPValue.MatchString(p.IP)) {
				return fmt.Errorf("port %q is not valid: use whole numbers and tcp or udp", p.String())
			}
			if p.IP != "" && p.Host == "" {
				return fmt.Errorf("port %q: an address needs a published port", p.String())
			}
			for _, n := range []string{p.Host, p.Container} {
				if v, _ := strconv.Atoi(n); n != "" && (v < 1 || v > 65535) {
					return fmt.Errorf("port %q is not between 1 and 65535", p.String())
				}
			}
			items = append(items, p.String())
		}
		replaceScalars(svc, "ports", items, func(s string) bool { _, ok := parsePort(s); return ok })
	}
	if ch.Folders != nil {
		items := make([]string, 0, len(*ch.Folders))
		for _, f := range *ch.Folders {
			if !folderSource.MatchString(f.Source) || !strings.HasPrefix(f.Target, "/") || strings.ContainsAny(f.Target, ":\n\r") {
				return fmt.Errorf("folder %q is not valid: the inside path starts with / and neither side holds a colon", f.String())
			}
			items = append(items, f.String())
		}
		replaceScalars(svc, "volumes", items, func(s string) bool { _, ok := parseFolder(s); return ok })
	}
	if ch.Devices != nil {
		for _, d := range *ch.Devices {
			if !deviceValue.MatchString(d) {
				return fmt.Errorf("device %q is not a /dev path", d)
			}
		}
		replaceScalars(svc, "devices", *ch.Devices, func(string) bool { return true })
	}
	if ch.Labels != nil {
		if err := applyLabels(svc, *ch.Labels); err != nil {
			return err
		}
	}
	if ch.Env != nil {
		if err := applyEnv(root, svc, ch.Service, *ch.Env, res); err != nil {
			return err
		}
	}
	return nil
}

// replaceScalars sets a list to the given strings while keeping the entries the editor cannot edit (those `editable` rejects, and any that are not scalars) in front of them.
func replaceScalars(svc *yaml.Node, key string, items []string, editable func(string) bool) {
	var kept []*yaml.Node
	if seq := mapGet(svc, key); seq != nil && seq.Kind == yaml.SequenceNode {
		for _, e := range seq.Content {
			if r := resolve(e); r.Kind != yaml.ScalarNode || !editable(r.Value) {
				kept = append(kept, e)
			}
		}
	}
	if len(kept) == 0 && len(items) == 0 {
		mapDel(svc, key)
		return
	}
	nodes := kept
	for _, it := range items {
		nodes = append(nodes, scalar(it))
	}
	mapSet(svc, key, &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Content: nodes})
}

func applyLabels(svc *yaml.Node, labels []LabelSetting) error {
	want := map[string]string{}
	var order []string
	for _, l := range labels {
		if !strings.HasPrefix(l.Key, "yard.") || strings.ContainsAny(l.Key, "=\n\r ") || strings.ContainsAny(l.Value, "\n\r") {
			return fmt.Errorf("label %q is not valid: only yard.* labels can be set here", l.Key)
		}
		if _, dup := want[l.Key]; !dup {
			order = append(order, l.Key)
		}
		want[l.Key] = l.Value
	}
	cur := mapGet(svc, "labels")
	if cur == nil {
		if len(order) == 0 {
			return nil
		}
		m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, k := range order {
			m.Content = append(m.Content, scalar(k), scalar(want[k]))
		}
		mapSet(svc, "labels", m)
		return nil
	}
	switch cur.Kind {
	case yaml.MappingNode:
		var kept []*yaml.Node
		for i := 0; i+1 < len(cur.Content); i += 2 {
			k := cur.Content[i].Value
			if !strings.HasPrefix(k, "yard.") {
				kept = append(kept, cur.Content[i], cur.Content[i+1])
				continue
			}
			if v, ok := want[k]; ok {
				cur.Content[i+1] = scalar(v)
				kept = append(kept, cur.Content[i], cur.Content[i+1])
				delete(want, k)
			}
		}
		for _, k := range order {
			if v, ok := want[k]; ok {
				kept = append(kept, scalar(k), scalar(v))
			}
		}
		cur.Content = kept
		if len(kept) == 0 {
			mapDel(svc, "labels")
		}
	case yaml.SequenceNode:
		var kept []*yaml.Node
		for _, e := range cur.Content {
			k, _, _ := strings.Cut(scalarText(e), "=")
			if !strings.HasPrefix(k, "yard.") {
				kept = append(kept, e)
				continue
			}
			if v, ok := want[k]; ok {
				kept = append(kept, scalar(k+"="+v))
				delete(want, k)
			}
		}
		for _, k := range order {
			if v, ok := want[k]; ok {
				kept = append(kept, scalar(k+"="+v))
			}
		}
		cur.Content = kept
		if len(kept) == 0 {
			mapDel(svc, "labels")
		}
	}
	return nil
}

// applyEnv rewrites the service's environment from the change list, in either the mapping or the list form.
func applyEnv(root, svc *yaml.Node, service string, changes []EnvChange, res *SettingsResult) error {
	cur := mapGet(svc, "environment")
	existing := map[string]string{}
	for _, kv := range pairs(cur) {
		existing[kv.key] = kv.value
	}
	type entry struct{ key, value string }
	var out []entry
	seen := map[string]bool{}
	for _, c := range changes {
		if !ValidEnvName(c.Name) {
			return fmt.Errorf("%q is not a variable name (letters, digits and _)", c.Name)
		}
		if seen[c.Name] {
			return fmt.Errorf("the variable %s is listed twice", c.Name)
		}
		seen[c.Name] = true
		old, had := existing[c.Name]
		secret := IsSecretName(c.Name)
		switch {
		case c.Keep && had:
			out = append(out, entry{c.Name, old})
		case strings.ContainsAny(c.Value, "\n\r"):
			return fmt.Errorf("the value of %s has a line break", c.Name)
		case secret && (c.Generate || c.Value != ""):
			ref := ""
			if m := refValue.FindStringSubmatch(old); m != nil {
				ref = m[1]
			}
			if ref == "" {
				ref = freeVariable(root, c.Name, service)
			}
			res.Variables = append(res.Variables, VariableSet{Name: ref, Value: map[bool]string{true: "", false: c.Value}[c.Generate], Generate: c.Generate})
			if had && refValue.MatchString(old) {
				out = append(out, entry{c.Name, old})
			} else {
				out = append(out, entry{c.Name, "${" + ref + "}"})
			}
		case secret && !had:
			return fmt.Errorf("give %s a value or ask for a generated one", c.Name)
		default:
			out = append(out, entry{c.Name, c.Value})
		}
	}
	if len(out) == 0 {
		if cur != nil {
			mapDel(svc, "environment")
		}
		return nil
	}
	if cur != nil && cur.Kind == yaml.SequenceNode {
		nodes := make([]*yaml.Node, 0, len(out))
		for _, e := range out {
			nodes = append(nodes, scalar(e.key+"="+e.value))
		}
		cur.Content = nodes
		return nil
	}
	m := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, e := range out {
		m.Content = append(m.Content, scalar(e.key), scalar(e.value))
	}
	mapSet(svc, "environment", m)
	return nil
}

// freeVariable is the variable name a replaced secret is stored under: the entry's own name, or the name with the
// service appended when the file already uses `${NAME}` somewhere (two services must not share one value by accident).
func freeVariable(root *yaml.Node, name, service string) string {
	var b bytes.Buffer
	_ = yaml.NewEncoder(&b).Encode(root)
	if !strings.Contains(b.String(), "${"+name) && !strings.Contains(b.String(), "$"+name) {
		return name
	}
	suffix := strings.ToUpper(regexp.MustCompile(`[^A-Za-z0-9]+`).ReplaceAllString(service, "_"))
	return name + "_" + suffix
}
