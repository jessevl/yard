// @file config.go
// @description Runtime configuration read from YARD_* environment variables.
// Used by: cmd/yard, internal/server.
//
// Load returns a value that callers pass down; there is no package-level singleton, so tests never share state.
package config

import (
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

// HostMode says what Yard manages: the real host through nsenter and D-Bus, or the fake example box for development.
type HostMode string

const (
	HostReal HostMode = "real"
	HostFake HostMode = "fake"
)

const (
	// DefaultHTTPAddr is where yard-proxy reaches Yard. Loopback only: with --network=host, anything
	// wider would put Yard on the LAN without TLS.
	DefaultHTTPAddr = "127.0.0.1:7080"
	// DefaultHTTPSAddr is the listener for first run and recovery, with Yard's own certificate.
	DefaultHTTPSAddr = ":7443"
)

// Config holds every setting read from the environment.
type Config struct {
	// Dev enables development behaviour: automigrate and PocketBase's dashboard (YARD_DEV).
	Dev bool
	// AllowAdminUI exposes PocketBase's dashboard (/_/) outside dev mode (YARD_ALLOW_ADMIN_UI). Off by default:
	// Yard is root on the host, so the superuser it hides must stay hidden.
	AllowAdminUI bool
	// Host is what Yard manages (YARD_HOST): "real" (default) or "fake", the example box.
	Host HostMode
	// HostRoot is where the host's root filesystem is mounted in the container (YARD_HOST_ROOT, default /host).
	HostRoot string
	// SecretKeyFile is the key that seals secrets (YARD_SECRET_KEY_FILE). Empty means secret.key beside the data
	// directory (/srv/yard/secret.key in the container), outside pb_data so a copy of the database never carries it.
	SecretKeyFile string
	// DataRoot is Yard's state directory (YARD_DATA, /srv/yard in the image). PocketBase's data lives in
	// <DataRoot>/pb_data, so secret.key and tls/ land beside it. Empty keeps PocketBase's default (pb_data next to
	// the binary), which is what development uses.
	DataRoot string
	// LoopDisks lists loop devices as disks (YARD_LOOP_DISKS), so the VM suite can format and mount sparse files as if they were
	// drives. Off on a real box, where loop devices are snaps.
	LoopDisks bool
	// HTTPAddr is the plain HTTP listener for yard-proxy (YARD_HTTP_ADDR, default 127.0.0.1:7080). It is the
	// default of `serve --http`, so the flag still wins.
	HTTPAddr string
	// DevImages lets self-update take images from any repository (YARD_DEV_IMAGES): the VM suite updates between
	// locally built images. Off on a real box, where only ghcr.io/jessevl/yard is accepted.
	DevImages bool
	// SuiteRegistry replaces ghcr.io/jessevl in the image of every suite app (YARD_SUITE_REGISTRY), for end-to-end
	// tests of unreleased apps against a registry on this machine. Set only when YARD_DEV_IMAGES is on and the value
	// is valid; otherwise empty and SuiteRegistryIssue says why.
	SuiteRegistry string
	// SuiteRegistryIssue is the warning for a YARD_SUITE_REGISTRY that was ignored, logged at start.
	SuiteRegistryIssue string
	// CompassImage replaces Compass's published image (YARD_COMPASS_IMAGE), e.g. compass:dev built on this box. Like YARD_SUITE_REGISTRY a testing aid: honoured only with YARD_DEV_IMAGES=1 and
	// for a bare name or an image in a registry on this machine (ParseCompassImage); otherwise empty and
	// CompassImageIssue says why.
	CompassImage      string
	CompassImageIssue string
	// FakeCompassURL and FakeCompassToken make the example box (YARD_HOST=fake only) read health, capabilities and
	// metrics from a real Compass on this machine (YARD_FAKE_COMPASS_URL, a loopback http address, and
	// YARD_FAKE_COMPASS_TOKEN, its admin token): development of Host › Compass against real load.
	FakeCompassURL   string
	FakeCompassToken string
	// FakeGraphics is the state the example box's graphics card starts in (YARD_FAKE_GRAPHICS, one of
	// fakehost.GraphicsScenarios; "" remembers what was set up).
	FakeGraphics string
	// HTTPSAddr is the listener with Yard's own certificate (YARD_HTTPS_ADDR). Unset means :7443; set but empty
	// turns it off, which development and the CI smoke test use.
	HTTPSAddr string
}

// PBDataDir is PocketBase's data directory under DataRoot, or "" to keep PocketBase's default.
func (c Config) PBDataDir() string {
	if c.DataRoot == "" {
		return ""
	}
	return filepath.Join(c.DataRoot, "pb_data")
}

// Load reads the configuration with lookup (os.LookupEnv in main, a map in tests). A lookup rather than a getenv,
// because for YARD_HTTPS_ADDR an empty value means something different from no value.
func Load(lookup func(string) (string, bool)) Config {
	get := func(key string) string {
		v, _ := lookup(key)
		return strings.TrimSpace(v)
	}
	cfg := Config{
		Dev:           flag(get("YARD_DEV")),
		AllowAdminUI:  flag(get("YARD_ALLOW_ADMIN_UI")),
		LoopDisks:     flag(get("YARD_LOOP_DISKS")),
		DevImages:     flag(get("YARD_DEV_IMAGES")),
		Host:          HostReal,
		HostRoot:      "/host",
		SecretKeyFile: get("YARD_SECRET_KEY_FILE"),
		HTTPAddr:      DefaultHTTPAddr,
		HTTPSAddr:     DefaultHTTPSAddr,
	}
	if raw := get("YARD_SUITE_REGISTRY"); raw != "" {
		reg, err := ParseSuiteRegistry(raw)
		switch {
		case !cfg.DevImages:
			cfg.SuiteRegistryIssue = "YARD_SUITE_REGISTRY is ignored: it needs YARD_DEV_IMAGES=1 (a testing aid)"
		case err != nil:
			cfg.SuiteRegistryIssue = "YARD_SUITE_REGISTRY is ignored: " + err.Error()
		default:
			cfg.SuiteRegistry = reg
		}
	}
	if raw := get("YARD_COMPASS_IMAGE"); raw != "" {
		switch {
		case !cfg.DevImages:
			cfg.CompassImageIssue = "YARD_COMPASS_IMAGE is ignored: it needs YARD_DEV_IMAGES=1 (a testing aid)"
		default:
			if img, err := ParseCompassImage(raw); err != nil {
				cfg.CompassImageIssue = "YARD_COMPASS_IMAGE is ignored: " + err.Error()
			} else {
				cfg.CompassImage = img
			}
		}
	}
	if strings.EqualFold(get("YARD_HOST"), string(HostFake)) {
		cfg.Host = HostFake
		cfg.FakeGraphics = strings.ToLower(get("YARD_FAKE_GRAPHICS"))
		if u, err := url.Parse(get("YARD_FAKE_COMPASS_URL")); err == nil && u.Scheme == "http" && isLoopbackHost(u.Hostname()) {
			cfg.FakeCompassURL, cfg.FakeCompassToken = strings.TrimRight(u.String(), "/"), get("YARD_FAKE_COMPASS_TOKEN")
		}
	}
	if root := get("YARD_HOST_ROOT"); root != "" {
		cfg.HostRoot = strings.TrimRight(root, "/")
	}
	if data := get("YARD_DATA"); data != "" {
		cfg.DataRoot = filepath.Clean(data)
	}
	if addr := get("YARD_HTTP_ADDR"); addr != "" {
		cfg.HTTPAddr = addr
	}
	if _, set := lookup("YARD_HTTPS_ADDR"); set {
		cfg.HTTPSAddr = get("YARD_HTTPS_ADDR")
	}
	return cfg
}

func flag(v string) bool {
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

var namespaceRe = regexp.MustCompile(`^[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*$`)

// imageRef is a plain image reference: lower-case name, optional registry, tag or digest.
var imageRef = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*(:[A-Za-z0-9._-]+)?(@sha256:[a-f0-9]{64})?$`)

// localName is an image name without registry or namespace, with an optional tag or digest (compass:dev).
var localName = regexp.MustCompile(`^[a-z0-9]+(?:[._-][a-z0-9]+)*(:[A-Za-z0-9._-]+)?(@sha256:[a-f0-9]{64})?$`)

// ParseCompassImage validates a YARD_COMPASS_IMAGE value by YARD_SUITE_REGISTRY's rule: an image in a
// registry on this machine (localhost:5000/compass:dev), or a bare name built on this box (compass:dev), which Yard
// never pulls. A namespace without a registry (someone/compass) would come from Docker Hub and is refused.
func ParseCompassImage(v string) (string, error) {
	v = strings.TrimSpace(v)
	if localName.MatchString(v) {
		return v, nil
	}
	reg, rest, ok := strings.Cut(v, "/")
	if !ok || rest == "" {
		return "", fmt.Errorf("%q is not an image reference", v)
	}
	if _, err := ParseSuiteRegistry(reg); err != nil {
		return "", fmt.Errorf("%q: only a bare name built on this box or a registry on this machine is accepted", v)
	}
	if !imageRef.MatchString(rest) || strings.Contains(rest, "//") {
		return "", fmt.Errorf("%q is not an image reference", v)
	}
	return v, nil
}

// ParseSuiteRegistry validates a YARD_SUITE_REGISTRY value, host[:port] with an optional namespace
// (localhost:5000/jessevl), and returns it without a trailing slash. Only a registry on this machine passes, so a
// typo or a pasted value can never point an install at a remote registry. No scheme, tag or digest.
func ParseSuiteRegistry(v string) (string, error) {
	v = strings.TrimRight(strings.TrimSpace(v), "/")
	if v == "" || strings.ContainsAny(v, " \t\n@?#\\") || strings.Contains(v, "://") {
		return "", fmt.Errorf("%q is not a registry reference like localhost:5000/jessevl", v)
	}
	host, ns, _ := strings.Cut(v, "/")
	h := host
	if strings.HasPrefix(h, "[") {
		end := strings.Index(h, "]")
		if end < 0 {
			return "", fmt.Errorf("%q is not a registry reference", v)
		}
		if rest := h[end+1:]; rest != "" && !validPort(strings.TrimPrefix(rest, ":")) {
			return "", fmt.Errorf("%q has a bad port", v)
		}
		h = h[1:end]
	} else if i := strings.LastIndex(h, ":"); i >= 0 {
		if !validPort(h[i+1:]) {
			return "", fmt.Errorf("%q has a bad port", v)
		}
		h = h[:i]
	}
	ip, ipErr := netip.ParseAddr(h)
	if h != "localhost" && (ipErr != nil || !ip.IsLoopback()) {
		return "", fmt.Errorf("%q is not a registry on this machine (only localhost, 127.0.0.1 and ::1 are accepted)", host)
	}
	if ns != "" && !namespaceRe.MatchString(ns) {
		return "", fmt.Errorf("namespace %q is not valid (lower-case letters, digits, . _ -)", ns)
	}
	return v, nil
}

func validPort(p string) bool {
	if p == "" || len(p) > 5 {
		return false
	}
	n := 0
	for _, c := range p {
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int(c-'0')
	}
	return n > 0 && n < 65536
}

// isLoopbackHost reports whether h is localhost or a loopback address.
func isLoopbackHost(h string) bool {
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
