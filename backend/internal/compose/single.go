// @file single.go
// @description The single-container form as a compose file: image, ports, folders, environment, restart policy, limits, GPU and devices become a one-service compose.yml, so a form app is a plain compose app like any other.
// Used by: internal/deploy (create with source "single").
package compose

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"
)

// PortMap publishes a container port on the host.
type PortMap struct {
	Host      int    `json:"host"`
	Container int    `json:"container"`
	Proto     string `json:"proto,omitempty"` // tcp (default) or udp
}

// FolderMap mounts a host folder into the container.
type FolderMap struct {
	Path     string `json:"path"` // absolute host path, or relative to the app's directory (./data)
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

// FormEnv is one environment variable of the form. A secret goes to .env and the compose file refers to it, so the
// compose file can be shared without it.
type FormEnv struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Secret   bool   `json:"secret,omitempty"`
	Generate bool   `json:"generate,omitempty"`
}

// Container is the single-container form.
type Container struct {
	Name    string      `json:"name"`
	Image   string      `json:"image"`
	Ports   []PortMap   `json:"ports"`
	Folders []FolderMap `json:"folders"`
	Env     []FormEnv   `json:"env"`
	// Restart is no, always, unless-stopped (default) or on-failure.
	Restart string `json:"restart"`
	// MemLimit is a size such as 512m or 2g; empty for none.
	MemLimit string  `json:"memLimit"`
	CPUs     float64 `json:"cpus"`
	GPU      bool    `json:"gpu"`
	// Devices are host devices passed through, such as /dev/dri.
	Devices []string `json:"devices"`
}

type formCompose struct {
	Services map[string]formService `yaml:"services"`
}

// formService lists keys in the order a person would write them.
type formService struct {
	Image         string            `yaml:"image"`
	ContainerName string            `yaml:"container_name,omitempty"`
	Restart       string            `yaml:"restart"`
	Ports         []string          `yaml:"ports,omitempty"`
	Volumes       []string          `yaml:"volumes,omitempty"`
	Environment   map[string]string `yaml:"environment,omitempty"`
	Devices       []string          `yaml:"devices,omitempty"`
	MemLimit      string            `yaml:"mem_limit,omitempty"`
	CPUs          float64           `yaml:"cpus,omitempty"`
	Deploy        *formDeploy       `yaml:"deploy,omitempty"`
	Labels        map[string]string `yaml:"labels,omitempty"`
}

type formDeploy struct {
	Resources struct {
		Reservations struct {
			Devices []map[string]any `yaml:"devices"`
		} `yaml:"reservations"`
	} `yaml:"resources"`
}

var (
	imageRef   = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/:@-]*$`)
	memSize    = regexp.MustCompile(`^[0-9]+[bkmg]?$`)
	serviceKey = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
)

// Compose turns the form into compose text and the .env variables it needs. Secret variables and generated ones are
// referenced as ${NAME} in the file and listed in the returned env; the caller fills in generated values.
func (c Container) Compose() (string, []EnvVar, error) {
	if c.Name == "" {
		return "", nil, errors.New("Give the container a name.")
	}
	service := Slugify(c.Name)
	if !serviceKey.MatchString(service) {
		return "", nil, fmt.Errorf("%q cannot be used as a name; use letters and numbers.", c.Name)
	}
	if !imageRef.MatchString(c.Image) {
		return "", nil, fmt.Errorf("%q is not an image name (for example ghcr.io/owner/app:1.2).", c.Image)
	}
	restart := c.Restart
	if restart == "" {
		restart = "unless-stopped"
	}
	switch restart {
	case "no", "always", "unless-stopped", "on-failure":
	default:
		return "", nil, fmt.Errorf("Restart policy %q is not one of no, always, unless-stopped, on-failure.", restart)
	}
	svc := formService{Image: c.Image, Restart: restart, Labels: map[string]string{LabelName: c.Name}}

	for _, p := range c.Ports {
		if p.Host == 0 || p.Container == 0 {
			return "", nil, errors.New("A port needs two numbers: the port on the server and the port in the container. Fill in both or remove the row.")
		}
		if p.Container < 1 || p.Container > 65535 || p.Host < 1 || p.Host > 65535 {
			return "", nil, fmt.Errorf("Port %d:%d is out of range (1-65535).", p.Host, p.Container)
		}
		proto := p.Proto
		if proto == "" {
			proto = "tcp"
		}
		if proto != "tcp" && proto != "udp" {
			return "", nil, fmt.Errorf("Port protocol %q is not tcp or udp.", proto)
		}
		s := fmt.Sprintf("%d:%d", p.Host, p.Container)
		if proto == "udp" {
			s += "/udp"
		}
		svc.Ports = append(svc.Ports, s)
	}
	for _, f := range c.Folders {
		if f.Path == "" || !strings.HasPrefix(f.Target, "/") {
			return "", nil, errors.New("A folder needs a path on this machine and an absolute path inside the container.")
		}
		if strings.ContainsAny(f.Path+f.Target, ":\n") {
			return "", nil, fmt.Errorf("The folder %q cannot contain a colon or a line break.", f.Path)
		}
		if !strings.HasPrefix(f.Path, "/") && !strings.HasPrefix(f.Path, "./") {
			return "", nil, fmt.Errorf("The folder %q must be an absolute path or start with ./", f.Path)
		}
		v := f.Path + ":" + f.Target
		if f.ReadOnly {
			v += ":ro"
		}
		svc.Volumes = append(svc.Volumes, v)
	}

	var env []EnvVar
	for _, e := range c.Env {
		if !ValidEnvName(e.Name) {
			return "", nil, fmt.Errorf("%q is not a valid variable name.", e.Name)
		}
		if svc.Environment == nil {
			svc.Environment = map[string]string{}
		}
		if e.Secret || e.Generate || IsSecretName(e.Name) {
			svc.Environment[e.Name] = "${" + e.Name + "}"
			env = append(env, EnvVar{Name: e.Name, Value: e.Value})
			continue
		}
		svc.Environment[e.Name] = e.Value
	}
	for _, d := range c.Devices {
		if !strings.HasPrefix(d, "/dev/") || strings.ContainsAny(d, ": \n") {
			return "", nil, fmt.Errorf("Device %q must be a path under /dev.", d)
		}
		svc.Devices = append(svc.Devices, d+":"+d)
	}
	if c.MemLimit != "" {
		if !memSize.MatchString(strings.ToLower(c.MemLimit)) {
			return "", nil, fmt.Errorf("Memory limit %q is not a size such as 512m or 2g.", c.MemLimit)
		}
		svc.MemLimit = strings.ToLower(c.MemLimit)
	}
	if c.CPUs < 0 {
		return "", nil, errors.New("The CPU limit cannot be negative.")
	}
	svc.CPUs = c.CPUs
	if c.GPU {
		svc.Deploy = &formDeploy{}
		svc.Deploy.Resources.Reservations.Devices = []map[string]any{{"driver": "nvidia", "count": "all", "capabilities": []string{"gpu"}}}
	}

	out, err := yaml.Marshal(formCompose{Services: map[string]formService{service: svc}})
	if err != nil {
		return "", nil, fmt.Errorf("write compose file: %w", err)
	}
	header := "# Made by Yard from the new-container form. You can edit it like any compose file.\n"
	return header + string(out), env, nil
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify makes a lowercase name of letters, digits and single hyphens, for app directories and compose services.
func Slugify(name string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	return s
}
