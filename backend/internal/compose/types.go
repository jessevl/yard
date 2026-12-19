// @file types.go
// @description The shapes of "What Yard found": services and their roles, ports, folders, variables, warnings and errors, as POST /api/yard/apps/analyze returns them (docs/api/apps.md).
// Used by: internal/deploy (analyze and create endpoints).
package compose

// Finding is one warning or error about the file. Line is 1-based and 0 when Yard could not tell where it came from.
type Finding struct {
	// Code is stable, for the UI to pick an icon or a fix: latest-tag, privileged, host-network, docker-socket,
	// port-reserved, port-in-use, port-duplicate, no-healthcheck, build, invalid.
	Code    string `json:"code"`
	Service string `json:"service,omitempty"`
	Message string `json:"message"`
	Line    int    `json:"line,omitempty"`
}

// Service roles. The UI shows them as chips; nothing else depends on them.
const (
	RoleWeb      = "web"
	RoleDatabase = "database"
	RoleWorker   = "worker"
)

// Service is one compose service as the editor lists it.
type Service struct {
	Name  string `json:"name"`
	Image string `json:"image,omitempty"`
	// Tag is the image tag, "latest" when the reference has none.
	Tag  string `json:"tag,omitempty"`
	Role string `json:"role"`
	// Database is the kind for role "database": postgres, mysql, mariadb, mongo, redis…; from the yard.db label or the image name.
	Database    string `json:"database,omitempty"`
	Healthcheck bool   `json:"healthcheck"`
	Build       bool   `json:"build,omitempty"`
	Privileged  bool   `json:"privileged,omitempty"`
	HostNetwork bool   `json:"hostNetwork,omitempty"`
	Restart     string `json:"restart,omitempty"`
	// Files are the container paths the yard.files label names: bulk files that may live on another disk.
	Files []string `json:"files,omitempty"`
	// Owned are the container paths of the yard.files.owned label: the part of a shared files path this service owns.
	Owned []string `json:"owned,omitempty"`
	Line  int      `json:"line,omitempty"`
}

// Port is one port a service publishes or exposes.
type Port struct {
	Service string `json:"service"`
	// Container is the port inside the container.
	Container int `json:"container"`
	// Published is the port on the host, 0 when the port is only exposed (or the engine picks it).
	Published int    `json:"published,omitempty"`
	Proto     string `json:"proto"`
	// HostIP is the address the port is bound to, when the file restricts it.
	HostIP string `json:"hostIp,omitempty"`
	Line   int    `json:"line,omitempty"`
}

// WebPort is the port Yard suggests routing through the proxy.
type WebPort struct {
	Service   string `json:"service"`
	Container int    `json:"container"`
	Published int    `json:"published,omitempty"`
	// Source says how it was chosen: "label" (yard.web-port) or "guess".
	Source string `json:"source"`
}

// Folder is a bind mount's source on the host.
type Folder struct {
	// Path is absolute: a relative source is resolved against the app's directory.
	Path     string   `json:"path"`
	Services []string `json:"services"`
	Targets  []string `json:"targets"`
	ReadOnly bool     `json:"readOnly,omitempty"`
	// Kind is "folder", "file" (a single file such as a config) or "system" (/etc, /proc, the Docker socket…: Yard never creates those).
	Kind   string `json:"kind"`
	Exists bool   `json:"exists"`
	// Create is true when the folder is missing and Yard will create it on deploy.
	Create bool `json:"create"`
	// InApp is true for a folder inside the app's own directory (./data).
	InApp bool `json:"inApp,omitempty"`
	Line  int  `json:"line,omitempty"`
}

// Variable is a ${NAME} the file uses.
type Variable struct {
	Name     string   `json:"name"`
	Services []string `json:"services,omitempty"`
	// Status: "set" (a value was given), "default" (the file has a default) or "missing".
	Status   string `json:"status"`
	Required bool   `json:"required,omitempty"`
	// Default is the file's own default, shown for variables that are not secrets.
	Default string `json:"default,omitempty"`
	// Value is what was given, for variables that are not secrets; a secret's value is never echoed.
	Value string `json:"value,omitempty"`
	// Secret: the name looks like a password, key or token.
	Secret bool `json:"secret"`
	// Generate: Yard offers to generate a random value because a secret is empty or still a placeholder like "changeme".
	Generate bool `json:"generate,omitempty"`
}

// Labels are the optional yard.* labels an app uses to describe itself.
type Labels struct {
	Name      string `json:"name,omitempty"`
	Icon      string `json:"icon,omitempty"`
	WebPort   int    `json:"webPort,omitempty"`
	HealthURL string `json:"healthUrl,omitempty"`
	// Network is the first yard.network label: "host" for an app that runs on the host network on purpose.
	Network string `json:"network,omitempty"`
}

// Analysis is "What Yard found".
type Analysis struct {
	// Valid is false when Errors is not empty: the file cannot be deployed.
	Valid     bool       `json:"valid"`
	Services  []Service  `json:"services"`
	Ports     []Port     `json:"ports"`
	WebPort   *WebPort   `json:"webPort,omitempty"`
	Folders   []Folder   `json:"folders"`
	Volumes   []string   `json:"volumes"`
	Variables []Variable `json:"variables"`
	Labels    Labels     `json:"labels"`
	Warnings  []Finding  `json:"warnings"`
	Errors    []Finding  `json:"errors"`
}

// EnvVar is one line of an app's .env.
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Options tell Analyze about the box the file would run on.
type Options struct {
	// Slug and AppsDir give the app's directory, which relative paths in the file are resolved against. AppsDir
	// defaults to /srv/yard/apps and Slug to "new-app".
	Slug    string
	AppsDir string
	// Env holds the values already chosen for variables (the app's .env).
	Env []EnvVar
	// Exists reports whether a folder is already on the host. Nil means nothing exists yet.
	Exists func(path string) bool
	// UsedPorts maps host ports held by other apps to their names, for conflict warnings.
	UsedPorts map[int]string
}
